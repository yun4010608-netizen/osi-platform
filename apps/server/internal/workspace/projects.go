package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// 프로젝트 CRUD (Python routes/projects.py, services/project_service.py), 워크스페이스 역할 ARN (services/iam_resolver.py),
// VCS 트리거 설정 (routes/vcs_trigger.py, services/vcs_trigger.py).

func (s *service) projectRoutes(mux *http.ServeMux) {
	p := "/api/v1/projects"
	mux.HandleFunc("GET "+p+"/{$}", s.listProjects)
	mux.HandleFunc("POST "+p+"/{$}", s.createProject)
	mux.HandleFunc("GET "+p+"/{project_id}", s.getProject)
	mux.HandleFunc("PATCH "+p+"/{project_id}", s.updateProject)
	mux.HandleFunc("DELETE "+p+"/{project_id}", s.deleteProject)
	mux.HandleFunc("GET "+p+"/{project_id}/workspaces", s.projectWorkspaces)
	w := "/api/v1/workspaces/{workspace_id}"
	mux.HandleFunc("GET "+w+"/effective-role-arn", s.effectiveRoleARN)
	mux.HandleFunc("GET "+w+"/vcs-trigger", s.getVCSTrigger)
	mux.HandleFunc("PATCH "+w+"/vcs-trigger", s.updateVCSTrigger)
}

// projectColumns 는 Python 이 읽는 열 전부다 (같은 열이라 같은 실행 계획·같은 순서).
const projectColumns = "id, name, organization_id, default_role_arn, owner, tags, created_at, updated_at, deleted_at, active_unique_key"

type project struct {
	id, name, org       string
	roleARN, owner      sql.NullString
	tags                []string
	created, updated    sql.NullTime
	deleted             sql.NullTime
	workspaces, members int64
}

func scanProject(row interface{ Scan(...any) error }) (*project, error) {
	var p project
	var tags []byte
	var unique sql.NullString
	if err := row.Scan(&p.id, &p.name, &p.org, &p.roleARN, &p.owner, &tags, &p.created, &p.updated, &p.deleted, &unique); err != nil {
		return nil, err
	}
	p.tags = jsonStrings(tags)
	if p.tags == nil {
		p.tags = []string{}
	}
	return &p, nil
}

func (p *project) json() any {
	return pyjson.KV("id", p.id, "name", p.name, "organization_id", p.org, "default_role_arn", nullString(p.roleARN), "tags", p.tags,
		"workspace_count", p.workspaces, "team_count", p.members, "created_at", nullTime(p.created), "updated_at", nullTime(p.updated))
}

// counts 는 목록·단건이 보이는 지우지 않은 워크스페이스 수와 팀(게이트) 수다.
func (s *service) counts(r *http.Request, p *project) error {
	if err := s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM workspaces WHERE project_id = ? AND deleted_at IS NULL", p.id).
		Scan(&p.workspaces); err != nil {
		return err
	}
	return s.db.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM project_access WHERE project_id = ?", p.id).Scan(&p.members)
}

// activeProject 는 지우지 않은 프로젝트다. 없으면 404 를 쓰고 nil.
func (s *service) activeProject(w http.ResponseWriter, r *http.Request, id string) *project {
	p, err := scanProject(s.db.QueryRowContext(r.Context(), "SELECT "+projectColumns+" FROM projects WHERE id = ? AND deleted_at IS NULL", id))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Project not found")
		return nil
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return nil
	}
	return p
}

