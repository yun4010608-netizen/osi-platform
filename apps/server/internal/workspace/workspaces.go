package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// 워크스페이스 CRUD (Python routes/workspaces.py, services/workspace_service.py, schemas/workspace.py).
// PATCH /{id} 는 아무도 부르지 않아 옮기지 않는다 (gateway 는 PUT 만 넘긴다, 승인 설정도 PUT).
// 바뀌는 동작: 태그 필터를 LIMIT 뒤가 아니라 SQL 에서 걸고 total 은 거른 전체 수다 (설계 결함 8·결정 3).

func (s *service) workspaceRoutes(mux *http.ServeMux) {
	p := "/api/v1/workspaces"
	mux.HandleFunc("GET "+p+"/{$}", s.listWorkspaces)
	mux.HandleFunc("POST "+p+"/{$}", s.createWorkspace)
	mux.HandleFunc("GET "+p+"/{workspace_id}", s.getWorkspace)
	mux.HandleFunc("PUT "+p+"/{workspace_id}", s.updateWorkspace)
	mux.HandleFunc("DELETE "+p+"/{workspace_id}", s.deleteWorkspace)
}

// latestRun 은 워크스페이스마다 queued 가 아닌 가장 최근 Run 이다 (Python _latest_run_subquery 와 같은 SQL).
const latestRun = `(SELECT ranked.workspace_id, ranked.run_id, ranked.run_status, ranked.run_operation, ranked.run_add, ranked.run_change,
	ranked.run_destroy, ranked.run_created_at FROM (SELECT runs.workspace_id AS workspace_id, runs.id AS run_id, runs.status AS run_status,
	runs.operation AS run_operation, runs.resources_to_add AS run_add, runs.resources_to_change AS run_change,
	runs.resources_to_destroy AS run_destroy, runs.created_at AS run_created_at,
	row_number() OVER (PARTITION BY runs.workspace_id ORDER BY runs.created_at DESC) AS rn
	FROM runs WHERE runs.status NOT IN ('queued')) AS ranked WHERE ranked.rn = 1) AS latest_run`

// workspaceCols·workspaceFrom 은 단건·목록이 읽는 열이다 (조직은 JOIN, 프로젝트는 LEFT JOIN — Python get() 과 같다).
var (
	workspaceCols = "w." + strings.ReplaceAll(workspaceColumns, ", ", ", w.") + ", o.slug, o.name, p.name"
	workspaceFrom = " FROM workspaces w JOIN organizations o ON o.id = w.organization_id LEFT JOIN projects p ON p.id = w.project_id"
)

// activeWorkspace 는 조직·프로젝트 이름을 채운 지우지 않은 워크스페이스다. 없으면 404 를 쓰고 nil.
func (s *service) activeWorkspace(w http.ResponseWriter, r *http.Request, id string) *workspaceRow {
	var slug, orgName, projectName sql.NullString
	ws, err := scanWorkspace(s.db.QueryRowContext(r.Context(), "SELECT "+workspaceCols+workspaceFrom+" WHERE w.id = ? AND w.deleted_at IS NULL", id),
		&slug, &orgName, &projectName)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Workspace not found")
		return nil
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return nil
	}
	ws.orgSlug, ws.orgName, ws.projectName = slug.String, orgName.String, projectName.String
	return ws
}

func (s *service) getWorkspace(w http.ResponseWriter, r *http.Request) {
	if ws := s.activeWorkspace(w, r, r.PathValue("workspace_id")); ws != nil {
		httpapi.JSON(w, http.StatusOK, ws.json())
	}
}

