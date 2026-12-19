//go:build integration

package itest

import (
	"database/sql"
	"os"
	"regexp"
	"strings"
	"testing"

	"osi/internal/pyjson"
)

// workspace 서비스 8a-2: 조직·정책·백엔드 설정·연결 시험 (parity/test_workspace.py).

func TestWorkspaceOrgReads(t *testing.T) {
	ws, _ := wsSetup(t)
	views := []any{wsView(do(t, ws, wsReq("GET", "/api/v1/org", nil)), ws)} // 307
	for _, h := range []map[string]string{nil, wsAdmin, {"X-Subject-User": "u", "X-Subject-Roles": "operator", "X-Subject-Teams": "no-such-team"},
		{"X-Subject-User": "u", "X-Subject-Roles": "operator"}} {
		v := wsView(do(t, ws, wsReq("GET", "/api/v1/org/", h)), ws)
		if v[0] != 200 {
			t.Errorf("%v → %v", h, v)
		}
		views = append(views, v)
	}
	views = append(views, wsView(do(t, ws, wsReq("GET", "/api/v1/org/runtime-settings", nil)), ws))
	views = append(views, wsView(do(t, ws, wsReq("GET", "/api/v1/org/members", nil)), ws))
	golden(t, "workspace/org_reads", views)
}

// 기본 조직의 구성원 초대·역할·삭제 (가짜 auth 의 사용자 parity-member).
func TestWorkspaceOrgMembers(t *testing.T) {
	ws, db := wsSetup(t)
	wsExec(t, db, "DELETE m FROM org_memberships m JOIN (SELECT id FROM organizations LIMIT 1) o ON m.organization_id = o.id"+
		" WHERE m.user_id IN ('parity-member', 'parity-lead')")
	call := func(method, path string, body any) []any { return wsCall(t, ws, wsJSON(method, path, nil, body), "") }
	steps := []any{
		call("POST", "/api/v1/org/members/invite", wsO("email", "member@example.com")),
		call("POST", "/api/v1/org/members/invite", wsO("email", "member@example.com", "org_role", "admin")), // 409
		call("POST", "/api/v1/org/members/invite", wsO("email", "nobody@example.com")),                      // 404
		call("POST", "/api/v1/org/members/invite", wsO("org_role", 3)),                                      // 422
		call("PUT", "/api/v1/org/members/parity-member/role", wsO("org_role", "admin")),
		call("PUT", "/api/v1/org/members/nobody/role", wsO("org_role", "admin")),
		call("GET", "/api/v1/org/members", nil),
		call("DELETE", "/api/v1/org/members/parity-member", nil),
		call("DELETE", "/api/v1/org/members/parity-member", nil), // 404
	}
	statuses := []any{}
	for _, s := range steps {
		statuses = append(statuses, s.([]any)[0])
	}
	if !jsonEqual(t, statuses, []any{200, 409, 404, 422, 200, 404, 200, 204, 404}) {
		t.Errorf("상태 %v", statuses)
	}
	members := []any{}
	list, _ := steps[6].([]any)[1].([]any)
	for _, m := range list {
		if wsField(m, "user_id") == "parity-member" {
			members = append(members, m)
		}
	}
	want := []any{map[string]any{"username": "parity-member", "email": "member@example.com", "name": "Parity Member", "org_role": "admin",
		"user_id": "parity-member"}}
	if !jsonEqual(t, members, want) {
		t.Errorf("구성원 %v", members)
	}
	golden(t, "workspace/org_members", steps)
}

func TestWorkspaceRuntimeSettings(t *testing.T) {
	ws, _ := wsSetup(t)
	const p = "/api/v1/org/runtime-settings"
	original := do(t, ws, wsReq("GET", p, nil))
	defer do(t, ws, wsContent("PUT", p, string(original.Body), nil)) // 받은 본문 그대로 되돌린다
	bodies := []any{
		wsO("max_concurrent_runs", 7, "container_cpu_request", 0.5, "container_cpu_limit", "1.5"),
		wsO("max_concurrent_runs", 0), // 0 은 응답에서 기본값 10
		wsO("max_concurrent_runs", "x", "container_cpu_limit", "abc", "container_cpu_request", []any{1}, "execution_timeout_seconds", 1.5),
		pyjson.Object{},
	}
	steps := []any{}
	for _, b := range bodies {
		steps = append(steps, wsCall(t, ws, wsJSON("PUT", p, nil, b), ""))
	}
	if wsNum(wsField(steps[0].([]any)[1], "container_cpu_request")) != 0.5 || wsNum(wsField(steps[1].([]any)[1], "max_concurrent_runs")) != 10 {
		t.Errorf("런타임 설정 %v", steps[:2])
	}
	golden(t, "workspace/runtime_settings", steps)
}

