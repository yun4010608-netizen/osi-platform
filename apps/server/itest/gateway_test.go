//go:build integration

package itest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"osi/internal/pyjson"
)

// gateway (parity/test_gateway.py 를 옮긴 것). 라우트마다·역할마다·팀 강제 모드마다 요청을 보내 상태·본문(가짜 백엔드가 돌려준
// "받은 요청")·주요 헤더가 Python 판 기대값과 같은지 보고, Go 에서 바뀐 동작(5xx 재전송은 멱등 메서드만, Set-Cookie 여럿, 반복
// 쿼리 키, SSE 오류 상태, /docs 없음)을 본다. TFC 호환(/api/v2)은 gateway_tfc_test.go.

// gwTeam 은 팀 접근 강제 모드별 Go gateway 다 (run.sh 의 8030~8032).
var gwTeam = map[string]string{"enforce": "gateway_30", "fail_open": "gateway_31", "shadow": "gateway_32"}

// gwValid 는 본문 모델마다 통과하는 본문이다 (parity 의 VALID).
var gwValid = map[string]pyjson.Object{
	"WorkspaceCreateBody":  gwKV("name", "ws", "project_id", "p-1", "organization_id", "o-1", "tags", []any{"a"}),
	"WorkspaceUpdateBody":  gwKV("name", "renamed", "tags", nil),
	"ApprovalSettingsBody": gwKV("approval_required", true, "required_approvals", 2),
	"VariableCreateBody":   gwKV("key", "K", "value", "v", "sensitive", "true"),
	"VariableUpdateBody":   gwKV("sensitive", false),
	"TeamAccessBody":       gwKV("team_id", "t-1"),
}

// gwRoute 는 Python gateway 라우트 하나다 (webhook·/health/detailed·TFC 는 뺀 parity 의 sweep_routes()). Python 라우트 파일이
// 없어져도 같은 라우트를 보도록 Python 판이 기대값과 함께 기록한 목록(testdata/golden/gateway/routes.json)을 읽는다.
type gwRoute struct {
	Method, Path string
	Body         *string // 본문 모델 이름
	Team         bool    // enforce_team_access 를 거친다
}