// lockedWorkspaces 는 lock 서비스가 잠긴 것으로 보는 워크스페이스다 (5초). 닿지 못하면 nil — 목록은 잠김 표시 없이 보인다.
func (s *service) lockedWorkspaces(ctx context.Context) map[string]bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.lockURL+"/api/v1/locks", nil)
	resp, err := s.http.Do(req)
	if err != nil {
		s.log.Warn("잠금 목록 조회 실패 (잠김 표시 없이 진행): " + err.Error())
		return nil
	}
	defer resp.Body.Close()
	var items []map[string]any
	if resp.StatusCode/100 != 2 || json.NewDecoder(resp.Body).Decode(&items) != nil {
		s.log.Warn(fmt.Sprintf("잠금 목록 조회 실패 (잠김 표시 없이 진행): HTTP %d", resp.StatusCode))
		return nil
	}
	out := map[string]bool{}
	for _, it := range items {
		if id, _ := it["workspace_id"].(string); id != "" {
			out[id] = true
		}
	}
	return out
}

// listFilters 는 목록·개수가 같이 쓰는 조건이다 (Python _list_filters).
func listFilters(org, project, name, tag string, projects []string, all bool, locked map[string]bool) (string, []any) {
	q, args := "w.deleted_at IS NULL", []any{}
	if org != "" {
		q, args = q+" AND w.organization_id = ?", append(args, org)
	}
	if project != "" {
		q, args = q+" AND w.project_id = ?", append(args, project)
	}
	if name != "" {
		q, args = q+" AND LOWER(w.name) LIKE LOWER(?)", append(args, "%"+name+"%")
	}
	if tag != "" { // 원소가 정확히 같은 것 (Python 은 쪽을 자른 뒤 tag in tags 로 걸렀다)
		q, args = q+" AND JSON_CONTAINS(w.tags, JSON_QUOTE(?))", append(args, tag)
	}
	if !all {
		q += " AND w.project_id IN (" + placeholders(len(projects)) + ")"
		for _, p := range projects {
			args = append(args, p)
		}
	}
	if locked != nil {
		if len(locked) == 0 {
			q += " AND FALSE"
		} else {
			q += " AND w.id IN (" + placeholders(len(locked)) + ")"
			for id := range locked {
				args = append(args, id)
			}
		}
	}
	return q, args
}

