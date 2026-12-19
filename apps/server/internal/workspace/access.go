package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// 프로젝트·워크스페이스 접근 관리 (Python routes/projects.py 의 team-access·user-access, workspace_team_access.py,
// workspace_user_access.py, services/team_access_service.py·user_access_service.py·workspace_access_service.py·
// effective_permission_service.py). 팀 게이트(project_access)는 행이 있는지만 인가 판정에 쓰고, access_level·
// workspace_access·effective 는 정보성이다 (판정은 /internal/authorize).

const (
	gatePattern  = "^(admin|write|plan|read)$"
	levelPattern = "^(read|plan|write|admin)$"
)

// team admin 이 범위 밖일 때의 403 문구: (다른 팀, 자기 팀이 만들지 않은 프로젝트)
var (
	grantDenied = [2]string{"Team admin may only grant access for their own team; cross-team grants are org-admin-only",
		"Team admin cannot add a team gate to a project their team did not create; this is org-admin-only"}
	changeDenied = [2]string{"Team admin may only change access for their own team; cross-team changes are org-admin-only",
		"Team admin cannot change a team gate on a project their team did not create; this is org-admin-only"}
)

// accessLevelPermissions 는 정보성 effective 의 access_level → 권한이다.
var accessLevelPermissions = map[string][]string{"admin": {"read", "plan", "apply", "admin"}, "write": {"read", "plan", "apply"},
	"plan": {"read", "plan"}, "read": {"read"}}

func (s *service) accessRoutes(mux *http.ServeMux) {
	p := "/api/v1/projects/{project_id}/team-access"
	mux.HandleFunc("GET "+p, s.listGates)
	mux.HandleFunc("POST "+p, s.addGate)
	mux.HandleFunc("GET "+p+"/effective", s.projectEffective)
	mux.HandleFunc("GET "+p+"/{team_id}", s.getGate)
	mux.HandleFunc("PUT "+p+"/{team_id}", s.updateGate)
	mux.HandleFunc("DELETE "+p+"/{team_id}", s.removeGate)
	w := "/api/v1/workspaces/{workspace_id}/team-access"
	mux.HandleFunc("GET "+w, s.listWorkspaceAccess)
	mux.HandleFunc("POST "+w, s.addWorkspaceAccess)
	mux.HandleFunc("GET "+w+"/{team_id}", s.getWorkspaceAccess)
	mux.HandleFunc("PUT "+w+"/{team_id}", s.updateWorkspaceAccess)
	mux.HandleFunc("DELETE "+w+"/{team_id}", s.removeWorkspaceAccess)
	mux.HandleFunc("GET "+w+"/{team_id}/effective", s.workspaceEffective)
	for _, u := range []userScope{projectUsers, workspaceUsers} {
		base := "/api/v1/" + u.noun + "s/{" + u.column + "}/user-access"
		mux.HandleFunc("GET "+base, s.listUserAccess(u))
		mux.HandleFunc("POST "+base, s.grantUserAccess(u))
		mux.HandleFunc("GET "+base+"/{username}", s.getUserAccess(u))
		mux.HandleFunc("PATCH "+base+"/{username}", s.updateUserAccess(u))
		mux.HandleFunc("DELETE "+base+"/{username}", s.revokeUserAccess(u))
	}
}

// project 는 지우지 않은 프로젝트의 소유자다. 없으면 404 를 쓰고 false.
func (s *service) project(w http.ResponseWriter, r *http.Request, id string) (owner sql.NullString, ok bool) {
	err := s.db.QueryRowContext(r.Context(), "SELECT owner FROM projects WHERE id = ? AND deleted_at IS NULL", id).Scan(&owner)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Project not found")
		return owner, false
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return owner, false
	}
	return owner, true
}

// workspaceProject 는 지우지 않은 워크스페이스의 프로젝트 id 다. 없으면 404 를 쓰고 false.
func (s *service) workspaceProject(w http.ResponseWriter, r *http.Request, id string) (projectID sql.NullString, ok bool) {
	err := s.db.QueryRowContext(r.Context(), "SELECT project_id FROM workspaces WHERE id = ? AND deleted_at IS NULL", id).Scan(&projectID)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Workspace not found")
		return projectID, false
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return projectID, false
	}
	return projectID, true
}