func gwRoutes(t *testing.T) []gwRoute {
	t.Helper()
	raw, err := os.ReadFile("testdata/golden/gateway/routes.json")
	if err != nil {
		t.Fatalf("라우트 목록이 없다 (PARITY_RECORD 로 Python 판에서 기록한다): %v", err)
	}
	var out []gwRoute
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// body 는 parity 의 VALID.get(route["body"] or "", def) 다.
func (r gwRoute) body(def pyjson.Object) pyjson.Object {
	if r.Body != nil {
		if v, ok := gwValid[*r.Body]; ok {
			return v
		}
	}
	return def
}

// gwConcrete 는 parity 의 concrete(): 경로의 {이름} 을 이름-tag 로.
func gwConcrete(path, tag string) string {
	parts := strings.Split(path, "/")
	for i, s := range parts {
		if strings.HasPrefix(s, "{") {
			parts[i] = s[1:len(s)-1] + "-" + tag
		}
	}
	return strings.Join(parts, "/")
}

func gwHasBody(method string, withDelete bool) bool {
	return method == "POST" || method == "PUT" || method == "PATCH" || withDelete && method == "DELETE"
}

// ── 라우트 전수 ──

// 관리자로 모든 라우트: 백엔드가 받은 요청과 응답이 Python 판과 같다.
func TestGatewayEveryRouteForwardsTheSame(t *testing.T) {
	gw := base(t, "gateway")
	for i, rt := range gwRoutes(t) {
		t.Run(rt.Method+" "+rt.Path, func(t *testing.T) {
			c := gwStart(t)
			tag := randHex(6)
			c.tags = append(c.tags, tag)
			opts := []gwOpt{gwAuth(gwUser{}.token(t)), gwHeader("X-Echo-Id", tag, "X-Custom", "kept")}
			if gwHasBody(rt.Method, true) {
				opts = append(opts, gwJSON(rt.body(gwKV("x", 1, "한글", "값"))))
			}
			c.same(gw, rt.Method, gwConcrete(rt.Path, tag)+"?q=1&z=%EA%B0%80", opts...)
			c.check("gateway/every_route_forwards_the_same", strconv.Itoa(i))
		})
	}
}

func TestGatewayEveryRouteAuthorizesRolesTheSame(t *testing.T) {
	gw := base(t, "gateway")
	routes := gwRoutes(t)
	for i, tc := range []struct {
		name              string
		roles, adminTeams []string
	}{{"viewer", []string{"viewer"}, nil}, {"operator", []string{"operator"}, nil},
		{"viewer+admin_team", []string{"viewer"}, []string{"t-1"}}, {"no-role", []string{}, nil}} {
		t.Run(tc.name, func(t *testing.T) {
			c := gwStart(t)
			email := "none@example.com"
			if len(tc.roles) > 0 {
				email = tc.roles[0] + "@example.com"
			}
			tok := gwUser{Roles: tc.roles, Email: email, Username: "u", AdminTeams: tc.adminTeams}.token(t)
			for _, rt := range routes {
				opts := []gwOpt{gwAuth(tok)}
				if gwHasBody(rt.Method, false) {
					opts = append(opts, gwJSON(rt.body(pyjson.Object{})))
				}
				c.same(gw, rt.Method, gwConcrete(rt.Path, "r"), opts...)
			}
			c.check("gateway/every_route_authorizes_roles_the_same", strconv.Itoa(i))
		})
	}
}

// ── 인증 ──

func TestGatewayAuthenticationFailures(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	const org = "/api/v1/org"
	c.same(gw, "GET", org)
	c.same(gw, "GET", org, gwHeader("Authorization", "Basic abc"))
	c.same(gw, "GET", org, gwAuth("not-a-jwt"))
	c.same(gw, "GET", org, gwAuth(gwUser{Extra: map[string]any{"type": "refresh"}}.token(t)))
	c.same(gw, "GET", org, gwAuth(gwUser{Extra: map[string]any{"exp": time.Now().Unix() - 10}}.token(t)))
	other, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"type": "access"}).
		SignedString([]byte("other-secret-0123456789abcdefghijkl"))
	if err != nil {
		t.Fatal(err)
	}
	c.same(gw, "GET", org, gwAuth(other))
	// 로그아웃한 토큰, 사용자 전체 무효화
	rd := gwRedis(t)
	jti := uuid4()
	rd.SetEx(gwCtx, "token_blacklist:"+jti, "1", 60*time.Second)
	c.same(gw, "GET", org, gwAuth(gwUser{Extra: map[string]any{"jti": jti}}.token(t)))
	// 사용자 세션 끊기: 토큰 버전보다 작은 tv(없으면 0)는 401, 같거나 크면 통과
	rd.Set(gwCtx, "user_token_version:gone@example.com", "2", 0)
	t.Cleanup(func() { rd.Del(gwCtx, "user_token_version:gone@example.com") })
	for _, tv := range []any{nil, 1, 2, 3} {
		u := gwUser{Email: "gone@example.com"}
		if tv != nil {
			u.Extra = map[string]any{"tv": tv}
		}
		c.same(gw, "GET", org, gwAuth(u.token(t)))
	}
	rd.Del(gwCtx, "user_token_version:gone@example.com")
	// 임시 비밀번호: 바꾸기·내 정보·로그아웃만
	tmp := gwUser{Extra: map[string]any{"pwd_change_required": true}}.token(t)
	c.same(gw, "GET", org, gwAuth(tmp))
	c.same(gw, "GET", "/api/v1/auth/me", gwAuth(tmp))
	c.same(gw, "POST", "/api/v1/auth/change-password", gwAuth(tmp), gwJSON(pyjson.Object{}))
	// 공개 경로는 토큰 없이 백엔드로
	for _, p := range []string{"/api/v1/auth/providers", "/.well-known/jwks.json", "/api/.well-known/openid-configuration"} {
		c.same(gw, "GET", p)
	}
	c.check("gateway/authentication_failures", "")
}

