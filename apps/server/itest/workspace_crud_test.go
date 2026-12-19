//go:build integration

package itest

import (
	"database/sql"
	"regexp"
	"strings"
	"testing"

	"osi/internal/pyjson"
)

// workspace 서비스 8b-2b·8b-3: 워크스페이스 CRUD (목록 요약·잠금·이름 바꾸기), 변수·변수 주입·프로젝트 정책 (parity/test_workspace.py).

var (
	wsWorkspaceID = regexp.MustCompile(`\bws_[0-9a-f]{12}\b`)
	wsVarID       = regexp.MustCompile(`\b(var|pp)_[0-9a-f]{12}\b`)
)

// wsRunRow 는 _run_row 다.
func wsRunRow(t *testing.T, db *sql.DB, rid, wid, status, created, op string, add any) {
	t.Helper()
	wsExec(t, db, "INSERT INTO runs (id, workspace_id, operation, status, triggered_by, is_speculative, queue_position, priority,"+
		" plan_ai_summary_status, policy_status, created_by, resources_to_add, resources_to_change, resources_to_destroy, created_at)"+
		" VALUES (?, ?, ?, ?, 'api', 0, 0, 0, 'none', 'none', 'system', ?, 1, NULL, ?)", rid, wid, op, status, add, created)
}