func (s *service) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	v, errs := httpapi.QueryValues(r,
		httpapi.Spec{Name: "organization_id", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "project_id", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "tag", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "name", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "status", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "locked", Kind: httpapi.Bool, Default: false},
		httpapi.Spec{Name: "limit", Kind: httpapi.Int, Default: int64(20)},
		httpapi.Spec{Name: "offset", Kind: httpapi.Int, Default: int64(0)})
	if n, ok := v["limit"].(int64); ok && n < 1 {
		errs = append(errs, httpapi.ValidationError{Type: "greater_than_equal", Loc: []any{"query", "limit"},
			Msg: "Input should be greater than or equal to 1", Input: r.URL.Query().Get("limit")})
	} else if ok && n > 100 {
		errs = append(errs, httpapi.ValidationError{Type: "less_than_equal", Loc: []any{"query", "limit"},
			Msg: "Input should be less than or equal to 100", Input: r.URL.Query().Get("limit")})
	}
	if n, ok := v["offset"].(int64); ok && n < 0 {
		errs = append(errs, httpapi.ValidationError{Type: "greater_than_equal", Loc: []any{"query", "offset"},
			Msg: "Input should be greater than or equal to 0", Input: r.URL.Query().Get("offset")})
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	get := func(k string) string {
		if p := v[k].(*string); p != nil {
			return *p
		}
		return ""
	}
	ctx := r.Context()
	projects, all, err := s.accessibleProjects(ctx, callerFrom(r))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	locked := s.lockedWorkspaces(ctx)
	org, project, name, tag, status := get("organization_id"), get("project_id"), get("name"), get("tag"), get("status")
	items, total := []any{}, int64(0)
	var counts any = pyjson.KV("all", 0)
	if all || len(projects) > 0 {
		var onlyLocked map[string]bool
		if v["locked"].(bool) && locked != nil {
			onlyLocked = locked
		}
		where, args := listFilters(org, project, name, tag, projects, all, onlyLocked)
		switch {
		case status == "idle":
			where += " AND latest_run.run_status IS NULL"
		case status != "":
			where, args = where+" AND latest_run.run_status = ?", append(args, status)
		}
		join := " LEFT JOIN " + latestRun + " ON latest_run.workspace_id = w.id"
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(w.id) FROM workspaces w"+join+" WHERE "+where, args...).Scan(&total); err != nil {
			internalError(w, r, s.log, err)
			return
		}
		rows, err := s.db.QueryContext(ctx, "SELECT "+workspaceCols+", latest_run.run_id, latest_run.run_status, latest_run.run_operation,"+
			" latest_run.run_add, latest_run.run_change, latest_run.run_destroy, latest_run.run_created_at"+workspaceFrom+join+" WHERE "+where+
			" ORDER BY w.name LIMIT ? OFFSET ?", append(args, v["limit"], v["offset"])...)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		for rows.Next() {
			var slug, orgName, projectName, runID, runStatus, runOp sql.NullString
			var add, change, destroy sql.NullInt64
			var runAt sql.NullTime
			ws, err := scanWorkspace(rows, &slug, &orgName, &projectName, &runID, &runStatus, &runOp, &add, &change, &destroy, &runAt)
			if err != nil {
				rows.Close()
				internalError(w, r, s.log, err)
				return
			}
			ws.orgSlug, ws.orgName, ws.projectName = slug.String, orgName.String, projectName.String
			ws.currentStatus = nullString(runStatus)
			if runID.String != "" {
				ws.latestRun = pyjson.KV("id", runID.String, "status", runStatus.String, "operation", runOp.String, "resources_to_add", add.Int64,
					"resources_to_change", change.Int64, "resources_to_destroy", destroy.Int64, "created_at", nullTime(runAt))
			}
			if locked != nil {
				ws.locked = locked[ws.id]
			}
			items = append(items, ws.json())
		}
		rows.Close()
		if counts, err = s.statusCounts(ctx, org, project, name, projects, all, locked); err != nil {
			internalError(w, r, s.log, err)
			return
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("workspaces", items, "total", total, "status_counts", counts))
}