func TestGatewayAPITokensAndScope(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	bot := func(scopeType string, resources ...string) pyjson.Object {
		return gwKV("username", "bot", "email", "bot@example.com", "name", "Bot", "roles", []string{"operator"}, "teams", []string{},
			"admin_teams", []string{}, "scope_type", scopeType, "scope_resources", gwList(resources))
	}
	org := gwRegister(t, "org", bot("organization"))
	ws := gwRegister(t, "ws", bot("workspace", "ws-a"))
	prj := gwRegister(t, "prj", bot("project", "prj-a"))
	bad := gwRegister(t, "bad", gwKV("error", "만료된 API 토큰입니다"))
	c.same(gw, "GET", "/api/v1/org", gwAuth("osi-unknown"))
	c.same(gw, "GET", "/api/v1/org", gwAuth(bad))
	c.same(gw, "GET", "/api/v1/org", gwAuth(org))
	for _, tok := range []string{ws, prj} {
		for _, p := range []string{"/api/v1/workspaces/ws-a", "/api/v1/workspaces/ws-b", "/api/v1/state/ws-b", "/api/v1/locks/ws-a",
			"/api/v1/projects/prj-a", "/api/v1/projects/prj-b"} {
			c.same(gw, "GET", p, gwAuth(tok))
		}
	}
	c.check("gateway/api_tokens_and_scope", "")
}

func TestGatewayCORS(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, origin := range []string{"http://localhost:3000", "https://evil.example"} {
		c.same(gw, "OPTIONS", "/api/v1/org", gwHeader("Origin", origin, "Access-Control-Request-Method", "POST",
			"Access-Control-Request-Headers", "authorization, x-csrf-token"))
		c.same(gw, "GET", "/health", gwHeader("Origin", origin))
		c.same(gw, "GET", "/api/v1/org", gwHeader("Origin", origin), gwAuth(gwUser{}.token(t)))
	}
	c.same(gw, "OPTIONS", "/api/v1/org", gwHeader("Origin", "http://localhost:3000", "Access-Control-Request-Method", "TRACE"))
	c.same(gw, "OPTIONS", "/api/v1/org") // Origin 없는 OPTIONS: 인증은 건너뛰고 405
	c.check("gateway/cors", "")
}

func TestGatewayNotFoundAndMethodNotAllowed(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	tok := gwUser{}.token(t)
	for _, mp := range [][2]string{{"PATCH", "/health"}, {"HEAD", "/health"}, {"GET", "/nope"}, {"GET", "/api/v1/workspaces/"},
		{"PATCH", "/api/v1/tokens"}, {"PUT", "/api/v1/auth/saml/login"}, {"GET", "/nope/"}, {"GET", "/api/v1/org/x/y"},
		{"GET", "/api/v1/secrets/a/b/c"}, {"POST", "/api/v1/runs/x/y/z"}} {
		c.same(gw, mp[0], mp[1], gwAuth(tok))
	}
	c.same(gw, "GET", "/nope") // 토큰 없이: 인증이 먼저 (401)
	c.check("gateway/not_found_and_method_not_allowed", "")
}

// ── 본문·쿼리 검증 ──

func TestGatewayBodyModels(t *testing.T) {
	gw := base(t, "gateway")
	for i, tc := range []struct {
		path, method string
		body         any // nil 이면 본문 없음
	}{
		{"/api/v1/workspaces", "POST", pyjson.Object{}},
		{"/api/v1/workspaces", "POST", gwKV("name", 1, "project_id", "", "organization_id", strings.Repeat("x", 37), "auto_apply", "maybe", "tags", "a")},
		{"/api/v1/workspaces", "POST", nil},
		{"/api/v1/workspaces/w-1", "PUT", gwKV("project_id", "", "plan_ai_summary_enabled", "x")},
		{"/api/v1/workspaces/w-1", "PUT", gwKV("description", nil, "extra", "ignored")},
		{"/api/v1/workspaces/w-1/approval-settings", "PUT", gwKV("approval_required", true, "required_approvals", 0)},
		{"/api/v1/workspaces/w-1/approval-settings", "PUT", gwKV("approval_required", "yes", "required_approvals", "11")},
		{"/api/v1/workspaces/w-1/variables", "POST", gwKV("value", 1)},
		{"/api/v1/workspaces/w-1/variables/v-1", "PATCH", pyjson.Object{}},
		{"/api/v1/workspaces/w-1/team-access", "POST", gwKV("team_id", nil)},
	} {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			c := gwStart(t)
			opts := []gwOpt{gwAuth(gwUser{}.token(t))}
			if tc.body != nil {
				opts = append(opts, gwJSON(tc.body))
			}
			c.same(gw, tc.method, tc.path, opts...)
			c.same(gw, tc.method, tc.path, gwAuth(gwUser{}.token(t)), gwHeader("Content-Type", "text/plain"), gwContent("not json"))
			c.check("gateway/body_models", strconv.Itoa(i))
		})
	}
}