func TestWorkspacePolicies(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "pol" + randHex(6)
	ids := wsSeed(t, db, tag)
	wsExec(t, db, "UPDATE projects SET deleted_at = NOW() WHERE id = ?", ids["q"])
	const p = "/api/v1/admin/policies"
	body := wsO("name", "policy-"+tag, "rego", "package osi\ndeny[msg] { false; msg := \"x\" }", "scope", "organization")
	created := do(t, ws, wsJSON("POST", p, wsAdmin, body))
	pid := "missing"
	if m, ok := created.Decoded.(map[string]any); ok {
		if id, ok := m["id"].(string); ok {
			pid = id
		}
	}
	call := func(method, path string, b any) []any { return wsCall(t, ws, wsJSON(method, path, nil, b), tag) }
	steps := []any{
		wsNorm(wsView(created, ws), tag),
		call("POST", p, wsWith(body, "name", "p2-"+tag)), // 주체 없음 → admin
		call("POST", p, wsWith(body, "rego", "invalid rego")),
		call("POST", p, wsWith(body, "rego", "explode")),
		call("POST", p, wsO("name", "", "rego", "", "enforcement_level", "soft", "scope", "global", "description", strings.Repeat("x", 1001),
			"enabled", "maybe")),
		call("POST", p, pyjson.Object{}),
		call("GET", p+"/"+pid, nil),
		call("PUT", p+"/"+pid, wsO("rego", "invalid")),
		call("PUT", p+"/"+pid, wsO("description", "바꿈", "enabled", false, "name", nil)),
		call("PUT", p+"/pol_missing", wsO("rego", "invalid")), // 404 가 검증보다 먼저
		call("PUT", p+"/"+pid+"/projects", wsO("project_ids", []any{ids["p"], ids["q"], "missing"})),
		call("GET", p+"/"+pid+"/projects", nil),
		call("PUT", p+"/"+pid+"/projects", wsO("project_ids", []any{})),
		call("PUT", p+"/pol_missing/projects", pyjson.Object{}),
		call("DELETE", p+"/"+pid, nil),
		call("DELETE", p+"/"+pid, nil),
	}
	listed, _ := do(t, ws, wsReq("GET", p, nil)).Ordered.([]any)
	mine := []any{}
	for _, x := range listed {
		if name, _ := wsField(x, "name").(string); strings.Contains(name, tag) {
			mine = append(mine, wsNorm(x, tag))
		}
	}
	// 같은 초에 만든 둘은 created_at 이 같아 순서가 무작위 id 를 따른다: 이름순으로 비교한다
	steps = append(steps, wsSortBy(mine, func(x any) string { s, _ := wsField(x, "name").(string); return s }))
	statuses := []any{}
	for _, s := range steps[:16] {
		statuses = append(statuses, s.([]any)[0])
	}
	if !jsonEqual(t, statuses, []any{201, 201, 400, 502, 422, 422, 200, 400, 200, 404, 200, 200, 200, 404, 204, 404}) {
		t.Errorf("상태 %v", statuses)
	}
	if wsField(steps[0].([]any)[1], "created_by") != "alice" || wsField(steps[1].([]any)[1], "created_by") != "admin" {
		t.Errorf("만든 사람 %v %v", steps[0], steps[1])
	}
	names := []any{}
	items, _ := wsField(steps[10].([]any)[1], "items").([]any)
	for _, x := range items {
		names = append(names, wsField(x, "project_name"))
	}
	if !jsonEqual(t, names, []any{"p-<tag>"}) {
		t.Errorf("부착 프로젝트 %v", names)
	}
	golden(t, "workspace/policies", steps)
}