// statusCounts 는 최근 Run 상태별 워크스페이스 수다 (Run 이 없으면 idle, 그 뒤 all, 잠금 목록이 있으면 locked — Python dict 와 같은 순서).
// 태그·상태 필터는 걸지 않는다.
func (s *service) statusCounts(ctx context.Context, org, project, name string, projects []string, all bool, locked map[string]bool) (any, error) {
	where, args := listFilters(org, project, name, "", projects, all, nil)
	rows, err := s.db.QueryContext(ctx, "SELECT latest_run.run_status, COUNT(w.id) FROM workspaces w LEFT JOIN "+latestRun+
		" ON latest_run.workspace_id = w.id WHERE "+where+" GROUP BY latest_run.run_status", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	counts, sum := map[string]int64{}, int64(0)
	for rows.Next() {
		var st sql.NullString
		var n int64
		if err := rows.Scan(&st, &n); err != nil {
			return nil, err
		}
		k := or(st.String, "idle")
		if _, seen := counts[k]; !seen {
			keys = append(keys, k)
		}
		counts[k] += n
		sum += n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	keys, counts["all"] = append(keys, "all"), sum
	if locked != nil {
		where, args := listFilters(org, project, name, "", projects, all, locked)
		var n int64
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(w.id) FROM workspaces w WHERE "+where, args...).Scan(&n); err != nil {
			return nil, err
		}
		keys, counts["locked"] = append(keys, "locked"), n
	}
	pairs := []any{}
	for _, k := range keys {
		pairs = append(pairs, k, counts[k])
	}
	return pyjson.KV(pairs...), nil
}

var (
	workspaceNamePattern = "^[A-Za-z0-9_-]{1,90}$"
	workingDirSegment    = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// checkOpenTofuVersion 은 버전 검증기다: 비거나 latest, 아니면 1.10 이상 (Run 의 상태 잠금이 S3 잠금 객체다). 다듬은 값을 돌려준다.
func checkOpenTofuVersion(v string) (string, string) {
	cleaned := strings.TrimSpace(v)
	if cleaned == "" || cleaned == "latest" {
		return cleaned, ""
	}
	parts := strings.Split(strings.TrimLeft(cleaned, "v"), ".")
	if len(parts) < 2 {
		return "", "OpenTofu 버전은 1.10.0 처럼 적거나 latest 로 둡니다."
	}
	major, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
	minor, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err1 != nil || err2 != nil {
		return "", "OpenTofu 버전은 1.10.0 처럼 적거나 latest 로 둡니다."
	}
	if major < 1 || major == 1 && minor < 10 {
		return "", "OpenTofu 1.10 이상만 쓸 수 있습니다 (Run 의 상태 잠금이 S3 잠금 객체다)."
	}
	return cleaned, ""
}

// checkWorkingDirectory 는 저장소 안의 상대 경로 검증기다. 다듬은 값을 돌려준다.
func checkWorkingDirectory(v string) (string, string) {
	cleaned := strings.Trim(strings.TrimSpace(v), "/")
	if cleaned != "" {
		for _, seg := range strings.Split(cleaned, "/") {
			if seg == "." || seg == ".." || !workingDirSegment.MatchString(seg) {
				return "", "작업 디렉토리는 저장소 안의 상대 경로로 적습니다 (예: aws/ops/vpc, . 과 .. 은 쓸 수 없습니다)."
			}
		}
	}
	return cleaned, ""
}

// field 는 본문의 필드 하나를 읽는 규칙이다. nullable 이면 null 을 nil 로 받는다. check 는 검증기(다듬은 값, 오류 문구)다.
type field struct {
	name     string
	kind     httpapi.Kind
	nullable bool
	def      any
	min, max int // 문자열 길이 (0 이면 검사 안 함)
	pattern  string
	values   []string // Enum 의 선택지 (Literal[...])
	ge       *int64
	check    func(string) (string, string)
}

// readFields 는 모델 순서대로 필드를 읽는다. unsetOnly 면 본문에 있는 필드만 돌려준다 (exclude_unset).
func readFields(obj map[string]any, fields []field, unsetOnly bool) (map[string]any, []httpapi.ValidationError) {
	out := map[string]any{}
	var errs []httpapi.ValidationError
	for _, f := range fields {
		at := []any{"body", f.name}
		raw, present := obj[f.name]
		if !present {
			if !unsetOnly {
				out[f.name] = f.def
			}
			continue
		}
		if raw == nil && f.nullable {
			out[f.name] = nil
			continue
		}
		var val any
		if f.kind == httpapi.String {
			p, e := (str{name: f.name, required: true, min: f.min, max: f.max, pattern: f.pattern}).read(obj, []any{"body"})
			if e != nil {
				errs = append(errs, *e)
				continue
			}
			val = *p
		} else {
			v, e := httpapi.Convert(raw, at, httpapi.Spec{Name: f.name, Kind: f.kind, Values: f.values})
			if e != nil {
				if f.kind == httpapi.Enum {
					e.Type = "literal_error" // field 의 선택지는 Literal[...] 이다
				}
				errs = append(errs, *e)
				continue
			}
			val = v
		}
		if n, ok := val.(int64); ok && f.ge != nil && n < *f.ge {
			errs = append(errs, httpapi.ValidationError{Type: "greater_than_equal", Loc: at,
				Msg: fmt.Sprintf("Input should be greater than or equal to %d", *f.ge), Input: raw})
			continue
		}
		if f.check != nil {
			cleaned, msg := f.check(val.(string))
			if msg != "" {
				errs = append(errs, valueError(at, msg, raw))
				continue
			}
			val = cleaned
		}
		out[f.name] = val
	}
	return out, errs
}

var one = int64(1)

var createFields = []field{
	{name: "name", kind: httpapi.String, pattern: workspaceNamePattern}, {name: "description", kind: httpapi.String, def: ""},
	{name: "vcs_repo_url", kind: httpapi.String, def: ""}, {name: "vcs_branch", kind: httpapi.String, def: ""},
	{name: "branch", kind: httpapi.String, def: ""},
	{name: "opentofu_version", kind: httpapi.String, def: "1.11.5", check: checkOpenTofuVersion},
	{name: "working_directory", kind: httpapi.String, def: "", check: checkWorkingDirectory},
	{name: "auto_apply", kind: httpapi.Bool, def: false}, {name: "tags", kind: httpapi.StringList, nullable: true},
	{name: "project_id", kind: httpapi.String, min: 1, max: 36}, {name: "organization_id", kind: httpapi.String, min: 1, max: 36},
	{name: "oidc_role_arn", kind: httpapi.String, nullable: true}, {name: "vcs_provider_id", kind: httpapi.String, nullable: true},
	{name: "approval_required", kind: httpapi.Bool, def: false}, {name: "required_approvals", kind: httpapi.Int, def: int64(1), ge: &one},
	{name: "trigger_type", kind: httpapi.String, def: "branch"}, {name: "trigger_enabled", kind: httpapi.Bool, def: true},
	{name: "file_trigger_enabled", kind: httpapi.Bool, def: false}, {name: "file_trigger_patterns", kind: httpapi.StringList, nullable: true},
	{name: "pr_trigger_enabled", kind: httpapi.Bool, def: true}, {name: "auto_apply_mode", kind: httpapi.String, def: "disabled"},
	{name: "include_submodules", kind: httpapi.Bool, def: false}, {name: "plan_ai_summary_enabled", kind: httpapi.Bool, def: false},
}

// required 는 기본값이 없는 필드다 (없으면 missing).
var requiredCreate = []string{"name", "project_id", "organization_id"}

func listJSON(v any) string {
	list, _ := v.([]string)
	if list == nil {
		list = []string{}
	}
	b, _ := json.Marshal(list)
	return string(b)
}

// createWorkspace 는 프로젝트의 write 이상 사용자만 (조직 관리자·내부 호출은 예외) 만든다. 이름 중복은 유일 키(uq_workspace_name_org)로 409.
func (s *service) createWorkspace(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var v map[string]any
	if errs == nil {
		for _, f := range createFields {
			if _, ok := obj[f.name]; !ok && slices.Contains(requiredCreate, f.name) {
				errs = append(errs, httpapi.ValidationError{Type: "missing", Loc: []any{"body", f.name}, Msg: "Field required"})
			}
		}
		var ferrs []httpapi.ValidationError
		v, ferrs = readFields(obj, createFields, false)
		errs = mergeInOrder(errs, ferrs, createFields)
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx, c := r.Context(), callerFrom(r)
	projectID, name, org := v["project_id"].(string), v["name"].(string), v["organization_id"].(string)
	var exists int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM projects WHERE id = ? AND deleted_at IS NULL", projectID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, fmt.Sprintf("Project '%s' not found", projectID))
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if !c.unrestricted() {
		level := "read"
		err := s.db.QueryRowContext(ctx, "SELECT permission_level FROM project_user_permission WHERE project_id = ? AND username = ?",
			projectID, *c.identity).Scan(&level)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			internalError(w, r, s.log, err)
			return
		}
		if slices.Index(levelOrder, level) < slices.Index(levelOrder, "write") {
			httpError(w, r, http.StatusForbidden, "Creating a workspace requires 'write' or higher per-user permission on the project")
			return
		}
	}
	branch := v["vcs_branch"].(string)
	if branch == "" {
		branch = v["branch"].(string)
	}
	mode := v["auto_apply_mode"].(string)
	if v["auto_apply"].(bool) {
		mode = "all"
	}
	id, now := "ws_"+randomHex(12), utcnow()
	// 승인 설정(approval_required·required_approvals)은 본문에 있어도 쓰지 않는다 (Python 과 같다, 관리자 전용 경로로만 바꾼다)
	_, err = s.db.ExecContext(ctx, "INSERT INTO workspaces (id, name, description, vcs_provider_id, vcs_repo_url, vcs_branch, opentofu_version,"+
		" working_directory, tags, project_id, organization_id, oidc_role_arn, trigger_type, trigger_enabled, file_trigger_enabled,"+
		" file_trigger_patterns, pr_trigger_enabled, auto_apply_mode, include_submodules, approval_required, required_approvals,"+
		" plan_ai_summary_enabled, created_at, updated_at, active_unique_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?,"+
		" 0, 1, ?, ?, ?, '1')", id, name, v["description"], v["vcs_provider_id"], v["vcs_repo_url"], branch, v["opentofu_version"],
		v["working_directory"], listJSON(v["tags"]), projectID, org, v["oidc_role_arn"], v["trigger_type"], v["trigger_enabled"],
		v["file_trigger_enabled"], listJSON(v["file_trigger_patterns"]), v["pr_trigger_enabled"], mode, v["include_submodules"],
		v["plan_ai_summary_enabled"], now, now)
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, fmt.Sprintf("Workspace '%s' already exists in organization", name))
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	// 생성 응답은 조직·프로젝트 이름을 채우지 않는다 (Python 은 ORM 객체를 그대로 돌려준다)
	ws, err := scanWorkspace(s.db.QueryRowContext(ctx, "SELECT "+workspaceColumns+" FROM workspaces WHERE id = ?", id))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusCreated, ws.json())
}