func TestGatewayWorkspaceListQuery(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	tok := gwUser{}.token(t)
	for _, q := range []string{"", "?limit=5&offset=1&locked=true", "?limit=x", "?locked=maybe&offset=-1", "?name=%ED%95%9C&tag=a"} {
		c.same(gw, "GET", "/api/v1/workspaces"+q, gwAuth(tok))
	}
	c.check("gateway/workspace_list_query", "")
}

func TestGatewayRunAndProjectCreation(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, body := range []any{gwKV("workspace_id", "w", "operation", "plan"), gwKV("workspace_id", "w", "operation", "plan", "auto_apply", true),
		gwKV("operation", "destroy"), gwKV("workspace_id", nil), []any{}, "x"} {
		c.same(gw, "POST", "/api/v1/runs", gwAuth(gwUser{Roles: []string{"operator"}}.token(t)), gwJSON(body))
	}
	for _, u := range []gwUser{{Roles: []string{"viewer"}}, {Roles: []string{"viewer"}, AdminTeams: []string{"t"}},
		{Roles: []string{"operator"}}, {Roles: []string{"Operator"}}} {
		c.same(gw, "POST", "/api/v1/projects", gwAuth(u.token(t)), gwJSON(gwKV("name", "p")))
	}
	c.check("gateway/run_and_project_creation", "")
}

// Run 생성·폐기: 백엔드는 인증한 주체를 X-Subject-User 로 받는다. 클라이언트가 보낸 X-Subject-* 와 본문 user_id 는 주체가
// 되지 못한다 (예전에는 plain 으로 넘겨 workspace 가 본문 user_id 를 실행한 사람으로 썼다).
func TestGatewayRunWritesCarryTheAuthenticatedSubject(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	spoof := gwHeader("X-Subject-User", "mallory", "X-Subject-Roles", "administrator")
	tok := gwUser{Roles: []string{"operator"}, Email: "op@example.com", Username: "op"}.token(t)
	for _, tc := range []struct {
		path string
		body pyjson.Object
	}{{"/api/v1/runs", gwKV("workspace_id", "w", "operation", "plan", "user_id", "mallory")}, {"/api/v1/runs/r-1/discard", pyjson.Object{}}} {
		v := c.same(gw, "POST", tc.path, gwAuth(tok), spoof, gwJSON(tc.body))
		headers := gwGet(v[1], "headers")
		if v[0] != 200 || gwGet(headers, "x-subject-user") != "op" || gwGet(headers, "x-subject-roles") != "operator" {
			t.Errorf("%s: %v", tc.path, v)
		}
	}
	c.check("gateway/run_writes_carry_the_authenticated_subject", "")
}

// ── 팀 접근 강제 ──

func TestGatewayTeamEnforcement(t *testing.T) {
	var teamRoutes []gwRoute
	for _, rt := range gwRoutes(t) {
		if rt.Team {
			teamRoutes = append(teamRoutes, rt)
		}
	}
	decisions := []struct {
		name string
		body pyjson.Object
	}{
		{"deny", gwKV("allow", false, "reason", "no_team_grant", "effective_permissions", []any{"read"})},
		{"allow", gwKV("allow", true, "reason", "granted", "effective_permissions", []any{"read", "plan"})},
		{"not_found", gwKV("allow", false, "reason", "not_found", "effective_permissions", []any{})},
		{"error500", gwKV("status", 500)},
	}
	for di, d := range decisions {
		for mi, mode := range []string{"enforce", "fail_open", "shadow"} {
			t.Run(mode+"-"+d.name, func(t *testing.T) {
				gw, c := base(t, gwTeam[mode]), gwStart(t)
				gwBackend(t, "/test/authz", d.body)
				tag := mode + "-" + d.name + "-" + randHex(6) // 판정 캐시(15초)가 섞이지 않게 id 를 바꾼다
				c.tags = append(c.tags, tag)
				routes := teamRoutes
				if d.name == "error500" { // 500 은 판정마다 한 번 다시 묻느라 느려서 대표 라우트만
					routes = teamRoutes[:6]
				}
				for _, role := range []string{"operator", "viewer", "administrator"} {
					tok := gwUser{Roles: []string{role}, Email: role + "-" + tag + "@example.com", Username: role + "-" + tag,
						Teams: []string{"t-1"}}.token(t)
					for _, rt := range routes {
						opts := []gwOpt{gwAuth(tok)}
						if gwHasBody(rt.Method, false) {
							opts = append(opts, gwJSON(rt.body(pyjson.Object{})))
						}
						c.same(gw, rt.Method, gwConcrete(rt.Path, tag), opts...)
					}
					c.same(gw, "GET", "/api/v1/workspaces/w-"+tag+"/permissions", gwAuth(tok))
					for _, op := range []string{"plan", "apply"} {
						c.same(gw, "POST", "/api/v1/runs", gwAuth(tok), gwJSON(gwKV("workspace_id", "w-"+tag, "operation", op)))
					}
					c.same(gw, "POST", "/api/v1/workspaces", gwAuth(tok), gwJSON(gwWith(gwValid["WorkspaceCreateBody"], "project_id", "p-"+tag)))
				}
				c.check("gateway/team_enforcement", fmt.Sprintf("%d-%d", di, mi))
			})
		}
	}
}

