//go:build integration

package itest

import (
	"database/sql"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"osi/internal/pyjson"
)

// workspace 서비스 8b-1·8b-2a: 프로젝트·워크스페이스 팀·사용자 접근 관리, 프로젝트 CRUD·역할 ARN·VCS 트리거 (parity/test_workspace.py).

var (
	wsAccessID = regexp.MustCompile(`\b(pa|pup|wa)_[0-9a-f]{12}\b`)
	wsProjID   = regexp.MustCompile(`\bproj_[0-9a-f]{12}\b`)
)

// wsSeedAccess 는 _seed_access 다: 프로젝트 P(소유자 owner-u)·Q·D(지움), 워크스페이스 W1·W2·WD(지움)는 P, WQ 는 Q, WX 는 D 아래.
func wsSeedAccess(t *testing.T, db *sql.DB, tag string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, k := range []string{"org", "P", "Q", "D", "W1", "W2", "WD", "WQ", "WX"} {
		ids[k] = k + "-" + tag
	}
	wsOrg(t, db, ids["org"], "org "+tag, "org-"+tag)
	for _, p := range [][3]any{{ids["P"], "owner-u", nil}, {ids["Q"], nil, nil}, {ids["D"], nil, "2026-12-01 00:00:00"}} {
		wsExec(t, db, "INSERT INTO projects (id, name, organization_id, owner, deleted_at) VALUES (?, ?, ?, ?, ?)", p[0], p[0], ids["org"], p[1], p[2])
	}
	for _, w := range [][3]any{{ids["W1"], ids["P"], nil}, {ids["W2"], ids["P"], nil}, {ids["WD"], ids["P"], "2026-12-01 00:00:00"},
		{ids["WQ"], ids["Q"], nil}, {ids["WX"], ids["D"], nil}} {
		wsExec(t, db, "INSERT INTO workspaces (id, name, project_id, organization_id, trigger_type, trigger_enabled, file_trigger_enabled,"+
			" file_trigger_patterns, pr_trigger_enabled, auto_apply_mode, include_submodules, approval_required,"+
			" required_approvals, plan_ai_summary_enabled, deleted_at)"+
			" VALUES (?, ?, ?, ?, 'vcs', 0, 0, '[]', 0, 'disabled', 0, 0, 1, 0, ?)", w[0], w[0], w[1], ids["org"], w[2])
	}
	return ids
}