func TestWorkspaceBackendSettings(t *testing.T) {
	ws, db := wsSetup(t)
	const p = "/api/v1/admin/backend-settings"
	restore := wsSaveRows(t, db, "global_backend_settings", "id = 'global'")
	defer restore()
	wsExec(t, db, "DELETE FROM global_backend_settings WHERE id = 'global'")
	def := wsView(do(t, ws, wsReq("GET", p, nil)), ws) // 행 없음 → 기본값
	arn := "arn:aws:iam::123456789012:role/Hub"
	common := func(pairs ...any) pyjson.Object {
		return wsWith(wsO("s3_bucket", "b", "s3_region", "r", "dynamodb_table", "t", "dynamodb_region", "r"), pairs...)
	}
	bodies := []any{
		wsO("s3_bucket", "b", "s3_region", "ap-northeast-2", "dynamodb_table", "t", "dynamodb_region", "ap-northeast-2", "aws_profile", nil),
		common("auth_mode", "oidc"),
		common("auth_mode", "assume_role", "oidc_role_arn", arn, "oidc_issuer_url", "https://issuer"),
		common("auth_mode", "oidc", "oidc_role_arn", "bad", "oidc_issuer_url", "https://issuer"),
		common("auth_mode", "oidc", "oidc_role_arn", arn, "oidc_issuer_url", "http://issuer"),
		wsO("s3_bucket", "", "s3_region", strings.Repeat("x", 51), "auth_mode", "sso", "state_retention_days", 0, "auto_cleanup_enabled", "x"),
		wsO("s3_bucket", "b2", "s3_region", "r", "dynamodb_table", "t", "dynamodb_region", "r", "auth_mode", "assume_role",
			"oidc_role_arn", arn, "oidc_issuer_url", "https://issuer", "assume_role_arn", arn, "kms_key_id", "k"),
	}
	wsExec(t, db, "DELETE FROM global_backend_settings WHERE id = 'global'")
	steps := []any{}
	for _, b := range bodies {
		steps = append(steps, wsCall(t, ws, wsJSON("PUT", p, wsAdmin, b), ""))
	}
	steps = append(steps, wsCall(t, ws, wsReq("GET", p, nil), ""))
	statuses := []any{}
	for _, s := range steps[:7] {
		statuses = append(statuses, s.([]any)[0])
	}
	if !jsonEqual(t, statuses, []any{200, 422, 422, 422, 422, 422, 200}) {
		t.Errorf("상태 %v", statuses)
	}
	if wsField(steps[0].([]any)[1], "aws_profile") != "default" || wsField(steps[6].([]any)[1], "updated_by") != "alice" {
		t.Errorf("설정 %v %v", steps[0], steps[6])
	}
	golden(t, "workspace/backend_settings", map[string]any{"default": def, "steps": steps})
}

const (
	wsHub      = "arn:aws:iam::123456789012:role/OsiPlatformHub"
	wsRunState = "arn:aws:iam::123456789012:role/OsiPlatformRunState"
	wsSettings = "/api/v1/admin/backend-settings"
)

// wsSettingsRow 는 _settings_row 다: 저장된 백엔드 설정 (mode 가 nil 이면 행 없음). rest 는 profile, role, issuer, assume 순서.
func wsSettingsRow(t *testing.T, db *sql.DB, mode any, rest ...any) {
	t.Helper()
	wsExec(t, db, "DELETE FROM global_backend_settings WHERE id = 'global'")
	if mode == nil {
		return
	}
	args := append([]any{mode}, rest...)
	for len(args) < 5 {
		args = append(args, nil)
	}
	wsExec(t, db, "INSERT INTO global_backend_settings (id, s3_bucket, s3_region, dynamodb_table, dynamodb_region, auth_mode, aws_profile,"+
		" oidc_role_arn, oidc_issuer_url, assume_role_arn, state_retention_days, auto_cleanup_enabled)"+
		" VALUES ('global', 'b', 'r', 't', 'r', ?, ?, ?, ?, ?, 30, 0)", args...)
}