func TestWorkspaceCRUD(t *testing.T) {
	ws, db := wsSetup(t)
	fake := base(t, "fake")
	tag := "wsc" + randHex(6)
	org, org2 := "org-"+tag, "org2-"+tag
	for _, o := range []string{org, org2} {
		wsOrg(t, db, o, "name "+o, "slug-"+o)
	}
	P1, P2, PD := "P1-"+tag, "P2-"+tag, "PD-"+tag
	for _, p := range [][2]any{{P1, nil}, {P2, nil}, {PD, "2026-12-01 00:00:00"}} {
		wsExec(t, db, "INSERT INTO projects (id, name, organization_id, deleted_at) VALUES (?, ?, ?, ?)", p[0], p[0], org, p[1])
	}
	wsExec(t, db, "INSERT INTO project_access (id, project_id, team_id, access_level) VALUES (?, ?, 'team-a', 'read')", "pa-"+tag, P1)
	wsExec(t, db, "INSERT INTO project_user_permission (id, project_id, username, permission_level) VALUES (?, ?, 'writer', 'write'),"+
		" (?, ?, 'planner', 'plan')", "pw-"+tag, P1, "pp-"+tag, P1)
	writer := map[string]string{"X-Subject-User": "writer", "X-Subject-Roles": "operator"}
	planner := map[string]string{"X-Subject-User": "planner", "X-Subject-Roles": "operator"}
	out, ids := []any{}, map[string]string{}
	seen := len(wsFakeList(t, fake, "/test/state-calls"))
	locks := func(list ...any) { do(t, fake, wsJSON("POST", "/test/locks", nil, append([]any{}, list...))) }
	defer locks() // 시험이 중간에 멈춰도 가짜 lock 목록을 비운다

	// status_counts 의 키 순서(GROUP BY)는 기대값 비교(키 순서를 보지 않는다)에 상관없다
	call := func(method, path string, headers map[string]string, keep string, body any) {
		r := do(t, ws, wsJSON(method, path, headers, body))
		if keep != "" {
			id, ok := wsField(r.Ordered, "id").(string)
			if !ok {
				t.Fatalf("%s %s → %d %s", method, path, r.Status, r.Body)
			}
			ids[keep] = id
		}
		out = append(out, wsSubAll(wsNorm(wsView(r, ws), tag), wsWorkspaceID, "<ws>"))
	}
	baseWS := wsO("project_id", P1, "organization_id", org)
	// 생성: 검증기(이름 패턴·버전·작업 디렉토리·승인 수), 없는·지운 프로젝트, 사용자 권한(plan 403, write·조직 관리자·내부 허용), 중복
	call("POST", "/api/v1/workspaces/", nil, "", pyjson.Object{})
	call("POST", "/api/v1/workspaces/", nil, "", wsO("name", "bad name!", "project_id", "", "organization_id", strings.Repeat("x", 37),
		"opentofu_version", "1.9.0", "working_directory", "../x", "required_approvals", 0, "auto_apply", "maybe", "tags", "a"))
	call("POST", "/api/v1/workspaces/", nil, "", wsWith(baseWS, "name", "v", "opentofu_version", "abc", "working_directory", "a//b"))
	call("POST", "/api/v1/workspaces/", nil, "", wsWith(baseWS, "name", "v", "opentofu_version", "2", "required_approvals", nil))
	call("POST", "/api/v1/workspaces/", nil, "", wsWith(baseWS, "project_id", "nope-"+tag, "name", "n"))
	call("POST", "/api/v1/workspaces/", nil, "", wsWith(baseWS, "project_id", PD, "name", "n"))
	call("POST", "/api/v1/workspaces/", planner, "", wsWith(baseWS, "name", "n"))
	call("POST", "/api/v1/workspaces/", wsStranger, "", wsWith(baseWS, "name", "n"))
	call("POST", "/api/v1/workspaces/", writer, "A", wsWith(baseWS, "name", "alpha", "tags", []any{"t1", "t2"}, "opentofu_version", " v1.10.2 ",
		"working_directory", "/infra/vpc/", "branch", "dev", "approval_required", true))
	call("POST", "/api/v1/workspaces/", wsAdmin, "B", wsWith(baseWS, "name", "beta", "auto_apply", true, "vcs_branch", "main",
		"branch", "dev", "tags", []any{"t1"}, "file_trigger_patterns", []any{"*.tf"}))
	call("POST", "/api/v1/workspaces/", nil, "C", wsO("project_id", P2, "organization_id", org, "name", "gamma", "opentofu_version", "latest"))
	call("POST", "/api/v1/workspaces/", nil, "E", wsO("project_id", P2, "organization_id", org2, "name", "alpha"))
	call("POST", "/api/v1/workspaces/", wsAdmin, "", wsWith(baseWS, "name", "alpha"))
	A, B, C, E := ids["A"], ids["B"], ids["C"], ids["E"]
	// 조회: 조직·프로젝트 이름을 채운다
	call("GET", "/api/v1/workspaces/"+A, nil, "", nil)
	call("GET", "/api/v1/workspaces/"+E, nil, "", nil) // 다른 조직의 같은 이름
	call("GET", "/api/v1/workspaces/nope-"+tag, nil, "", nil)
	// 최근 Run (queued 는 빼고 가장 최근), 잠금 목록
	wsRunRow(t, db, "r1-"+tag, A, "applied", "2026-12-01 00:00:00", "apply", 3)
	wsRunRow(t, db, "r2-"+tag, A, "planned", "2026-12-02 00:00:00", "plan", nil)
	wsRunRow(t, db, "r3-"+tag, A, "queued", "2026-12-03 00:00:00", "plan", nil)
	wsRunRow(t, db, "r4-"+tag, B, "queued", "2026-12-03 00:00:00", "plan", nil)
	wsRunRow(t, db, "r5-"+tag, C, "errored", "2026-12-04 00:00:00", "plan", nil)
	locks(wsO("workspace_id", A), wsO("workspace_id", C))
	lst := "/api/v1/workspaces/?organization_id=" + org
	for _, q := range []string{"", "&status=idle", "&status=planned", "&status=", "&locked=true", "&locked=1&status=errored", "&name=ALP",
		"&name=%25", "&tag=t1", "&tag=t", "&project_id=" + P2, "&limit=1&offset=1", "&limit=2", "&limit=0", "&limit=101", "&offset=-1",
		"&locked=maybe&limit=x"} {
		call("GET", lst+q, nil, "", nil)
	}
	call("GET", lst, wsTeamAMember, "", nil)
	call("GET", lst, wsNoTeam, "", nil)
	// 태그 필터: Go 는 거른 전체가 total 이다 (Python 은 쪽을 자른 뒤 걸러 그 쪽의 수였다, 결함 8·결정 3)
	tagged, _ := do(t, ws, wsReq("GET", lst+"&tag=t1&limit=1", nil)).Decoded.(map[string]any)
	locks(wsO("workspace_id", "boom"))
	call("GET", lst+"&locked=true", nil, "", nil)
	locks()
	// 수정: 이름 바꾸기(state 이름 바꾸기·무효화), 중복 409, state 실패 502, null 이름, 승인 설정, 검증기, 프로젝트 옮기기, 없음
	w := "/api/v1/workspaces/" + A
	call("PUT", w, nil, "", wsO("name", "alpha2", "description", "new", "tags", []any{"x"}))
	call("PUT", w, nil, "", wsO("name", "beta"))
	call("PUT", w, nil, "", wsO("name", "x-fail"))
	call("PUT", w, nil, "", wsO("name", nil, "description", nil))
	call("PUT", w, nil, "", wsO("approval_required", true, "required_approvals", 2))
	call("PUT", w, nil, "", wsO("required_approvals", 0, "opentofu_version", "1.2", "working_directory", "./x", "name", "bad name"))
	call("PUT", w, nil, "", wsO("opentofu_version", nil, "working_directory", " /a/b/ ", "project_id", P2))
	call("PUT", w, nil, "", pyjson.Object{})
	call("PUT", "/api/v1/workspaces/nope-"+tag, nil, "", wsO("name", "z"))
	call("GET", w, nil, "", nil)
	// 삭제: state 무효화, 다시 지우면 404, 지운 이름을 다시 쓴다
	call("DELETE", "/api/v1/workspaces/"+B, nil, "", nil)
	call("DELETE", "/api/v1/workspaces/"+B, nil, "", nil)
	call("GET", "/api/v1/workspaces/"+B, nil, "", nil)
	call("POST", "/api/v1/workspaces/", wsAdmin, "", wsWith(baseWS, "name", "beta"))
	calls := []any{}
	for _, c := range wsFakeList(t, fake, "/test/state-calls")[seen:] {
		calls = append(calls, wsSubAll(wsNorm(c, tag), wsWorkspaceID, "<ws>"))
	}
	text := wsText(calls)
	if !strings.Contains(text, "rename") || !strings.Contains(text, "invalidate") {
		t.Errorf("state 호출 %v", calls)
	}
	// t1 은 alpha·beta 둘. limit=1 이면 거른 전체 2, 쪽은 [alpha]
	names := []any{}
	list, _ := tagged["workspaces"].([]any)
	for _, x := range list {
		names = append(names, x.(map[string]any)["name"])
	}
	if !jsonEqual(t, map[string]any{"total": tagged["total"], "names": names}, map[string]any{"total": 2, "names": []any{"alpha"}}) {
		t.Errorf("태그 필터 %v", tagged)
	}
	golden(t, "workspace/workspace_crud", map[string]any{"responses": out, "state_calls": calls})
}