func (s *service) listProjects(w http.ResponseWriter, r *http.Request) {
	ids, all, err := s.accessibleProjects(r.Context(), callerFrom(r))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	items := []any{}
	if all || len(ids) > 0 {
		q, args := "SELECT "+projectColumns+" FROM projects WHERE deleted_at IS NULL", []any{}
		query := r.URL.Query()
		if v := query.Get("organization_id"); v != "" {
			q, args = q+" AND organization_id = ?", append(args, v)
		}
		if v := query.Get("name"); v != "" { // ilike: % 와 _ 는 Python 처럼 와일드카드다
			q, args = q+" AND LOWER(name) LIKE LOWER(?)", append(args, "%"+v+"%")
		}
		if v := query.Get("tag"); v != "" { // JSON 열의 contains 는 JSON 문자열에 대한 LIKE 다 (Python 과 같다)
			q, args = q+" AND tags LIKE CONCAT('%', ?, '%')", append(args, v)
		}
		if !all {
			q = q + " AND id IN (" + placeholders(len(ids)) + ")"
			for _, id := range ids {
				args = append(args, id)
			}
		}
		rows, err := s.db.QueryContext(r.Context(), q, args...)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		var projects []*project
		for rows.Next() {
			p, err := scanProject(rows)
			if err != nil {
				rows.Close()
				internalError(w, r, s.log, err)
				return
			}
			projects = append(projects, p)
		}
		rows.Close()
		for _, p := range projects {
			if err := s.counts(r, p); err != nil {
				internalError(w, r, s.log, err)
				return
			}
			items = append(items, p.json())
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("items", items, "total", len(items)))
}

func (s *service) getProject(w http.ResponseWriter, r *http.Request) {
	p := s.activeProject(w, r, r.PathValue("project_id"))
	if p == nil {
		return
	}
	if err := s.counts(r, p); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, p.json())
}

// readTags 는 list[str] | None 필드다 (없거나 null 이면 nil, set 은 본문에 있었는지).
func readTags(obj map[string]any, name string) (tags []string, set bool, err *httpapi.ValidationError) {
	raw, ok := obj[name]
	if !ok || raw == nil {
		return nil, ok, nil
	}
	v, verr := httpapi.Convert(raw, []any{"body", name}, httpapi.Spec{Name: name, Kind: httpapi.StringList})
	if verr != nil {
		return nil, true, verr
	}
	return v.([]string), true, nil
}