var levelOrder = []string{"read", "plan", "write", "admin"}

// mergeInOrder 는 missing 오류와 필드 오류를 모델 필드 순서로 합친다.
func mergeInOrder(missing, others []httpapi.ValidationError, fields []field) []httpapi.ValidationError {
	all := append(append([]httpapi.ValidationError{}, missing...), others...)
	if len(all) == 0 {
		return nil
	}
	pos := func(e httpapi.ValidationError) int {
		return slices.IndexFunc(fields, func(f field) bool { return len(e.Loc) > 1 && e.Loc[1] == f.name })
	}
	slices.SortStableFunc(all, func(a, b httpapi.ValidationError) int { return pos(a) - pos(b) })
	return all
}

var updateFields = []field{
	{name: "name", kind: httpapi.String, nullable: true, pattern: workspaceNamePattern},
	{name: "description", kind: httpapi.String, nullable: true}, {name: "vcs_repo_url", kind: httpapi.String, nullable: true},
	{name: "vcs_branch", kind: httpapi.String, nullable: true},
	{name: "opentofu_version", kind: httpapi.String, nullable: true, check: checkOpenTofuVersion},
	{name: "working_directory", kind: httpapi.String, nullable: true, check: checkWorkingDirectory},
	{name: "tags", kind: httpapi.StringList, nullable: true}, {name: "oidc_role_arn", kind: httpapi.String, nullable: true},
	{name: "approval_required", kind: httpapi.Bool, nullable: true}, {name: "required_approvals", kind: httpapi.Int, nullable: true, ge: &one},
	{name: "project_id", kind: httpapi.String, nullable: true, min: 1, max: 36},
	{name: "plan_ai_summary_enabled", kind: httpapi.Bool, nullable: true},
}