// owns 는 호출자가 프로젝트를 만든(소유한) 쪽인지다: 소유자 본인, 또는 호출자가 관리하는 팀의 게이트가 있다.
func (s *service) owns(ctx context.Context, c caller, projectID string, owner sql.NullString) (bool, error) {
	if c.identity != nil && *c.identity != "" && owner.String != "" && owner.String == *c.identity {
		return true, nil
	}
	return s.teamGate(ctx, c.adminTeams, sql.NullString{String: projectID, Valid: true})
}

// gateScope 는 team admin 의 게이트 범위다: 자기 팀 게이트만, 자기 팀이 만든 프로젝트에서만. 범위 밖이면 403 을 쓰고 false.
func (s *service) gateScope(w http.ResponseWriter, r *http.Request, teamID, projectID string, owner sql.NullString, denied [2]string) bool {
	c := callerFrom(r)
	if c.unrestricted() {
		return true
	}
	if !slices.Contains(c.adminTeams, teamID) {
		httpError(w, r, http.StatusForbidden, denied[0])
		return false
	}
	ok, err := s.owns(r.Context(), c, projectID, owner)
	if err != nil {
		internalError(w, r, s.log, err)
		return false
	}
	if !ok {
		httpError(w, r, http.StatusForbidden, denied[1])
	}
	return ok
}

const gateColumns = "id, project_id, team_id, access_level, created_at, updated_at"

func scanGate(row interface{ Scan(...any) error }) (map[string]any, error) {
	var id, projectID, teamID, level string
	var created, updated sql.NullTime
	if err := row.Scan(&id, &projectID, &teamID, &level, &created, &updated); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "project_id": projectID, "team_id": teamID, "access_level": level,
		"created_at": nullTime(created), "updated_at": nullTime(updated)}, nil
}

func gateJSON(g map[string]any, teamName any) any {
	return pyjson.KV("id", g["id"], "project_id", g["project_id"], "team_id", g["team_id"], "team_name", teamName,
		"access_level", g["access_level"], "created_at", g["created_at"], "updated_at", g["updated_at"])
}

// teamNames 는 표시용 팀 id → 이름이다 (auth 전체 팀 목록, 5초). 실패하면 빈 맵 (웹은 id 로 보인다).
func (s *service) teamNames(ctx context.Context) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := map[string]string{}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.authURL+"/api/v1/admin/teams", nil)
	resp, err := s.http.Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	var teams []any
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&teams) != nil {
		return out
	}
	for _, t := range teams {
		if m, ok := t.(map[string]any); ok {
			if id, _ := m["id"].(string); id != "" {
				name, _ := m["name"].(string)
				out[id] = name
			}
		}
	}
	return out
}

// teamName 은 응답의 team_name 이다 (빈 이름·없음은 null).
func teamName(names map[string]string, id string) any {
	if n := names[id]; n != "" {
		return n
	}
	return nil
}

// teamExists 는 auth 에 팀이 있는지다 (5초). 200 있음, 404 없음, 그 밖·통신 오류는 err.
func (s *service) teamExists(ctx context.Context, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.authURL+"/api/v1/admin/teams/"+url.PathEscape(id), nil)
	if err != nil {
		return false, err
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return false, err
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	}
	return false, fmt.Errorf("auth 팀 조회: %s", resp.Status)
}