// test-s3·test-dynamodb 는 저장된 auth_mode 로 세션을 만들고 (moto), test-aws-auth 는 본문의 모드로 시험한다.
func TestWorkspaceConnectionTests(t *testing.T) {
	ws, db := wsSetup(t)
	fake := base(t, "fake")
	restore := wsSaveRows(t, db, "global_backend_settings", "id = 'global'")
	defer restore()
	endpoint := os.Getenv("AWS_ENDPOINT_URL")
	s3Bodies := []any{nil, []any{}, pyjson.Object{}, wsO("s3_bucket", "", "s3_region", strings.Repeat("x", 51), "s3_endpoint_url", 5),
		wsO("s3_bucket", "osi-platform-state", "s3_region", "ap-northeast-2"),
		wsO("s3_bucket", "no-such-bucket-parity", "s3_region", "ap-northeast-2"),
		wsO("s3_bucket", "osi-platform-state", "s3_region", "ap-northeast-2", "s3_endpoint_url", endpoint)}
	ddbBodies := []any{pyjson.Object{}, wsO("dynamodb_table", strings.Repeat("x", 256), "dynamodb_region", ""),
		wsO("dynamodb_table", "osi-platform-locks", "dynamodb_region", "ap-northeast-2"),
		wsO("dynamodb_table", "no-such-table-parity", "dynamodb_region", "ap-northeast-2")}
	rows := [][]any{{nil}, {"local", "parity"}, {"local", "nope"}, {"local", nil}, {"oidc", nil, wsHub, "https://issuer"},
		{"assume_role", nil, wsHub, "https://issuer", wsRunState}, {"assume_role", nil, wsHub, "https://fail", wsRunState},
		{"oidc", nil, nil, "https://issuer"}}
	auth := wsO("auth_mode", "assume_role", "oidc_role_arn", wsHub, "oidc_issuer_url", "https://issuer")
	authBodies := []any{pyjson.Object{}, wsO("auth_mode", 1, "aws_profile", 2), wsO("auth_mode", "local", "aws_profile", "parity"),
		wsO("auth_mode", "local", "aws_profile", "nope"), wsO("auth_mode", "local"), wsO("auth_mode", "oidc"),
		wsWith(auth, "auth_mode", "oidc"), wsWith(auth, "auth_mode", "oidc", "oidc_issuer_url", "https://fail"), auth,
		wsWith(auth, "assume_role_arn", wsRunState), wsWith(auth, "assume_role_arn", wsRunState, "oidc_issuer_url", "https://fail"),
		wsO("auth_mode", "sso")}
	seen := len(wsFakeList(t, fake, "/calls"))
	out := []any{}
	call := func(path string, b any) {
		out = append(out, wsCall(t, ws, wsJSON("POST", wsSettings+path, nil, b), ""))
	}
	for _, row := range rows {
		wsSettingsRow(t, db, row[0], row[1:]...)
		for _, b := range s3Bodies {
			call("/test-s3", b)
		}
		for _, b := range ddbBodies {
			call("/test-dynamodb", b)
		}
	}
	for _, b := range authBodies {
		call("/test-aws-auth", b)
	}
	// moto 의 assumed-role id 는 assume 할 때마다 다르다
	roleID := regexp.MustCompile(`AROA[0-9A-Z]+`)
	for i, v := range out {
		out[i] = wsNormAll(wsSubAll(v, roleID, "<role-id>"), "")
	}
	tokens := []any{}
	for _, c := range wsFakeList(t, fake, "/calls")[seen:] {
		if wsField(c, "service") == "workspace-service" {
			tokens = append(tokens, c)
		}
	}
	if len(tokens) != 3*5+4 {
		t.Errorf("서비스 토큰 호출 %d: %v", len(tokens), tokens)
	}
	joined := wsText(out)
	for _, s := range []string{"연결 성공", "Assume Role 체인 인증 성공", "OIDC Provider에 접근할 수 없습니다."} {
		if !strings.Contains(joined, s) {
			t.Errorf("%q 가 없다", s)
		}
	}
	golden(t, "workspace/connection_tests", map[string]any{"responses": out, "token_calls": tokens})
}