// updateWorkspace 는 본문에 있고 null 이 아닌 필드만 바꾼다 (게이트웨이의 일반 수정과 승인 설정이 같이 쓴다).
// 이름이 바뀌면 state 키를 먼저 옮기고, DB 반영이 실패하면 되돌린다 (결정 4).
func (s *service) updateWorkspace(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var v map[string]any
	if errs == nil {
		v, errs = readFields(obj, updateFields, true)
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	id := r.PathValue("workspace_id")
	ws := s.activeWorkspace(w, r, id)
	if ws == nil {
		return
	}
	ctx := r.Context()
	newName, present := v["name"]
	renaming := present && newName != any(ws.name) // null 도 바꾸기로 본다 (Python 과 같다)
	org := or(ws.orgName, ws.orgSlug)
	if renaming {
		var dup int
		err := s.db.QueryRowContext(ctx, "SELECT 1 FROM workspaces WHERE name = ? AND organization_id = ? AND id != ? AND deleted_at IS NULL LIMIT 1",
			newName, ws.org, id).Scan(&dup)
		if err == nil {
			httpError(w, r, http.StatusConflict, fmt.Sprintf("Workspace '%s' already exists in organization", pyStr(newName)))
			return
		}
		if !errors.Is(err, sql.ErrNoRows) {
			internalError(w, r, s.log, err)
			return
		}
		if status, msg := s.renameState(ctx, id, org, ws.name, newName); status != 0 {
			httpError(w, r, status, msg)
			return
		}
		s.invalidateState(ctx, id)
	}
	sets, args := []string{}, []any{}
	for _, f := range updateFields {
		val, ok := v[f.name]
		if !ok || val == nil {
			continue
		}
		if f.kind == httpapi.StringList {
			val = listJSON(val)
		}
		sets, args = append(sets, f.name+" = ?"), append(args, val)
	}
	sets, args = append(sets, "updated_at = ?"), append(args, utcnow(), id)
	_, err := s.db.ExecContext(ctx, "UPDATE workspaces SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if err != nil {
		if renaming { // state 키는 이미 옮겼다: 되돌려야 이름과 state 가 어긋나지 않는다
			if status, msg := s.renameState(context.WithoutCancel(ctx), id, org, newName, ws.name); status != 0 {
				s.log.Error("이름 바꾸기 되돌리기 실패 (state 키가 새 이름에 남았다): workspace_id=" + id + ", " + msg)
			}
		}
		if mysql.Duplicate(err) {
			httpError(w, r, http.StatusConflict, fmt.Sprintf("Workspace '%s' already exists in organization", pyStr(newName)))
			return
		}
		internalError(w, r, s.log, err)
		return
	}
	if ws := s.activeWorkspace(w, r, id); ws != nil {
		httpapi.JSON(w, http.StatusOK, ws.json())
	}
}

// pyStr 는 f-string 의 값이다 (None 은 "None").
func pyStr(v any) string {
	if v == nil {
		return "None"
	}
	return fmt.Sprint(v)
}

// renameState 는 state 서비스에 키 이름 바꾸기를 요청한다 (30초). 실패면 (502, 문구).
func (s *service) renameState(ctx context.Context, id, org string, oldName, newName any) (int, string) {
	body, _ := json.Marshal(pyjson.KV("workspace_id", id, "old_org_name", org, "old_workspace_name", oldName, "new_org_name", org,
		"new_workspace_name", newName))
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.stateURL+"/api/v1/state/rename", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return http.StatusBadGateway, "State Manager communication error"
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return http.StatusBadGateway, "State Manager rename failed"
	}
	return 0, ""
}

// invalidateState 는 state 캐시를 비우라고 알린다 (5초, 실패해도 진행).
func (s *service) invalidateState(ctx context.Context, id string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.stateURL+"/api/v1/state/"+id+"/invalidate", nil)
	resp, err := s.http.Do(req)
	if err != nil {
		s.log.Warn("State Manager cache invalidation failed: " + id)
		return
	}
	resp.Body.Close()
}

// deleteWorkspace 는 지운 표시를 하고 이름을 다시 쓸 수 있게 active_unique_key 를 비운 뒤 state 캐시를 비운다.
func (s *service) deleteWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("workspace_id")
	if s.activeWorkspace(w, r, id) == nil {
		return
	}
	now := utcnow()
	if _, err := s.db.ExecContext(r.Context(), "UPDATE workspaces SET deleted_at = ?, updated_at = ?, active_unique_key = NULL WHERE id = ?",
		now, now, id); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.invalidateState(r.Context(), id)
	w.WriteHeader(http.StatusNoContent)
}