func (s *service) listGates(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("project_id")
	if _, ok := s.project(w, r, id); !ok {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT "+gateColumns+" FROM project_access WHERE project_id = ?", id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	defer rows.Close()
	gates := []map[string]any{}
	for rows.Next() {
		g, err := scanGate(rows)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		gates = append(gates, g)
	}
	if err := rows.Err(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	names := s.teamNames(r.Context())
	items := make([]any, len(gates))
	for i, g := range gates {
		items[i] = gateJSON(g, teamName(names, g["team_id"].(string)))
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("items", items, "total", len(items)))
}

// gate 는 게이트 하나다. 없으면 404 를 쓰고 nil.
func (s *service) gate(w http.ResponseWriter, r *http.Request, projectID, teamID string) map[string]any {
	g, err := scanGate(s.db.QueryRowContext(r.Context(), "SELECT "+gateColumns+" FROM project_access WHERE project_id = ? AND team_id = ?",
		projectID, teamID))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Team access assignment not found")
		return nil
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return nil
	}
	return g
}

func (s *service) getGate(w http.ResponseWriter, r *http.Request) {
	projectID, teamID := r.PathValue("project_id"), r.PathValue("team_id")
	if _, ok := s.project(w, r, projectID); !ok {
		return
	}
	if g := s.gate(w, r, projectID, teamID); g != nil {
		httpapi.JSON(w, http.StatusOK, gateJSON(g, teamName(s.teamNames(r.Context()), teamID)))
	}
}

func (s *service) addGate(w http.ResponseWriter, r *http.Request) {
	v, ok := readStrings(w, r, str{name: "team_id", required: true, min: 1, max: 36},
		str{name: "access_level", required: true, pattern: gatePattern})
	if !ok {
		return
	}
	projectID, teamID := r.PathValue("project_id"), *v["team_id"]
	owner, ok := s.project(w, r, projectID)
	if !ok || !s.gateScope(w, r, teamID, projectID, owner, grantDenied) {
		return
	}
	exists, err := s.teamExists(r.Context(), teamID)
	if err != nil {
		s.log.Warn("auth 팀 조회 실패", "error", err)
		httpError(w, r, http.StatusBadGateway, "Auth service communication error")
		return
	}
	if !exists {
		httpError(w, r, http.StatusNotFound, fmt.Sprintf("Team '%s' not found in auth service", teamID))
		return
	}
	now := utcnow()
	_, err = s.db.ExecContext(r.Context(), "INSERT INTO project_access ("+gateColumns+") VALUES (?, ?, ?, ?, ?, ?)",
		"pa_"+randomHex(12), projectID, teamID, *v["access_level"], now, now)
	if mysql.Duplicate(err) { // 확인 후 넣기 대신 유일 키(uq_project_team)로 — 동시에 와도 409 하나
		httpError(w, r, http.StatusConflict, fmt.Sprintf("Team '%s' already has access to this project", teamID))
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if g := s.gate(w, r, projectID, teamID); g != nil {
		httpapi.JSON(w, http.StatusCreated, gateJSON(g, nil))
	}
}

// updateGate 는 게이트의 access_level 을 바꾼다 (하위 호환용 값, 판정은 게이트가 있는지만). team admin 은 부여와 같은 범위만 (결함 1).
func (s *service) updateGate(w http.ResponseWriter, r *http.Request) {
	v, ok := readStrings(w, r, str{name: "access_level", required: true, pattern: gatePattern})
	if !ok {
		return
	}
	projectID, teamID := r.PathValue("project_id"), r.PathValue("team_id")
	owner, ok := s.project(w, r, projectID)
	if !ok || !s.gateScope(w, r, teamID, projectID, owner, changeDenied) {
		return
	}
	res, err := s.db.ExecContext(r.Context(), "UPDATE project_access SET access_level = ?, updated_at = ? WHERE project_id = ? AND team_id = ?",
		*v["access_level"], utcnow(), projectID, teamID)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpError(w, r, http.StatusNotFound, "Team access assignment not found")
		return
	}
	if g := s.gate(w, r, projectID, teamID); g != nil {
		httpapi.JSON(w, http.StatusOK, gateJSON(g, nil))
	}
}

// removeGate 는 게이트와 그 팀의 하위 워크스페이스(지운 것 포함) 접근 권한을 한 트랜잭션으로 지운다. team admin 은 부여와 같은 범위만.
func (s *service) removeGate(w http.ResponseWriter, r *http.Request) {
	projectID, teamID := r.PathValue("project_id"), r.PathValue("team_id")
	owner, ok := s.project(w, r, projectID)
	if !ok || !s.gateScope(w, r, teamID, projectID, owner, changeDenied) {
		return
	}
	found, err := s.inTx(r.Context(), func(tx *sql.Tx) (bool, error) {
		res, err := tx.ExecContext(r.Context(), "DELETE FROM project_access WHERE project_id = ? AND team_id = ?", projectID, teamID)
		if err != nil {
			return false, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return false, nil
		}
		_, err = tx.ExecContext(r.Context(), "DELETE wa FROM workspace_access wa JOIN workspaces w ON w.id = wa.workspace_id"+
			" WHERE w.project_id = ? AND wa.team_id = ?", projectID, teamID)
		return err == nil, err
	})
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if !found {
		httpError(w, r, http.StatusNotFound, "Team access assignment not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// inTx 는 f 가 true 를 돌려주면 커밋, 아니면 되돌린다.
func (s *service) inTx(ctx context.Context, f func(*sql.Tx) (bool, error)) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	ok, err := f(tx)
	if err != nil || !ok {
		return false, err
	}
	return true, tx.Commit()
}

type effective struct {
	teamID, workspaceID string
	permissions         []string
	source              string
}

func (e effective) json() any {
	return pyjson.KV("team_id", e.teamID, "workspace_id", e.workspaceID, "permissions", e.permissions, "source", e.source)
}

// projectEffective 는 프로젝트의 (게이트 × 지우지 않은 워크스페이스) 정보성 권한이다: workspace_access 가 있으면 direct, 없으면
// 게이트의 access_level 로 inherited. 순서는 Python 과 같은 쿼리 순서 (게이트, 그 안에서 워크스페이스).
func (s *service) projectEffective(w http.ResponseWriter, r *http.Request) {
	ctx, projectID := r.Context(), r.PathValue("project_id")
	workspaces, err := s.ids(ctx, "SELECT id FROM workspaces WHERE project_id = ? AND deleted_at IS NULL", projectID)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	// Python 과 같은 열을 읽어 같은 실행 계획(같은 순서)이 되게 한다
	q, args := "SELECT "+gateColumns+" FROM project_access WHERE project_id = ?", []any{projectID}
	if r.URL.Query().Has("team_id") {
		q, args = q+" AND team_id = ?", append(args, r.URL.Query().Get("team_id"))
	}
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	var gates []map[string]any
	for rows.Next() {
		g, err := scanGate(rows)
		if err != nil {
			rows.Close()
			internalError(w, r, s.log, err)
			return
		}
		gates = append(gates, g)
	}
	rows.Close()
	items := []any{}
	if len(workspaces) > 0 && len(gates) > 0 {
		direct, err := s.workspaceAccessMap(ctx, workspaces, gates)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		for _, g := range gates {
			team := g["team_id"].(string)
			for _, ws := range workspaces {
				e := effective{team, ws, permissionsFor(g["access_level"].(string)), "inherited"}
				if p, ok := direct[[2]string{ws, team}]; ok {
					e.permissions, e.source = p, "direct"
				}
				items = append(items, e.json())
			}
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("items", items, "total", len(items)))
}

func permissionsFor(level string) []string {
	if p, ok := accessLevelPermissions[level]; ok {
		return p
	}
	return []string{}
}

// workspaceAccessMap 은 (워크스페이스, 팀) → workspace_access.permissions 다.
func (s *service) workspaceAccessMap(ctx context.Context, workspaces []string, gates []map[string]any) (map[[2]string][]string, error) {
	args := []any{}
	for _, ws := range workspaces {
		args = append(args, ws)
	}
	for _, g := range gates {
		args = append(args, g["team_id"])
	}
	rows, err := s.db.QueryContext(ctx, "SELECT workspace_id, team_id, permissions FROM workspace_access WHERE workspace_id IN ("+
		placeholders(len(workspaces))+") AND team_id IN ("+placeholders(len(gates))+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]string][]string{}
	for rows.Next() {
		var ws, team string
		var raw []byte
		if err := rows.Scan(&ws, &team, &raw); err != nil {
			return nil, err
		}
		out[[2]string{ws, team}] = jsonStrings(raw)
	}
	return out, rows.Err()
}

// jsonStrings 는 JSON 열의 문자열 목록이다 (NULL 이면 nil → null).
func jsonStrings(raw []byte) []string {
	var out []string
	if raw != nil {
		_ = json.Unmarshal(raw, &out)
	}
	return out
}

func placeholders(n int) string { return "?" + strings.Repeat(", ?", n-1) }

func (s *service) ids(ctx context.Context, q string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// workspaceEffective 는 워크스페이스 하나의 정보성 권한이다 (404 없음): direct → 워크스페이스(지운 것 포함) 프로젝트의 게이트로
// inherited → none.
func (s *service) workspaceEffective(w http.ResponseWriter, r *http.Request) {
	ctx, wsID, teamID := r.Context(), r.PathValue("workspace_id"), r.PathValue("team_id")
	reply := func(perms []string, source string) {
		httpapi.JSON(w, http.StatusOK, effective{teamID, wsID, perms, source}.json())
	}
	var raw []byte
	err := s.db.QueryRowContext(ctx, "SELECT permissions FROM workspace_access WHERE workspace_id = ? AND team_id = ?", wsID, teamID).Scan(&raw)
	if err == nil {
		reply(jsonStrings(raw), "direct")
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, r, s.log, err)
		return
	}
	var level string
	err = s.db.QueryRowContext(ctx, "SELECT pa.access_level FROM workspaces w JOIN project_access pa ON pa.project_id = w.project_id"+
		" WHERE w.id = ? AND pa.team_id = ?", wsID, teamID).Scan(&level)
	if err == nil {
		reply(permissionsFor(level), "inherited")
		return
	}
	if !errors.Is(err, sql.ErrNoRows) {
		internalError(w, r, s.log, err)
		return
	}
	reply([]string{}, "none")
}

const workspaceAccessColumns = "id, workspace_id, team_id, permissions, created_at, updated_at"

func scanWorkspaceAccess(row interface{ Scan(...any) error }) (any, error) {
	var id, wsID, teamID string
	var raw []byte
	var created, updated sql.NullTime
	if err := row.Scan(&id, &wsID, &teamID, &raw, &created, &updated); err != nil {
		return nil, err
	}
	return pyjson.KV("id", id, "workspace_id", wsID, "team_id", teamID, "permissions", jsonStrings(raw),
		"created_at", nullTime(created), "updated_at", nullTime(updated)), nil
}

func (s *service) listWorkspaceAccess(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("workspace_id")
	if _, ok := s.workspaceProject(w, r, id); !ok {
		return
	}
	s.replyList(w, r, scanWorkspaceAccess, "SELECT "+workspaceAccessColumns+" FROM workspace_access WHERE workspace_id = ?", id)
}

var validPermissions = []string{"read", "plan", "apply", "admin"}

// readPermissions 는 WorkspaceAccessCreate·Update 의 permissions 다: list[str] 과 허용 값 검증기.
func readPermissions(obj map[string]any) ([]string, *httpapi.ValidationError) {
	at := []any{"body", "permissions"}
	raw, ok := obj["permissions"]
	if !ok {
		return nil, &httpapi.ValidationError{Type: "missing", Loc: at, Msg: "Field required"}
	}
	v, verr := httpapi.Convert(raw, at, httpapi.Spec{Name: "permissions", Kind: httpapi.StringList})
	if verr != nil {
		return nil, verr
	}
	var bad []string
	for _, p := range v.([]string) {
		if !slices.Contains(validPermissions, p) {
			bad = append(bad, p)
		}
	}
	if bad != nil {
		e := valueError(at, fmt.Sprintf("Invalid permissions: %s. Allowed values: read, plan, apply, admin", pyStrList(bad)), raw)
		return nil, &e
	}
	return v.([]string), nil
}

// pyStrList 는 문자열 목록의 Python repr 이다 (['a', "b'c"]).
func pyStrList(items []string) string {
	out := make([]string, len(items))
	for i, it := range items {
		q := "'"
		if strings.Contains(it, "'") && !strings.Contains(it, `"`) {
			q = `"`
		}
		r := strings.NewReplacer(`\`, `\\`, "\n", `\n`, "\r", `\r`, "\t", `\t`, q, `\`+q)
		out[i] = q + r.Replace(it) + q
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// addWorkspaceAccess 는 워크스페이스에 팀 접근을 더한다 (정보성). 그 팀의 프로젝트 게이트가 있어야 한다.
// gateway 는 {team_id, permission} 을 보내 늘 422 다 (설계 결함 13, 웹은 부르지 않는다).
func (s *service) addWorkspaceAccess(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var teamID *string
	var perms []string
	if errs == nil {
		var e *httpapi.ValidationError
		if teamID, e = (str{name: "team_id", required: true, min: 1, max: 36}).read(obj, []any{"body"}); e != nil {
			errs = append(errs, *e)
		}
		if perms, e = readPermissions(obj); e != nil {
			errs = append(errs, *e)
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	id := r.PathValue("workspace_id")
	projectID, ok := s.workspaceProject(w, r, id)
	if !ok {
		return
	}
	gated, err := s.teamGate(r.Context(), []string{*teamID}, projectID)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if !gated {
		httpError(w, r, http.StatusForbidden, "Team does not have project-level access. Project access is required before setting workspace access.")
		return
	}
	raw, _ := json.Marshal(perms)
	now := utcnow()
	_, err = s.db.ExecContext(r.Context(), "INSERT INTO workspace_access ("+workspaceAccessColumns+") VALUES (?, ?, ?, ?, ?, ?)",
		"wa_"+randomHex(12), id, *teamID, string(raw), now, now)
	if mysql.Duplicate(err) { // 유일 키(uq_workspace_team)로 — 동시에 와도 409 하나
		httpError(w, r, http.StatusConflict, fmt.Sprintf("Team '%s' already has access to this workspace", *teamID))
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.replyWorkspaceAccess(w, r, id, *teamID, http.StatusCreated)
}

func (s *service) updateWorkspaceAccess(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var perms []string
	if errs == nil {
		if p, e := readPermissions(obj); e != nil {
			errs = append(errs, *e)
		} else {
			perms = p
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	id, teamID := r.PathValue("workspace_id"), r.PathValue("team_id")
	if _, ok := s.workspaceProject(w, r, id); !ok {
		return
	}
	raw, _ := json.Marshal(perms)
	res, err := s.db.ExecContext(r.Context(), "UPDATE workspace_access SET permissions = ?, updated_at = ? WHERE workspace_id = ? AND team_id = ?",
		string(raw), utcnow(), id, teamID)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpError(w, r, http.StatusNotFound, "Workspace access assignment not found")
		return
	}
	s.replyWorkspaceAccess(w, r, id, teamID, http.StatusOK)
}

func (s *service) getWorkspaceAccess(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("workspace_id")
	if _, ok := s.workspaceProject(w, r, id); ok {
		s.replyWorkspaceAccess(w, r, id, r.PathValue("team_id"), http.StatusOK)
	}
}

func (s *service) replyWorkspaceAccess(w http.ResponseWriter, r *http.Request, id, teamID string, status int) {
	v, err := scanWorkspaceAccess(s.db.QueryRowContext(r.Context(), "SELECT "+workspaceAccessColumns+
		" FROM workspace_access WHERE workspace_id = ? AND team_id = ?", id, teamID))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Workspace access assignment not found")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, status, v)
}

func (s *service) removeWorkspaceAccess(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("workspace_id")
	if _, ok := s.workspaceProject(w, r, id); !ok {
		return
	}
	s.deleteOr404(w, r, "Workspace access assignment not found", "DELETE FROM workspace_access WHERE workspace_id = ? AND team_id = ?",
		id, r.PathValue("team_id"))
}

// replyList 는 {"items": [...], "total": n} 이다.
func (s *service) replyList(w http.ResponseWriter, r *http.Request, scan func(interface{ Scan(...any) error }) (any, error), q string, args ...any) {
	rows, err := s.db.QueryContext(r.Context(), q, args...)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	defer rows.Close()
	items := []any{}
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("items", items, "total", len(items)))
}

// deleteOr404 는 지운 행이 없으면 404, 있으면 204 다.
func (s *service) deleteOr404(w http.ResponseWriter, r *http.Request, notFound, q string, args ...any) {
	res, err := s.db.ExecContext(r.Context(), q, args...)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpError(w, r, http.StatusNotFound, notFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// userScope 는 사용자별 권한의 범위다 (프로젝트 또는 워크스페이스).
type userScope struct{ noun, table, column string }

var (
	projectUsers   = userScope{"project", "project_user_permission", "project_id"}
	workspaceUsers = userScope{"workspace", "workspace_user_permission", "workspace_id"}
)

func (u userScope) columns() string {
	return "id, " + u.column + ", username, permission_level, created_at, updated_at"
}

func (u userScope) scan(row interface{ Scan(...any) error }) (any, error) {
	var id, scopeID, username, level string
	var created, updated sql.NullTime
	if err := row.Scan(&id, &scopeID, &username, &level, &created, &updated); err != nil {
		return nil, err
	}
	return pyjson.KV("id", id, u.column, scopeID, "username", username, "permission_level", level,
		"created_at", nullTime(created), "updated_at", nullTime(updated)), nil
}

// exists 는 범위(지우지 않은 프로젝트·워크스페이스)가 있는지다. 없으면 404 를 쓰고 false.
func (s *service) exists(w http.ResponseWriter, r *http.Request, u userScope, id string) bool {
	if u == projectUsers {
		_, ok := s.project(w, r, id)
		return ok
	}
	_, ok := s.workspaceProject(w, r, id)
	return ok
}

// mayManage 는 사용자별 권한 관리 인가다 (조직 관리자·내부 호출, 프로젝트 소유자, 프로젝트 게이트가 있는 팀의 관리자).
// 워크스페이스는 부모 프로젝트로 본다. 404·403 을 쓰고 false.
func (s *service) mayManage(w http.ResponseWriter, r *http.Request, u userScope, id string) bool {
	projectID := sql.NullString{String: id, Valid: true}
	if u == workspaceUsers {
		var ok bool
		if projectID, ok = s.workspaceProject(w, r, id); !ok {
			return false
		}
	}
	owner, ok := s.project(w, r, projectID.String)
	if !ok {
		return false
	}
	c := callerFrom(r)
	if c.unrestricted() {
		return true
	}
	allowed, err := s.owns(r.Context(), c, projectID.String, owner)
	if err != nil {
		internalError(w, r, s.log, err)
		return false
	}
	if !allowed {
		httpError(w, r, http.StatusForbidden, "Only the project owner, a team admin of a team with access to this project, "+
			"or an org admin may manage per-user permissions")
	}
	return allowed
}

func (s *service) userPermission(w http.ResponseWriter, r *http.Request, u userScope, id, username string, status int) {
	v, err := u.scan(s.db.QueryRowContext(r.Context(), "SELECT "+u.columns()+" FROM "+u.table+" WHERE "+u.column+" = ? AND username = ?",
		id, username))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "User permission not found")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, status, v)
}

func (s *service) listUserAccess(u userScope) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue(u.column)
		if s.exists(w, r, u, id) {
			s.replyList(w, r, u.scan, "SELECT "+u.columns()+" FROM "+u.table+" WHERE "+u.column+" = ?", id)
		}
	}
}

func (s *service) getUserAccess(u userScope) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue(u.column)
		if s.exists(w, r, u, id) {
			s.userPermission(w, r, u, id, r.PathValue("username"), http.StatusOK)
		}
	}
}

func (s *service) grantUserAccess(u userScope) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := readStrings(w, r, str{name: "username", required: true, min: 1, max: 255},
			str{name: "permission_level", required: true, pattern: levelPattern})
		id := r.PathValue(u.column)
		if !ok || !s.mayManage(w, r, u, id) {
			return
		}
		now := utcnow()
		_, err := s.db.ExecContext(r.Context(), "INSERT INTO "+u.table+" ("+u.columns()+") VALUES (?, ?, ?, ?, ?, ?)",
			"pup_"+randomHex(12), id, *v["username"], *v["permission_level"], now, now)
		if mysql.Duplicate(err) { // 유일 키(uq_project_user·uq_workspace_user)로 — 동시에 와도 409 하나
			httpError(w, r, http.StatusConflict, fmt.Sprintf("User '%s' already has a permission on this %s", *v["username"], u.noun))
			return
		}
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		s.userPermission(w, r, u, id, *v["username"], http.StatusCreated)
	}
}

func (s *service) updateUserAccess(u userScope) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, ok := readStrings(w, r, str{name: "permission_level", required: true, pattern: levelPattern})
		id, username := r.PathValue(u.column), r.PathValue("username")
		if !ok || !s.mayManage(w, r, u, id) {
			return
		}
		res, err := s.db.ExecContext(r.Context(), "UPDATE "+u.table+" SET permission_level = ?, updated_at = ? WHERE "+u.column+
			" = ? AND username = ?", *v["permission_level"], utcnow(), id, username)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 0 {
			httpError(w, r, http.StatusNotFound, "User permission not found")
			return
		}
		s.userPermission(w, r, u, id, username, http.StatusOK)
	}
}

func (s *service) revokeUserAccess(u userScope) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue(u.column)
		if s.mayManage(w, r, u, id) {
			s.deleteOr404(w, r, "User permission not found", "DELETE FROM "+u.table+" WHERE "+u.column+" = ? AND username = ?",
				id, r.PathValue("username"))
		}
	}
}