func TestWorkspaceVariablesAndProjectPolicies(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "var" + randHex(6)
	org := "org-" + tag
	wsOrg(t, db, org, org, org)
	P, PD, P2 := "P-"+tag, "PD-"+tag, "P2-"+tag
	for _, p := range [][2]any{{P, nil}, {PD, "2026-12-01 00:00:00"}, {P2, nil}} {
		wsExec(t, db, "INSERT INTO projects (id, name, organization_id, deleted_at) VALUES (?, ?, ?, ?)", p[0], p[0], org, p[1])
	}
	W, WD, W2 := "W-"+tag, "WD-"+tag, "W2-"+tag
	wsWorkspaceRow(t, db, W, P, org, nil, nil, nil)
	wsWorkspaceRow(t, db, WD, P, org, "2026-12-02 00:00:00", nil, nil)
	wsWorkspaceRow(t, db, W2, P2, org, nil, nil, nil)
	out := []any{}
	callRq := func(rq request, keep *[]string) {
		r := do(t, ws, rq)
		if keep != nil {
			if id, ok := wsField(r.Ordered, "id").(string); ok {
				*keep = append(*keep, id)
			}
		}
		v := wsNorm(wsView(r, ws), tag).([]any)
		if items, ok := wsField(v[1], "items").([]any); ok && strings.Contains(rq.Path, "variables") { // 목록 순서는 무작위 id 순이다
			wsPut(v[1], "items", wsSortBy(items, func(i any) string { return wsVarID.ReplaceAllString(wsRepr(i), "") }))
		}
		out = append(out, wsSubAll(v, wsVarID, "<id>"))
	}
	call := func(method, path string, keep *[]string, body any) { callRq(wsJSON(method, path, nil, body), keep) }

	pv := "/api/v1/projects/" + P + "/variables"
	created := []string{}
	// 프로젝트 변수: 검증(필드·키 규칙), 값 검증 400, 중복 409, 분류가 다르면 따로, 민감 값은 가린다, 지운·없는 프로젝트 404
	call("GET", pv, nil, nil)
	for _, b := range []any{pyjson.Object{}, wsO("key", "", "category", "x", "variable_type", "y", "sensitive", "maybe", "value", 5),
		wsO("key", "1bad"), wsO("key", "has-dash", "category", "env"), wsO("key", "ok", "category", nil)} {
		call("POST", pv, nil, b)
	}
	callRq(wsContent("POST", pv, "{", nil), nil)
	for _, b := range []any{wsO("key", "region", "value", "ap-northeast-2"), wsO("key", "region", "value", "dup"),
		wsO("key", "region", "category", "env", "value", "e"),
		wsO("key", "n", "variable_type", "number", "value", "abc"), wsO("key", "n", "variable_type", "number", "value", " 1e3 "),
		wsO("key", "b", "variable_type", "boolean", "value", "yes"), wsO("key", "b", "variable_type", "boolean", "value", "TRUE"),
		wsO("key", "h", "variable_type", "hcl", "value", "{a"), wsO("key", "h", "variable_type", "hcl", "value", "{ a = 1 }"),
		wsO("key", "h2", "variable_type", "hcl", "value", "[1, 2]"), wsO("key", "secret", "value", "s3cr3t", "sensitive", true),
		wsO("key", "q", "value", `a"b\c`), wsO("key", "none")} {
		call("POST", pv, &created, b)
	}
	call("POST", "/api/v1/projects/"+PD+"/variables", nil, wsO("key", "x"))
	call("POST", "/api/v1/projects/nope-"+tag+"/variables", nil, wsO("key", "x"))
	call("GET", pv, nil, nil)
	if len(created) < 3 {
		t.Fatalf("만든 변수 %v", created)
	}
	region, n := created[0], created[2]
	// 수정: 값, 형식이 바뀐 값과 안 맞으면 400, 빈 값은 검증하지 않음, 키 규칙(분류 없으면 Terraform), 없는 변수, 지운 프로젝트
	call("PATCH", pv+"/"+region, nil, wsO("value", "us-east-1", "sensitive", true))
	call("PATCH", pv+"/"+region, nil, wsO("variable_type", "number"))
	call("PATCH", pv+"/"+n, nil, wsO("value", ""))
	call("PATCH", pv+"/"+n, nil, wsO("key", "9x"))
	call("PATCH", pv+"/"+n, nil, wsO("key", "renamed", "category", "env", "value", nil))
	call("PATCH", pv+"/var_000000000000", nil, wsO("value", "x"))
	call("PATCH", "/api/v1/projects/"+PD+"/variables/"+n, nil, wsO("value", "x"))
	call("DELETE", pv+"/"+created[1], nil, nil)
	call("DELETE", pv+"/"+created[1], nil, nil)
	call("GET", pv, nil, nil)
	// 워크스페이스 변수: 목록은 워크스페이스를 확인하지 않는다, 만들기는 지운 것도 404, 수정·삭제는 범위만 본다
	wv := "/api/v1/workspaces/" + W + "/variables"
	call("GET", "/api/v1/workspaces/nope-"+tag+"/variables", nil, nil)
	call("POST", "/api/v1/workspaces/"+WD+"/variables", nil, wsO("key", "x"))
	call("POST", "/api/v1/workspaces/nope-"+tag+"/variables", nil, wsO("key", "x"))
	wcreated := []string{}
	call("POST", wv, &wcreated, wsO("key", "ws_var", "value", "w"))
	if len(wcreated) != 1 {
		t.Fatalf("워크스페이스 변수 %v", out[len(out)-1])
	}
	call("GET", wv, nil, nil)
	call("PATCH", "/api/v1/workspaces/nope-"+tag+"/variables/"+wcreated[0], nil, wsO("value", "x"))
	call("PATCH", wv+"/"+wcreated[0], nil, wsO("value", "w2"))
	call("DELETE", wv+"/"+wcreated[0], nil, nil)
	// 주입: 순서가 정해지게 id 를 정해 넣는다 (조직 → 변수 세트 → 프로젝트 → 워크스페이스, 마지막 값이 이기되 자리는 처음)
	for _, r := range [][7]any{{"o1", "a", "org-a", "terraform", "string", "organization", org}, {"o2", "e", "org-e", "env", "string", "organization", org},
		{"s1", "a", "set-a", "terraform", "string", "variable_set", "vs-" + tag},
		{"p1", "b", "2", "terraform", "number", "project", P2}, {"p2", "a", `pro"j\a`, "terraform", "string", "project", P2},
		{"w1", "c", "TRUE", "terraform", "boolean", "workspace", W2}, {"w2", "a", "ws-a", "terraform", "string", "workspace", W2},
		{"w3", "h", "{x=1}", "terraform", "hcl", "workspace", W2}, {"w4", "e", "ws-e", "env", "string", "workspace", W2},
		{"w5", "nul", nil, "terraform", "string", "workspace", W2}, {"w6", "s", "sec", "terraform", "string", "workspace", W2}} {
		wsExec(t, db, "INSERT INTO variables (id, `key`, value, category, variable_type, `sensitive`, scope, scope_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
			"v-"+tag+"-"+r[0].(string), r[1], r[2], r[3], r[4], r[0] == "w6", r[5], r[6])
	}
	wsExec(t, db, "INSERT INTO variable_sets (id, name, organization_id) VALUES (?, ?, ?)", "vs-"+tag, "vs-"+tag, org)
	wsExec(t, db, "INSERT INTO variable_set_assignments (id, variable_set_id, workspace_id) VALUES (?, ?, ?)", "vsa-"+tag, "vs-"+tag, W2)
	inj := "/internal/variables/inject"
	for _, b := range []any{[]any{}, "x", pyjson.Object{}, wsO("workspace_id", W2), wsO("workspace_id", W2, "project_id", ""),
		wsO("workspace_id", W2, "project_id", P2, "organization_id", org), wsO("workspace_id", W2, "project_id", P2)} {
		call("POST", inj, nil, b)
	}
	// 정책: 조직 범위 enabled ∪ 부착 enabled (id 로 합친다), 부착 검증·404·409, 목록은 이름순, 해제
	for _, p := range [][4]any{{"on", "organization", 1, org}, {"off", "organization", 0, org}, {"p1", "project", 1, org},
		{"p2", "project", 0, org}, {"other", "organization", 1, "other-" + tag}} {
		wsExec(t, db, "INSERT INTO policies (id, organization_id, name, description, rego, enforcement_level, scope, enabled, created_by, created_at, updated_at)"+
			" VALUES (?, ?, ?, '', 'package osi', 'mandatory', ?, ?, 'alice', '2026-12-01 00:00:00', '2026-12-01 00:00:00')",
			"pol-"+p[0].(string)+"-"+tag, p[3], "z-"+p[0].(string)+"-"+tag, p[1], p[2])
	}
	pp := "/api/v1/projects/" + P + "/policies"
	call("GET", "/api/v1/projects/"+P+"/effective-policies", nil, nil)
	for _, b := range []any{pyjson.Object{}, wsO("policy_id", strings.Repeat("x", 37)), wsO("policy_id", "nope-"+tag)} {
		call("POST", pp, nil, b)
	}
	call("POST", "/api/v1/projects/"+PD+"/policies", nil, wsO("policy_id", "pol-p1-"+tag))
	for _, pid := range []string{"p1", "p2", "on", "p1"} {
		call("POST", pp, nil, wsO("policy_id", "pol-"+pid+"-"+tag))
	}
	call("GET", pp, nil, nil)
	call("GET", "/api/v1/projects/"+P+"/effective-policies", nil, nil)
	call("GET", "/api/v1/projects/"+PD+"/effective-policies", nil, nil)
	call("DELETE", pp+"/pol-p2-"+tag, nil, nil)
	call("DELETE", pp+"/pol-p2-"+tag, nil, nil)
	call("DELETE", "/api/v1/projects/nope-"+tag+"/policies/pol-p1-"+tag, nil, nil)
	call("GET", "/api/v1/projects/nope-"+tag+"/policies", nil, nil)

	joined := wsText(out)
	for _, s := range []string{"TF_VAR_a", "ws-a", "dict_type"} {
		if !strings.Contains(joined, s) {
			t.Errorf("%q 가 없다", s)
		}
	}
	golden(t, "workspace/variables", out)
}