// createProject 는 생성자를 소유자로 하고, 생성자 팀에 게이트·소유자에 admin 사용자 권한을 한 트랜잭션으로 준다.
// 이름 중복은 확인 후 넣기 대신 유일 키(uq_project_name_org, 지우면 active_unique_key 를 비운다)로 409.
func (s *service) createProject(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	v := map[string]*string{}
	var tags []string
	if errs == nil {
		for _, f := range []str{{name: "name", required: true, min: 1, max: 255}, {name: "organization_id", required: true, min: 1, max: 36},
			{name: "default_role_arn", nullable: true, max: 2048}} {
			val, e := f.read(obj, []any{"body"})
			if e != nil {
				errs = append(errs, *e)
				continue
			}
			v[f.name] = val
		}
		var e *httpapi.ValidationError
		if tags, _, e = readTags(obj, "tags"); e != nil {
			errs = append(errs, *e)
		}
		if val, e := (str{name: "team_id", nullable: true, max: 36}).read(obj, []any{"body"}); e != nil {
			errs = append(errs, *e)
		} else {
			v["team_id"] = val
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	c := callerFrom(r)
	team := v["team_id"]
	if team == nil && len(c.adminTeams) == 1 {
		team = &c.adminTeams[0]
	}
	if team != nil && c.identity != nil && !slices.Contains(c.roles, orgAdminRole) && !slices.Contains(c.adminTeams, *team) {
		httpError(w, r, http.StatusForbidden, "Cannot create a project gated to a team you do not belong to")
		return
	}
	if tags == nil {
		tags = []string{}
	}
	rawTags, _ := json.Marshal(tags)
	id, now := "proj_"+randomHex(12), utcnow()
	_, err := s.inTx(r.Context(), func(tx *sql.Tx) (bool, error) {
		if _, err := tx.ExecContext(r.Context(), "INSERT INTO projects (id, name, organization_id, default_role_arn, owner, tags, created_at,"+
			" updated_at, active_unique_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, '1')", id, *v["name"], *v["organization_id"], v["default_role_arn"],
			c.identity, string(rawTags), now, now); err != nil {
			return false, err
		}
		if team != nil && *team != "" {
			if _, err := tx.ExecContext(r.Context(), "INSERT INTO project_access ("+gateColumns+") VALUES (?, ?, ?, 'admin', ?, ?)",
				"pa_"+randomHex(12), id, *team, now, now); err != nil {
				return false, err
			}
		}
		if c.identity != nil && *c.identity != "" {
			if _, err := tx.ExecContext(r.Context(), "INSERT INTO "+projectUsers.table+" ("+projectUsers.columns()+") VALUES (?, ?, ?, 'admin', ?, ?)",
				"pup_"+randomHex(12), id, *c.identity, now, now); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, fmt.Sprintf("Project '%s' already exists in organization", *v["name"]))
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	// 생성 응답은 개수를 채우지 않는다 (Python 은 ORM 객체를 그대로 돌려준다)
	if p := s.activeProject(w, r, id); p != nil {
		httpapi.JSON(w, http.StatusCreated, p.json())
	}
}

// updateProject 는 본문에 있고 null 이 아닌 필드만 바꾼다. 이름 중복은 유일 키로 409. 응답은 개수를 채우지 않는다.
func (s *service) updateProject(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	sets, args := []string{}, []any{}
	var name *string
	if errs == nil {
		for _, f := range []str{{name: "name", nullable: true, min: 1, max: 255}, {name: "default_role_arn", nullable: true, max: 2048}} {
			val, e := f.read(obj, []any{"body"})
			if e != nil {
				errs = append(errs, *e)
				continue
			}
			if val != nil {
				sets, args = append(sets, f.name+" = ?"), append(args, *val)
				if f.name == "name" {
					name = val
				}
			}
		}
		tags, _, e := readTags(obj, "tags")
		if e != nil {
			errs = append(errs, *e)
		} else if tags != nil {
			raw, _ := json.Marshal(tags)
			sets, args = append(sets, "tags = ?"), append(args, string(raw))
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	id := r.PathValue("project_id")
	if s.activeProject(w, r, id) == nil {
		return
	}
	sets, args = append(sets, "updated_at = ?"), append(args, utcnow(), id)
	_, err := s.db.ExecContext(r.Context(), "UPDATE projects SET "+strings.Join(sets, ", ")+" WHERE id = ? AND deleted_at IS NULL", args...)
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, fmt.Sprintf("Project '%s' already exists in organization", *name))
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if p := s.activeProject(w, r, id); p != nil {
		httpapi.JSON(w, http.StatusOK, p.json())
	}
}

// deleteProject 는 지우지 않은 워크스페이스가 있으면 409, 아니면 지운 표시를 하고 이름을 다시 쓸 수 있게 active_unique_key 를 비운다.
func (s *service) deleteProject(w http.ResponseWriter, r *http.Request) {
	p := s.activeProject(w, r, r.PathValue("project_id"))
	if p == nil {
		return
	}
	if err := s.counts(r, p); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if p.workspaces > 0 {
		httpError(w, r, http.StatusConflict, fmt.Sprintf("Cannot delete project: %d workspace(s) still attached", p.workspaces))
		return
	}
	now := utcnow()
	if _, err := s.db.ExecContext(r.Context(), "UPDATE projects SET deleted_at = ?, updated_at = ?, active_unique_key = NULL WHERE id = ?"+
		" AND deleted_at IS NULL", now, now, p.id); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// workspaceColumns 는 WorkspaceResponse 에 쓰는 워크스페이스 열이다.
const workspaceColumns = "id, name, description, vcs_repo_url, vcs_branch, opentofu_version, working_directory, tags, project_id," +
	" organization_id, oidc_role_arn, vcs_provider_id, approval_required, required_approvals, auto_apply_mode, plan_ai_summary_enabled," +
	" created_at, updated_at, deleted_at"

type workspaceRow struct {
	id, name                                           string
	description, repo, branch, version, dir, projectID sql.NullString
	org                                                string
	roleARN, providerID                                sql.NullString
	tags                                               []string
	approval, aiSummary                                sql.NullBool
	approvals                                          sql.NullInt64
	applyMode                                          sql.NullString
	created, updated, deleted                          sql.NullTime
	orgSlug, orgName, projectName                      string
	currentStatus                                      any
	latestRun                                          any
	locked                                             any
}

func scanWorkspace(row interface{ Scan(...any) error }, extra ...any) (*workspaceRow, error) {
	var ws workspaceRow
	var tags []byte
	dest := append([]any{&ws.id, &ws.name, &ws.description, &ws.repo, &ws.branch, &ws.version, &ws.dir, &tags, &ws.projectID, &ws.org,
		&ws.roleARN, &ws.providerID, &ws.approval, &ws.approvals, &ws.applyMode, &ws.aiSummary, &ws.created, &ws.updated, &ws.deleted}, extra...)
	if err := row.Scan(dest...); err != nil {
		return nil, err
	}
	ws.tags = jsonStrings(tags)
	if ws.tags == nil {
		ws.tags = []string{}
	}
	return &ws, nil
}

// json 은 WorkspaceResponse 다 (없는 기본값은 pydantic 기본값).
func (ws *workspaceRow) json() any {
	approvals := int64(1)
	if ws.approvals.Valid {
		approvals = ws.approvals.Int64
	}
	return pyjson.KV("id", ws.id, "name", ws.name, "description", ws.description.String, "vcs_repo_url", ws.repo.String,
		"vcs_branch", ws.branch.String, "opentofu_version", ws.version.String, "working_directory", ws.dir.String, "tags", ws.tags,
		"project_id", ws.projectID.String, "organization_id", ws.org, "organization_slug", ws.orgSlug, "organization_name", ws.orgName,
		"project_name", ws.projectName, "oidc_role_arn", nullString(ws.roleARN), "vcs_provider_id", nullString(ws.providerID),
		"approval_required", ws.approval.Bool, "required_approvals", approvals, "auto_apply_mode", or(ws.applyMode.String, "disabled"),
		"plan_ai_summary_enabled", ws.aiSummary.Bool, "current_status", ws.currentStatus, "latest_run", ws.latestRun, "locked", ws.locked,
		"created_at", nullTime(ws.created), "updated_at", nullTime(ws.updated), "deleted_at", nullTime(ws.deleted))
}

// projectWorkspaces 는 프로젝트의 지우지 않은 워크스페이스다 (조직·프로젝트 이름·최신 Run 은 채우지 않는다 — Python 과 같다).
func (s *service) projectWorkspaces(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("project_id")
	if s.activeProject(w, r, id) == nil {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT "+workspaceColumns+" FROM workspaces WHERE project_id = ? AND deleted_at IS NULL", id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		ws, err := scanWorkspace(rows)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		out = append(out, ws.json())
	}
	if err := rows.Err(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, out)
}

// resolveRoleARN 은 Run 이 쓸 IAM 역할이다 (Python IAMResolver): 워크스페이스 → 프로젝트 기본값 → 프로젝트 변수 default_role_arn → "".
// 지운 워크스페이스·프로젝트도 본다. 워크스페이스가 없으면 found 거짓.
func (s *service) resolveRoleARN(ctx context.Context, id string) (role string, found bool, err error) {
	var wsRole, projectID, projectRole sql.NullString
	err = s.db.QueryRowContext(ctx, "SELECT w.oidc_role_arn, w.project_id, p.default_role_arn FROM workspaces w"+
		" LEFT JOIN projects p ON p.id = w.project_id WHERE w.id = ?", id).Scan(&wsRole, &projectID, &projectRole)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	switch {
	case wsRole.String != "":
		return wsRole.String, true, nil
	case projectRole.String != "":
		return projectRole.String, true, nil
	case projectID.String != "":
		var value sql.NullString
		err := s.db.QueryRowContext(ctx, "SELECT value FROM variables WHERE scope = 'project' AND scope_id = ? AND `key` = 'default_role_arn'",
			projectID.String).Scan(&value)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", true, err
		}
		return value.String, true, nil
	}
	return "", true, nil
}

// effectiveRoleARN 은 실행 엔진이 부르는 역할 ARN 이다 (없으면 null).
func (s *service) effectiveRoleARN(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("workspace_id")
	role, found, err := s.resolveRoleARN(r.Context(), id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if !found {
		httpError(w, r, http.StatusNotFound, "Workspace not found")
		return
	}
	var out any
	if role != "" {
		out = role
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("workspace_id", id, "effective_role_arn", out))
}

const triggerColumns = "trigger_type, trigger_enabled, file_trigger_enabled, file_trigger_patterns, pr_trigger_enabled, auto_apply_mode, include_submodules"

// vcsTrigger 는 VCS 제공자가 연결된 지우지 않은 워크스페이스의 트리거 설정이다. 없으면 404, 제공자가 없으면 400 을 쓰고 nil.
func (s *service) vcsTrigger(w http.ResponseWriter, r *http.Request, id string) any {
	var provider, triggerType, applyMode sql.NullString
	var enabled, fileEnabled, prEnabled, submodules sql.NullBool
	var patterns []byte
	err := s.db.QueryRowContext(r.Context(), "SELECT vcs_provider_id, "+triggerColumns+" FROM workspaces WHERE id = ? AND deleted_at IS NULL", id).
		Scan(&provider, &triggerType, &enabled, &fileEnabled, &patterns, &prEnabled, &applyMode, &submodules)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "워크스페이스를 찾을 수 없습니다.")
		return nil
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return nil
	}
	if provider.String == "" {
		httpError(w, r, http.StatusBadRequest, "VCS Provider가 연결되지 않은 워크스페이스입니다.")
		return nil
	}
	list := jsonStrings(patterns)
	if list == nil {
		list = []string{}
	}
	return pyjson.KV("trigger_type", triggerType.String, "trigger_enabled", enabled.Bool, "file_trigger_enabled", fileEnabled.Bool,
		"file_trigger_patterns", list, "pr_trigger_enabled", prEnabled.Bool, "auto_apply_mode", applyMode.String,
		"include_submodules", submodules.Bool)
}

func (s *service) getVCSTrigger(w http.ResponseWriter, r *http.Request) {
	if v := s.vcsTrigger(w, r, r.PathValue("workspace_id")); v != nil {
		httpapi.JSON(w, http.StatusOK, v)
	}
}

// updateVCSTrigger 는 본문에 있는 필드만 바꾼다 (exclude_unset).
func (s *service) updateVCSTrigger(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	sets, args := []string{}, []any{}
	if errs == nil {
		specs := []httpapi.Spec{
			{Name: "trigger_type", Kind: httpapi.Enum, Values: []string{"branch", "tag"}},
			{Name: "trigger_enabled", Kind: httpapi.Bool}, {Name: "file_trigger_enabled", Kind: httpapi.Bool},
			{Name: "file_trigger_patterns", Kind: httpapi.StringList}, {Name: "pr_trigger_enabled", Kind: httpapi.Bool},
			{Name: "auto_apply_mode", Kind: httpapi.Enum, Values: []string{"disabled", "vcs", "all"}},
			{Name: "include_submodules", Kind: httpapi.Bool},
		}
		for _, spec := range specs {
			raw, ok := obj[spec.Name]
			if !ok {
				continue
			}
			at := []any{"body", spec.Name}
			var val any
			if raw != nil {
				var e *httpapi.ValidationError
				if val, e = httpapi.Convert(raw, at, spec); e != nil {
					if spec.Kind == httpapi.Enum {
						e.Type = "literal_error" // Literal[...] 이다 (str Enum 이면 enum)
					}
					errs = append(errs, *e)
					continue
				}
			}
			if list, ok := val.([]string); ok {
				if e := patternsError(list, raw); e != nil {
					errs = append(errs, *e)
					continue
				}
				b, _ := json.Marshal(list)
				val = string(b)
			}
			sets, args = append(sets, spec.Name+" = ?"), append(args, val)
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	id := r.PathValue("workspace_id")
	if s.vcsTrigger(w, r, id) == nil {
		return
	}
	sets, args = append(sets, "updated_at = ?"), append(args, utcnow(), id)
	if _, err := s.db.ExecContext(r.Context(), "UPDATE workspaces SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
		internalError(w, r, s.log, err) // null 을 넣으면 NOT NULL 열이라 실패한다 (Python 도 500)
		return
	}
	if v := s.vcsTrigger(w, r, id); v != nil {
		httpapi.JSON(w, http.StatusOK, v)
	}
}

// patternsError 는 file_trigger_patterns 검증기다 (최대 50개, 패턴마다 500자).
func patternsError(list []string, raw any) *httpapi.ValidationError {
	at := []any{"body", "file_trigger_patterns"}
	if len(list) > 50 {
		e := valueError(at, "file_trigger_patterns는 최대 50개까지 허용됩니다.", raw)
		return &e
	}
	for _, p := range list {
		if n := len([]rune(p)); n > 500 {
			e := valueError(at, fmt.Sprintf("패턴 길이는 최대 500자입니다: %s...", string([]rune(p)[:50])), raw)
			return &e
		}
	}
	return nil
}