// 강제 gateway 가 /internal/authorize 에 보내는 요청이 Python 판과 같다.
func TestGatewayTeamAuthorizeRequestsAreTheSame(t *testing.T) {
	gw := base(t, gwTeam["enforce"])
	gwStart(t)
	gwBackend(t, "/test/authz", gwKV("allow", false, "reason", "no_team_grant", "effective_permissions", []any{"read"}))
	tok := gwUser{Roles: []string{"operator"}, Email: "o@example.com", Username: "o", Teams: []string{"t-2", "t-1"},
		AdminTeams: []string{"t-3"}}.token(t)
	ws := "w-" + randHex(8) // 판정 캐시(15초): parity 가 같은 프로세스에 먼저 물었을 수 있다 (id 는 "-" 앞만 견준다)
	gwSend(t, gw, "POST", "/api/v1/runs", gwAuth(tok), gwJSON(gwKV("workspace_id", ws, "operation", "plan")))
	gwSend(t, gw, "PUT", "/api/v1/workspaces/"+ws, gwAuth(tok), gwJSON(gwKV("name", "x")))
	calls, _ := gwBackend(t, "/test/authz-calls", nil).([]any)
	for i, call := range calls {
		resource, _ := gwGet(call, "resource").(pyjson.Object)
		id, _ := gwGet(resource, "id").(string)
		id, _, _ = strings.Cut(id, "-")
		calls[i] = gwWith(call.(pyjson.Object), "resource", gwWith(resource, "id", id))
	}
	gwGolden(t, "gateway/team_authorize_requests_are_the_same", "", calls)
}

// ── 요청 제한 ──

func TestGatewayLoginFailuresBlockTheSame(t *testing.T) {
	gw := base(t, "gateway")
	gwStart(t)
	// IP 마다 15분 막는다: parity(10.8·10.9)·다시 돌린 시험과 겹치지 않게 (본문의 IP 는 지우고 견준다)
	ip := fmt.Sprintf("10.18.%d.%d", rand.IntN(250), 1+rand.IntN(250))
	var out []any
	var statuses []int
	for range 12 {
		v := gwView(gwSend(t, gw, "POST", "/api/v1/auth/login", gwJSON(pyjson.Object{}), gwHeader("X-Echo-Status", "401", "X-Forwarded-For", ip)))
		body, _ := v[1].(pyjson.Object)
		headers := v[2].(pyjson.Object)
		if v[0] == 401 { // 판마다 일부러 다른 IP 를 보낸다
			echoed, _ := gwGet(body, "headers").(pyjson.Object)
			echoed, _, ok := gwPop(echoed, "x-forwarded-for")
			if !ok {
				t.Errorf("x-forwarded-for 가 없다: %v", body)
			}
			v[1] = gwWith(body, "headers", echoed)
		} else { // retry_after 는 남은 차단 시간(TTL)이라 실행마다 1초 다를 수 있다: 범위만 본다
			body, ra, _ := gwPop(body, "retry_after")
			n, _ := strconv.Atoi(fmt.Sprint(ra))
			headers, rh, _ := gwPop(headers, "retry-after")
			h, _ := strconv.Atoi(fmt.Sprint(rh))
			if n < 899 || n > 900 || h < 899 || h > 900 {
				t.Errorf("retry_after %v · Retry-After %v", ra, rh)
			}
			v[1], v[2] = body, headers
		}
		out = append(out, v)
		statuses = append(statuses, v[0].(int))
	}
	gwGolden(t, "gateway/login_failures_block_the_same", "", out)
	if fmt.Sprint(statuses) != fmt.Sprint(append(gwRepeat(401, 10), 429, 429)) {
		t.Errorf("상태 %v", statuses)
	}
}