func TestWorkspaceAccessManagement(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "acc" + randHex(6)
	ids := wsSeedAccess(t, db, tag)
	P, Q, D, W1, W2, WD, WQ, WX := ids["P"], ids["Q"], ids["D"], ids["W1"], ids["W2"], ids["WD"], ids["WQ"], ids["WX"]
	out := []any{}
	callRq := func(rq request) {
		r := do(t, ws, rq)
		v := wsView(r, ws)
		if items, ok := wsField(v[1], "items").([]any); ok { // 목록 순서는 무작위 id 순이라 id 를 빼고 정렬한다 (원본 값의 repr 로)
			v[1] = wsWith(v[1].(pyjson.Object), "items", wsSortBy(items, func(i any) string { return wsAccessID.ReplaceAllString(wsRepr(i), "") }))
			v[2], v[3] = "", false // parity 는 응답을 새로 만들어 Location·Allow 가 없다
		}
		v = wsNorm(v, tag).([]any)
		v[1] = wsNormAll(wsSubAll(v[1], wsAccessID, "<id>"), "")
		out = append(out, v)
	}
	call := func(method, path string, headers map[string]string, body any) {
		callRq(wsJSON(method, path, headers, body))
	}
	team := func(id, level string) pyjson.Object { return wsO("team_id", id, "access_level", level) }
	user := func(name, level string) pyjson.Object { return wsO("username", name, "permission_level", level) }

	gates, users := "/api/v1/projects/"+P+"/team-access", "/api/v1/projects/"+P+"/user-access"
	// 게이트 부여: 검증, 내부 호출, 중복, auth 에 없는 팀·auth 오류, 지운 프로젝트, team admin 범위
	call("GET", gates, nil, nil)
	call("POST", gates, nil, pyjson.Object{})
	call("POST", gates, nil, team(strings.Repeat("x", 37), "owner"))
	callRq(wsContent("POST", gates, "nope", nil))
	call("POST", gates, nil, team("team-a", "read"))
	call("POST", gates, nil, team("team-a", "write"))
	call("POST", gates, nil, team("team-zzz", "read"))
	call("POST", gates, nil, team("team-boom", "read"))
	call("POST", "/api/v1/projects/"+D+"/team-access", nil, team("team-a", "read"))
	call("POST", gates, wsTeamAAdmin, team("team-b", "read"))
	call("POST", "/api/v1/projects/"+Q+"/team-access", wsTeamAAdmin, team("team-a", "read"))
	call("POST", gates, wsOwner, team("team-b", "read"))
	call("POST", gates, wsAdmin, team("team-b", "write"))
	call("POST", gates, wsAdmin, team("team-c", "plan"))
	// 목록·하나 (이름: Alpha, 빈 이름·이름 없음은 null)
	call("GET", gates, nil, nil)
	call("GET", gates+"/team-a", nil, nil)
	call("GET", gates+"/team-zzz", nil, nil)
	call("GET", "/api/v1/projects/"+D+"/team-access/team-a", nil, nil)
	// 수정: team admin 은 자기 팀 게이트만 (결함 1), 같은 값으로 다시, 없는 게이트, 잘못된 값
	call("PUT", gates+"/team-b", wsTeamAAdmin, wsO("access_level", "read"))
	call("PUT", gates+"/team-a", wsTeamAAdmin, wsO("access_level", "admin"))
	call("PUT", gates+"/team-a", wsTeamAAdmin, wsO("access_level", "admin"))
	call("PUT", gates+"/team-zzz", wsAdmin, wsO("access_level", "read"))
	call("PUT", gates+"/team-a", wsAdmin, wsO("access_level", "owner"))
	call("PUT", "/api/v1/projects/"+Q+"/team-access/team-a", wsTeamAAdmin, wsO("access_level", "read"))
	// 정보성 effective: workspace_access 가 있으면 direct, 없으면 게이트로 inherited
	for _, w := range [][3]string{{W1, "team-a", `["read", "plan"]`}, {WD, "team-a", `["admin"]`}, {W2, "team-b", `["admin", "read"]`}} {
		id := "wa-" + w[0] + "-" + w[1]
		if len(id) > 36 {
			id = id[:36]
		}
		wsExec(t, db, "INSERT INTO workspace_access (id, workspace_id, team_id, permissions, created_at, updated_at)"+
			" VALUES (?, ?, ?, ?, '2026-12-01 00:00:00', '2026-12-01 00:00:00')", id, w[0], w[1], w[2])
	}
	for _, q := range []string{"", "?team_id=team-a", "?team_id=", "?team_id=team-zzz"} {
		call("GET", gates+"/effective"+q, nil, nil)
	}
	call("GET", "/api/v1/projects/nope-"+tag+"/team-access/effective", nil, nil)
	for _, wt := range [][2]string{{W1, "team-a"}, {W2, "team-a"}, {W1, "team-zzz"}, {WD, "team-b"}, {"nope-" + tag, "team-a"}} {
		call("GET", "/api/v1/workspaces/"+wt[0]+"/team-access/"+wt[1]+"/effective", nil, nil)
	}
	// 워크스페이스 팀 접근: 목록·하나·삭제 (지운 워크스페이스는 404)
	call("GET", "/api/v1/workspaces/"+W1+"/team-access", nil, nil)
	call("GET", "/api/v1/workspaces/"+W1+"/team-access/team-a", nil, nil)
	call("GET", "/api/v1/workspaces/"+W1+"/team-access/team-zzz", nil, nil)
	call("GET", "/api/v1/workspaces/"+WD+"/team-access", nil, nil)
	call("DELETE", "/api/v1/workspaces/"+W2+"/team-access/team-b", nil, nil)
	call("DELETE", "/api/v1/workspaces/"+W2+"/team-access/team-b", nil, nil)
	// 워크스페이스 팀 접근 추가·수정: gateway 가 보내는 모양({team_id, permission})은 늘 422 (결함 13), 프로젝트 게이트가 있어야 한다
	wacc := "/api/v1/workspaces/" + W1 + "/team-access"
	call("POST", wacc, nil, wsO("team_id", "team-c", "permission", "read"))
	call("POST", wacc, nil, wsO("team_id", "", "permissions", []any{"read", "owner", 3}))
	call("POST", wacc, nil, wsO("team_id", "team-c", "permissions", []any{"read", "owner", "x'y", `a\b`}))
	call("POST", wacc, nil, wsO("team_id", "team-zzz", "permissions", []any{"read"}))
	call("POST", "/api/v1/workspaces/"+WD+"/team-access", nil, wsO("team_id", "team-c", "permissions", []any{"read"}))
	call("POST", wacc, nil, wsO("team_id", "team-c", "permissions", []any{"read", "plan"}))
	call("POST", wacc, nil, wsO("team_id", "team-c", "permissions", []any{"read"}))
	call("PUT", wacc+"/team-c", nil, wsO("permissions", []any{"admin"}))
	call("PUT", wacc+"/team-c", nil, wsO("permissions", []any{"admin"}))
	call("PUT", wacc+"/team-zzz", nil, wsO("permissions", []any{"admin"}))
	call("PUT", wacc+"/team-c", nil, wsO("permissions", "read"))
	call("PUT", "/api/v1/workspaces/"+WD+"/team-access/team-c", nil, wsO("permissions", []any{"read"}))
	// 사용자별 권한 (프로젝트): 검증, 관리 인가(소유자·게이트 있는 팀의 관리자·조직 관리자), 중복, 수정, 회수
	call("GET", users, nil, nil)
	call("POST", users, wsOwner, pyjson.Object{})
	call("POST", users, wsOwner, user("", "owner"))
	call("POST", users, wsStranger, user("u1", "read"))
	call("POST", users, wsOwner, user("u1", "read"))
	call("POST", users, wsTeamCAdmin, user("u1", "plan"))
	call("POST", users, wsTeamCAdmin, user("u2", "plan"))
	call("POST", "/api/v1/projects/"+Q+"/user-access", wsTeamCAdmin, user("u1", "plan"))
	call("POST", "/api/v1/projects/"+D+"/user-access", wsAdmin, user("u1", "plan"))
	call("GET", users, nil, nil)
	call("GET", users+"/u1", nil, nil)
	call("GET", users+"/nobody", nil, nil)
	call("PATCH", users+"/u1", wsStranger, wsO("permission_level", "admin"))
	call("PATCH", users+"/u1", wsTeamCAdmin, wsO("permission_level", "admin"))
	call("PATCH", users+"/u1", wsTeamCAdmin, wsO("permission_level", "admin"))
	call("PATCH", users+"/nobody", wsAdmin, wsO("permission_level", "admin"))
	call("PATCH", users+"/u1", wsAdmin, wsO("permission_level", "x"))
	call("DELETE", users+"/u2", wsStranger, nil)
	call("DELETE", users+"/u2", wsOwner, nil)
	call("DELETE", users+"/u2", wsOwner, nil)
	// 사용자별 권한 (워크스페이스): 부모 프로젝트로 인가, 지운 워크스페이스·지운 프로젝트 아래 워크스페이스
	wusers := "/api/v1/workspaces/" + W1 + "/user-access"
	call("POST", wusers, wsStranger, user("u1", "read"))
	call("POST", wusers, wsTeamCAdmin, user("u1", "read"))
	call("POST", wusers, wsOwner, user("u1", "read"))
	call("POST", "/api/v1/workspaces/"+WQ+"/user-access", wsOwner, user("u1", "read"))
	call("POST", "/api/v1/workspaces/"+WX+"/user-access", wsAdmin, user("u1", "read"))
	call("GET", "/api/v1/workspaces/"+WX+"/user-access", nil, nil)
	call("GET", "/api/v1/workspaces/"+WD+"/user-access", nil, nil)
	call("GET", wusers, nil, nil)
	call("PATCH", wusers+"/u1", nil, wsO("permission_level", "write"))
	call("GET", wusers+"/u1", nil, nil)
	call("DELETE", wusers+"/u1", wsTeamCAdmin, nil)
	call("DELETE", wusers+"/u1", wsTeamCAdmin, nil)
	// 게이트 삭제: team admin 은 자기 팀만 (결함 1), 하위 워크스페이스(지운 것 포함) 접근 권한도 지운다
	call("DELETE", gates+"/team-b", wsTeamAAdmin, nil)
	call("DELETE", gates+"/team-a", wsTeamAAdmin, nil)
	call("DELETE", gates+"/team-a", wsAdmin, nil)
	call("GET", "/api/v1/workspaces/"+W1+"/team-access", nil, nil)
	call("GET", "/api/v1/workspaces/"+WD+"/team-access/team-a/effective", nil, nil)
	call("GET", gates, nil, nil)

	count := map[any]int{}
	for _, v := range out {
		count[v.([]any)[0]]++
	}
	if count[403] < 11 || count[201] < 7 || count[502] == 0 || count[409] == 0 {
		t.Errorf("상태 수 %v", count)
	}
	golden(t, "workspace/access_management", out)
}

