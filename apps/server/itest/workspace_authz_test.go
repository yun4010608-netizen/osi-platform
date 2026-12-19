//go:build integration

package itest

import (
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"testing"

	"osi/internal/pyjson"
)

// workspace 서비스 8a-1: 건강 상태, 라우팅 오류 형식, /internal/authorize 판정, 팀·사용자 정리 (parity/test_workspace.py).

func TestWorkspaceHealth(t *testing.T) {
	ws, _ := wsSetup(t)
	v := wsView(do(t, ws, wsReq("GET", "/health", nil)), ws)
	wsPut(wsField(wsField(v[1], "services"), "database"), "latency_ms", "<ms>")
	if v[0] != 200 || wsField(v[1], "status") != "healthy" {
		t.Fatalf("건강 상태 %v", v)
	}
	golden(t, "workspace/health", v)
}

func TestWorkspaceRoutingErrors(t *testing.T) {
	ws, _ := wsSetup(t)
	views := []any{
		wsView(do(t, ws, wsReq("GET", "/no/such/path", nil)), ws),
		wsView(do(t, ws, wsReq("GET", "/internal/authorize", nil)), ws),                     // 405, Allow 헤더 없음
		wsView(do(t, ws, wsJSON("POST", "/internal/authorize/", nil, pyjson.Object{})), ws), // 슬래시 307
		wsView(do(t, ws, wsReq("GET", "/nope", map[string]string{"X-Request-ID": "req-1"})), ws),
	}
	last := views[3].([]any)
	if e := wsField(last[1], "error"); last[0] != 404 || wsField(e, "request_id") != "req-1" || wsField(e, "code") != "NOT_FOUND" {
		t.Errorf("없는 경로 %v", last)
	}
	golden(t, "workspace/routing_errors", views)
}

// wsAuthorizeBodies 는 parity 의 AUTHORIZE_BODIES 다 (nil 은 본문 없음).
var wsAuthorizeBodies = []any{
	nil, "x", []any{}, pyjson.Object{},
	wsO("subject", "x", "resource", []any{}, "action", 1),
	wsO("subject", wsO("identity", 5, "roles", "a", "teams", []any{1, "b"}, "admin_teams", nil),
		"resource", wsO("kind", "run", "id", 3, "parent", "p"), "action", nil),
	wsO("subject", wsO("identity", "u"), "resource", wsO("kind", "variable", "id", "v", "parent", wsO("kind", "x")), "action", "read"),
}

func TestWorkspaceAuthorizeValidation(t *testing.T) {
	ws, _ := wsSetup(t)
	for i, body := range wsAuthorizeBodies {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			views := []any{
				wsView(do(t, ws, wsJSON("POST", "/internal/authorize", nil, body)), ws),
				wsView(do(t, ws, wsContent("POST", "/internal/authorize", "{not json", nil)), ws),
			}
			golden(t, "workspace/authorize_validation_"+strconv.Itoa(i), views)
		})
	}
}