func gwRepeat(v, n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = v
	}
	return out
}

func TestGatewayRefreshLimitTheSame(t *testing.T) {
	gw := base(t, "gateway")
	gwStart(t)
	ip := fmt.Sprintf("10.16.%d.%d", rand.IntN(250), 1+rand.IntN(250)) // parity(10.6·10.7)와 겹치지 않게
	var got []int
	for range 32 {
		got = append(got, gwSend(t, gw, "POST", "/api/v1/auth/token/refresh", gwHeader("X-Forwarded-For", ip)).status)
	}
	if fmt.Sprint(got) != fmt.Sprint(append(gwRepeat(200, 30), 429, 429)) {
		t.Errorf("상태 %v", got)
	}
}

func TestGatewayRateLimitHeaders(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	c.tags = []string{randHex(6), randHex(6)}
	for _, u := range []gwUser{{Roles: []string{"viewer"}, Email: "v-" + c.tags[0] + "@example.com"}, {Email: "a-" + c.tags[1] + "@example.com"}} {
		c.same(gw, "GET", "/api/v1/org", gwAuth(u.token(t)))
	}
	c.check("gateway/rate_limit_headers", "")
}

// ── 웹훅 ──

func TestGatewayGithubWebhook(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	sig := func(body string) string {
		mac := hmac.New(sha256.New, []byte("parity-webhook-secret")) // run.sh 의 GATEWAY_GITHUB_WEBHOOK_SECRET
		mac.Write([]byte(body))
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	payload := `{"ref": "refs/heads/main", "repository": {"full_name": "o/r"}, "after": "abc"}` // Python json.dumps 바이트
	pr := `{"action": "closed"}`
	for _, tc := range []struct {
		headers []string
		body    string
	}{
		{[]string{"X-GitHub-Event", "push"}, payload},
		{[]string{"X-GitHub-Event", "push", "X-Hub-Signature-256", "sha256=00"}, payload},
		{[]string{"X-GitHub-Event", "push", "X-Hub-Signature-256", sig(payload), "X-GitHub-Delivery", "d-1"}, payload},
		{[]string{"X-GitHub-Event", "issues", "X-Hub-Signature-256", sig("{}")}, "{}"},
		{[]string{"X-GitHub-Event", "pull_request", "X-Hub-Signature-256", sig(pr)}, pr},
	} {
		c.same(gw, "POST", "/api/v1/webhooks/github", gwHeader(append([]string{"Content-Type", "application/json"}, tc.headers...)...),
			gwContent(tc.body))
	}
	time.Sleep(500 * time.Millisecond) // 넘기기는 응답을 기다리지 않는다
	forwarded, _ := gwBackend(t, "/test/webhooks", nil).([]any)
	var first any
	if len(forwarded) > 0 {
		first = forwarded[0]
	}
	c.seen = append(c.seen, first)
	// parity 는 두 판이 하나씩 넘겨 둘이었다. Go 판만 보냈으니 하나
	if len(forwarded) != 1 || gwGet(first, "gateway_verified") != true || gwGet(first, "payload", "ref") != "refs/heads/main" {
		t.Errorf("넘긴 웹훅 %v", forwarded)
	}
	c.check("gateway/github_webhook", "")
}

// ── health · well-known ──

func TestGatewayHealthAndDiscovery(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	c.same(gw, "GET", "/health")
	c.same(gw, "GET", "/health/detailed", gwAuth(gwUser{Roles: []string{"viewer"}}.token(t)))
	c.same(gw, "GET", "/.well-known/terraform.json")
	c.same(gw, "GET", "/app/settings/tokens")
	c.check("gateway/health_and_discovery", "")
}

func TestGatewayRunLogStream(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	c.same(gw, "GET", "/api/v1/runs/r-1/logs/stream", gwAuth(gwUser{}.token(t)))
	c.check("gateway/run_log_stream", "")
}

// ── Go 에서 바뀐 동작 ──

// 백엔드 5xx 는 멱등 메서드만 한 번 더 보낸다 (Python 은 모든 메서드를 다시 보냈다: POST 중복 생성).
func TestGatewayRetriesOnlyIdempotentMethodsOn5xx(t *testing.T) {
	gw := base(t, "gateway")
	gwStart(t)
	for _, tc := range []struct {
		method, path string
		retried      bool
	}{{"GET", "/api/v1/secrets/s-1", true}, {"POST", "/api/v1/secrets", false}, {"PUT", "/api/v1/secrets/s-1", true},
		{"DELETE", "/api/v1/secrets/s-1", true}, {"PATCH", "/api/v1/tokens/t-1", false}} {
		tag := "go-" + tc.method + "-" + randHex(6)
		opts := []gwOpt{gwAuth(gwUser{}.token(t)), gwHeader("X-Echo-Fail", tag, "X-Echo-Id", tag)}
		if tc.method != "GET" {
			opts = append(opts, gwJSON(pyjson.Object{}))
		}
		status := gwSend(t, gw, tc.method, tc.path, opts...).status
		count := fmt.Sprint(gwGet(gwBackend(t, "/test/count/"+tag, nil), "count"))
		want := [2]string{"503", "1"}
		if tc.retried {
			want = [2]string{"200", "2"}
		}
		if got := [2]string{strconv.Itoa(status), count}; got != want {
			t.Errorf("%s %s: (상태, 백엔드 요청 수) %v, want %v", tc.method, tc.path, got, want)
		}
	}
}

// Set-Cookie 여럿은 줄마다 (Python 은 한 줄로 합쳤다), 반복 쿼리 키는 그대로 (Python 은 마지막 값만).
func TestGatewayKeepsSetCookieLinesAndRepeatedQueryKeys(t *testing.T) {
	gw := base(t, "gateway")
	gwStart(t)
	tok := gwUser{}.token(t)
	if v := gwView(gwSend(t, gw, "POST", "/api/v1/auth/logout", gwAuth(tok), gwHeader("X-Echo-Cookies", "2"))); v[3] != 2 {
		t.Errorf("Set-Cookie 줄 %v", v[3])
	}
	if v := gwView(gwSend(t, gw, "GET", "/api/v1/workspaces?tag=a&tag=b", gwAuth(tok))); gwGet(v[1], "query") != "tag=a&tag=b" {
		t.Errorf("백엔드가 받은 쿼리 %v", gwGet(v[1], "query"))
	}
}

// 백엔드 SSE 의 오류 상태를 그대로 (Python 은 404 본문을 200 SSE 로 흘렸다).
func TestGatewayPassesStreamErrorsThrough(t *testing.T) {
	gw := base(t, "gateway")
	gwStart(t)
	if r := gwSend(t, gw, "GET", "/api/v1/runs/missing-1/logs/stream", gwAuth(gwUser{}.token(t))); r.status != 404 {
		t.Errorf("상태 %d %s", r.status, r.body)
	}
}

func TestGatewayDoesNotServeAPIDocs(t *testing.T) {
	gw := base(t, "gateway")
	for _, p := range []string{"/docs", "/redoc", "/openapi.json"} {
		if r := gwSend(t, gw, "GET", p); r.status != 404 {
			t.Errorf("%s: %d", p, r.status)
		}
	}
}

// 인가 백엔드가 응답 없이 연결을 끊으면 도달 불가로 본다: 강제(fail_closed) 503, fail_open·shadow 는 통과 (Python 은 500).
func TestGatewayTreatsADroppedAuthorizeConnectionAsUnavailable(t *testing.T) {
	gwStart(t)
	gwBackend(t, "/test/authz", gwKV("status", "down"))
	tag := randHex(6)
	tok := gwUser{Roles: []string{"viewer"}, Email: "v-" + tag + "@example.com", Username: "v-" + tag}.token(t)
	for _, tc := range []struct {
		mode string
		want int
	}{{"enforce", 503}, {"fail_open", 200}, {"shadow", 200}} {
		if r := gwSend(t, base(t, gwTeam[tc.mode]), "GET", "/api/v1/locks/w-"+tc.mode+"-"+tag, gwAuth(tok)); r.status != tc.want {
			t.Errorf("%s: %d %s", tc.mode, r.status, r.body)
		}
	}
}