// 프로젝트 CRUD·역할 ARN·VCS 트리거.
func TestWorkspaceProjects(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "prj" + randHex(6)
	org := "org-" + tag
	wsOrg(t, db, org, "org "+tag, org)
	out, ids := []any{}, map[string]string{}
	callRq := func(rq request, keep string) {
		r := do(t, ws, rq)
		if keep != "" {
			id, ok := wsField(r.Ordered, "id").(string)
			if !ok {
				t.Fatalf("%s %s → %d %s", rq.Method, rq.Path, r.Status, r.Body)
			}
			ids[keep] = id
		}
		v := wsNorm(wsView(r, ws), tag).([]any)
		if items, ok := wsField(v[1], "items").([]any); ok { // 목록 순서는 무작위 id 순이라 id 를 빼고 정렬한다
			wsPut(v[1], "items", wsSortBy(items, func(i any) string { return wsProjID.ReplaceAllString(wsRepr(i), "") }))
		}
		out = append(out, []any{v[0], wsSubAll(v[1], wsProjID, "<proj>"), v[2], v[3]})
	}
	call := func(method, path string, headers map[string]string, keep string, body any) {
		callRq(wsJSON(method, path, headers, body), keep)
	}
	plist := "/api/v1/projects/?organization_id=" + org
	// 생성: 검증, 조직 관리자(소유자·admin 사용자 권한), 중복, 팀 관리자(그 팀에 게이트), 다른 팀 403, 내부 호출, 팀 없는 사용자
	call("POST", "/api/v1/projects/", nil, "", pyjson.Object{})
	call("POST", "/api/v1/projects/", nil, "", wsO("name", "", "organization_id", strings.Repeat("x", 37), "default_role_arn", 5, "tags", "a",
		"team_id", strings.Repeat("x", 37)))
	callRq(wsContent("POST", "/api/v1/projects/", "{", nil), "")
	call("POST", "/api/v1/projects/", wsAdmin, "alpha", wsO("name", "alpha", "organization_id", org, "tags", []any{"t1", "t2"}))
	call("POST", "/api/v1/projects/", wsAdmin, "", wsO("name", "alpha", "organization_id", org))
	call("POST", "/api/v1/projects/", wsTeamAAdmin, "beta",
		wsO("name", "beta", "organization_id", org, "default_role_arn", "arn:aws:iam::123456789012:role/Beta"))
	call("POST", "/api/v1/projects/", wsTeamAAdmin, "", wsO("name", "gamma", "organization_id", org, "team_id", "team-b"))
	call("POST", "/api/v1/projects/", nil, "delta", wsO("name", "delta", "organization_id", org, "team_id", "team-x", "tags", nil))
	call("POST", "/api/v1/projects/", wsStranger, "", wsO("name", "eps", "organization_id", org, "team_id", ""))
	call("POST", "/api/v1/projects/", wsStranger, "eps", wsO("name", "eps", "organization_id", org))
	alpha, beta, delta, eps := ids["alpha"], ids["beta"], ids["delta"], ids["eps"]
	for _, tp := range [][2]string{{"team-a", beta}, {"team-x", delta}} {
		out = append(out, []any{"gate", wsSQL(t, db, "SELECT access_level FROM project_access WHERE project_id = ? AND team_id = ?", tp[1], tp[0])})
	}
	out = append(out, []any{"owners", wsSQL(t, db, "SELECT username, permission_level FROM project_user_permission WHERE project_id IN (?, ?, ?, ?)"+
		" ORDER BY username", alpha, beta, delta, eps)})
	// 워크스페이스: alpha 아래 W1(제공자·역할), WD(지움), beta 아래 W3, eps 아래 W4(프로젝트 변수로 역할), W5 는 역할 없음
	W1, WD, W3, W4, W5 := "W1-"+tag, "WD-"+tag, "W3-"+tag, "W4-"+tag, "W5-"+tag
	wsWorkspaceRow(t, db, W1, alpha, org, nil, "arn:aws:iam::123456789012:role/W1", "vcs-1")
	wsWorkspaceRow(t, db, WD, alpha, org, "2026-12-02 00:00:00", nil, nil)
	wsWorkspaceRow(t, db, W3, beta, org, nil, nil, nil)
	wsWorkspaceRow(t, db, W4, eps, org, nil, nil, nil)
	wsWorkspaceRow(t, db, W5, delta, org, nil, nil, nil)
	wsExec(t, db, "INSERT INTO variables (id, `key`, value, category, scope, scope_id, project_id) VALUES (?, 'default_role_arn', ?, 'terraform',"+
		" 'project', ?, ?)", "v-"+tag, "arn:aws:iam::123456789012:role/FromVar", eps, eps)
	// 목록·조회: 개수, 이름(ilike)·태그(JSON 문자열 LIKE), 팀 범위
	for _, q := range []string{"", "&name=ALP", "&name=%25", "&tag=t1", "&tag=t", "&tag=zz", "&name="} {
		call("GET", plist+q, nil, "", nil)
	}
	call("GET", plist, wsTeamAMember, "", nil)
	call("GET", plist, wsNoTeam, "", nil)
	call("GET", plist, wsAdmin, "", nil)
	call("GET", "/api/v1/projects/"+alpha, nil, "", nil)
	call("GET", "/api/v1/projects/nope-"+tag, nil, "", nil)
	// 수정: 이름, 중복 409, null 은 건너뜀, 빈 이름 422, 없음 404, 빈 본문
	call("PATCH", "/api/v1/projects/"+alpha, nil, "", wsO("name", "alpha2"))
	call("PATCH", "/api/v1/projects/"+alpha, nil, "", wsO("name", "beta"))
	call("PATCH", "/api/v1/projects/"+alpha, nil, "", wsO("name", nil, "tags", []any{"x"}, "default_role_arn", nil))
	call("PATCH", "/api/v1/projects/"+alpha, nil, "", wsO("name", "", "tags", []any{1}))
	call("PATCH", "/api/v1/projects/nope-"+tag, nil, "", wsO("name", "z"))
	call("PATCH", "/api/v1/projects/"+alpha, nil, "", pyjson.Object{})
	call("GET", "/api/v1/projects/"+alpha+"/workspaces", nil, "", nil)
	call("GET", "/api/v1/projects/nope-"+tag+"/workspaces", nil, "", nil)
	// 삭제: 워크스페이스가 남으면 409, 지운 뒤 같은 이름을 다시 만든다
	call("DELETE", "/api/v1/projects/"+alpha, nil, "", nil)
	wsExec(t, db, "UPDATE workspaces SET deleted_at = '2026-12-03 00:00:00' WHERE id = ?", W5)
	call("DELETE", "/api/v1/projects/"+delta, nil, "", nil)
	call("DELETE", "/api/v1/projects/"+delta, nil, "", nil)
	call("GET", "/api/v1/projects/"+delta, nil, "", nil)
	call("POST", "/api/v1/projects/", wsAdmin, "", wsO("name", "delta", "organization_id", org))
	// 역할 ARN: 워크스페이스 → 프로젝트 기본값 → 프로젝트 변수 → null, 지운 워크스페이스·지운 프로젝트도 본다
	for _, wid := range []string{W1, W3, W4, W5, WD, "nope-" + tag} {
		call("GET", "/api/v1/workspaces/"+wid+"/effective-role-arn", nil, "", nil)
	}
	// VCS 트리거: 제공자 없으면 400, 지운 것·없는 것 404, 수정(있는 필드만), 검증기
	trig := "/api/v1/workspaces/" + W1 + "/vcs-trigger"
	call("GET", trig, nil, "", nil)
	call("GET", "/api/v1/workspaces/"+W3+"/vcs-trigger", nil, "", nil)
	call("GET", "/api/v1/workspaces/"+WD+"/vcs-trigger", nil, "", nil)
	call("PATCH", trig, nil, "", wsO("trigger_type", "tag", "file_trigger_patterns", []any{"a/**", "*.tf"}, "auto_apply_mode", "vcs"))
	call("PATCH", trig, nil, "", wsO("trigger_type", "x", "file_trigger_patterns", []any{strings.Repeat("y", 501)}, "include_submodules", "maybe",
		"auto_apply_mode", 3))
	many := []any{}
	for i := range 51 {
		many = append(many, strconv.Itoa(i))
	}
	call("PATCH", trig, nil, "", wsO("file_trigger_patterns", many, "pr_trigger_enabled", "false"))
	call("PATCH", trig, nil, "", wsO("pr_trigger_enabled", "false", "include_submodules", 1))
	call("PATCH", trig, nil, "", pyjson.Object{})
	call("PATCH", "/api/v1/workspaces/"+W3+"/vcs-trigger", nil, "", wsO("trigger_type", "tag"))
	call("GET", trig, nil, "", nil)

	count := map[any]int{}
	for _, v := range out {
		count[v.([]any)[0]]++
	}
	if count[201] != 5 || count[409] == 0 || count[403] == 0 || count[400] == 0 {
		t.Errorf("상태 수 %v", count)
	}
	golden(t, "workspace/projects", out)
}