// 주체 × 리소스 × 액션 전수. 이 실행만의 자료를 넣고 parity 와 같은 꼴의 요청을 보낸다.
func TestWorkspaceAuthorizeDecisions(t *testing.T) {
	ws, db := wsSetup(t)
	ids := wsSeed(t, db, "wg"+randHex(6))
	subjects := []any{
		wsO("identity", "boss", "roles", []any{"administrator"}),
		wsO("identity", "u-plan", "roles", []any{"operator"}, "teams", []any{ids["t1"]}),
		wsO("identity", "u-plan", "roles", []any{"viewer"}, "teams", []any{ids["t1"]}),
		wsO("identity", "u-odd", "roles", []any{"operator"}, "teams", []any{ids["t1"]}),
		wsO("identity", "nobody", "roles", []any{"operator"}, "teams", []any{ids["t1"], ids["t2"]}),
		wsO("identity", "u-plan", "roles", []any{"operator"}, "teams", []any{ids["t2"]}),
		wsO("identity", "u-plan", "roles", []any{"operator"}, "teams", []any{}),
		wsO("identity", "lead", "roles", []any{"viewer"}, "teams", []any{}, "admin_teams", []any{ids["t1"]}, "auth_type", "api_token"),
	}
	resources := []any{
		wsO("kind", "project", "id", ids["p"]), wsO("kind", "project", "id", ids["q"]), wsO("kind", "project", "id", "missing"),
		wsO("kind", "workspace", "id", ids["w"]), wsO("kind", "workspace", "id", ids["w2"]), wsO("kind", "workspace", "id", "missing"),
		wsO("kind", "run", "id", ids["r"]), wsO("kind", "run", "id", ids["r2"]), wsO("kind", "run", "id", ids["r3"]),
		wsO("kind", "variable", "id", ids["v1"]), wsO("kind", "variable", "id", ids["v2"]), wsO("kind", "variable", "id", ids["v3"]),
		wsO("kind", "variable", "id", "x", "parent", wsO("kind", "workspace", "id", ids["w"])),
		wsO("kind", "variable", "id", "missing"), wsO("kind", "unknown", "id", ids["p"]),
	}
	out, reasons := []any{}, map[string]bool{}
	for _, subject := range subjects {
		for _, resource := range resources {
			for _, action := range []string{"read", "plan", "apply", "admin"} {
				r := do(t, ws, wsJSON("POST", "/internal/authorize", nil, wsO("subject", subject, "resource", resource, "action", action)))
				out = append(out, []any{r.Status, r.Ordered})
				reason, _ := wsField(r.Ordered, "reason").(string)
				reasons[reason] = true
			}
		}
	}
	if len(out) != 8*15*4 {
		t.Fatalf("판정 수 %d", len(out))
	}
	// 판정의 모든 갈래를 지났다 (팀 인가가 켜져 있어 flag_disabled_open 은 없다)
	got := []string{}
	for r := range reasons {
		got = append(got, r)
	}
	sort.Strings(got)
	want := []string{"administrator_bypass", "granted", "no_team_grant", "no_teams", "no_user_grant", "not_found", "role_ceiling", "team_admin_grant"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("판정 갈래 %v", got)
	}
	golden(t, "workspace/authorize_decisions", out)
}

// 팀·사용자 정리: 지운 수, 다시 불러도 성공한다 (멱등).
func TestWorkspaceCleanupRoutes(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "wc" + randHex(6)
	ids := wsSeed(t, db, tag)
	user, mail := "user-"+tag, "user-"+tag+"@example.com"
	wsExec(t, db, "INSERT INTO workspace_access (id, workspace_id, team_id) VALUES (?, ?, ?)", uuid4(), ids["w"], ids["t1"])
	for _, p := range [][4]string{{"project_user_permission", "project_id", ids["p"], user},
		{"project_user_permission", "project_id", ids["q"], mail}, {"workspace_user_permission", "workspace_id", ids["w"], user}} {
		wsExec(t, db, "INSERT INTO "+p[0]+" (id, "+p[1]+", username, permission_level) VALUES (?, ?, ?, 'read')", uuid4(), p[2], p[3])
	}
	steps := []any{}
	for _, rq := range []request{
		wsReq("POST", "/internal/team-cleanup/"+ids["t1"], nil),
		{Method: "POST", Path: "/internal/user-cleanup/" + user, Params: url.Values{"email": {mail}}},
		wsReq("POST", "/internal/team-cleanup/"+ids["t1"], nil),
	} {
		r := do(t, ws, rq)
		steps = append(steps, []any{r.Status, r.Ordered})
	}
	want := []any{
		[]any{200, map[string]any{"project_access_deleted": 1, "workspace_access_deleted": 1}},
		[]any{200, map[string]any{"project_user_permission_deleted": 2, "workspace_user_permission_deleted": 1}},
		[]any{200, map[string]any{"project_access_deleted": 0, "workspace_access_deleted": 0}},
	}
	if !jsonEqual(t, steps, want) {
		t.Errorf("정리 %v", steps)
	}
	nobody := wsView(do(t, ws, wsReq("POST", "/internal/user-cleanup/nobody-at-all", nil)), ws)
	golden(t, "workspace/cleanup_routes", map[string]any{"steps": steps, "unknown_user": nobody})
}
