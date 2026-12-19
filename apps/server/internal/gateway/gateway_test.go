package gateway

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientIP(t *testing.T) {
	local, _ := parseForwarded("127.0.0.1")
	all, _ := parseForwarded("*")
	cidr, _ := parseForwarded("10.0.0.0/8, 192.168.1.5")
	for _, c := range []struct {
		f          forwarded
		remote, xf string
		want       string
	}{
		{local, "127.0.0.1:5000", "", "127.0.0.1"},
		{local, "127.0.0.1:5000", "6.6.6.6, 1.2.3.4", "1.2.3.4"},     // 믿지 않는 첫 주소 (오른쪽부터)
		{local, "10.0.0.9:5000", "6.6.6.6", "10.0.0.9"},              // 바로 앞을 믿지 않으면 헤더를 보지 않는다
		{all, "172.23.0.1:1", "6.6.6.6, 203.0.113.7", "203.0.113.7"}, // "*": 바로 앞 프록시가 덧붙인 값 (uvicorn 은 6.6.6.6)
		{cidr, "10.1.2.3:1", "6.6.6.6, 203.0.113.7, 10.9.9.9", "203.0.113.7"},
		{cidr, "192.168.1.5:1", "198.51.100.1", "198.51.100.1"},
		{cidr, "[::ffff:10.0.0.1]:1", "198.51.100.2", "198.51.100.2"},
	} {
		if got := c.f.clientIP(c.remote, c.xf); got != c.want {
			t.Errorf("clientIP(%s, %q) = %s, want %s", c.remote, c.xf, got, c.want)
		}
	}
	if _, err := parseForwarded("not-an-ip"); err == nil {
		t.Fatal("잘못된 주소를 받았다")
	}
}

func TestTargetAndFill(t *testing.T) {
	if got := target("http://b", "/api/v1/x", "a=1&a=2"); got != "http://b/api/v1/x?a=1&a=2" {
		t.Fatal(got) // 반복 키를 그대로
	}
	// 경로에 쿼리가 있으면 httpx 처럼 합친다: 같은 키는 클라이언트 값
	if got := target("http://b", "/api/v1/state/w?version_id=v1", "version_id=v2&x=1"); got != "http://b/api/v1/state/w?version_id=v2&x=1" {
		t.Fatal(got)
	}
	if got := target("http://b", "/api/v1/state/w?version_id=v1", ""); got != "http://b/api/v1/state/w?version_id=v1" {
		t.Fatal(got)
	}
	r := httptest.NewRequest("GET", "/x", nil)
	r.SetPathValue("workspace_id", "ws 1")
	r.SetPathValue("version_id", "a&b")
	if got := fill("/api/v1/state/{workspace_id}?version_id={version_id}", r); got != "/api/v1/state/ws%201?version_id=a%26b" {
		t.Fatal(got)
	}
}

func TestScope(t *testing.T) {
	for _, c := range []struct {
		scope    string
		res      []string
		kind, id string
		want     bool
	}{
		{"organization", nil, "project", "p", true},
		{"project", []string{"p"}, "project", "p", true},
		{"project", []string{"p"}, "project", "q", false},
		{"project", []string{"p"}, "workspace", "w", true}, // 백엔드가 본다
		{"workspace", []string{"w"}, "workspace", "w", true},
		{"workspace", []string{"w"}, "workspace", "x", false},
		{"workspace", []string{"w"}, "project", "p", false},
		{"", nil, "workspace", "w", false},
	} {
		if got := scopeAllows(c.scope, c.res, c.kind, c.id); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}

func TestSignedURLMatchesPython(t *testing.T) {
	g := &gateway{cfg: settings{jwtSecret: "unit-test-secret-0123456789abcdefghij"}}
	// python: hmac.new(b"osi-signed-url\n"+secret, f"{purpose}\n{id}\n{exp}".encode(), sha256).hexdigest()[:32]
	if got := g.sign("plan-log", "plan-run_1", 1900000000); got != "f77573408f6766eeb6053322241fad06" {
		t.Fatal(got)
	}
	if got := g.sign("state-download", "sv-ws_1", 1800000000); got != "fa2846f6b9adf8a0f9c991b9a6f587cc" {
		t.Fatal(got)
	}
	if !g.verifySigned("plan-log", "plan-run_1", "1900000000", "f77573408f6766eeb6053322241fad06") {
		t.Fatal("맞는 서명을 거절했다")
	}
	if g.verifySigned("state-download", "plan-run_1", "1900000000", "f77573408f6766eeb6053322241fad06") {
		t.Fatal("다른 용도의 서명을 받았다")
	}
	if g.verifySigned("plan-log", "p", "100", g.sign("plan-log", "p", 100)) {
		t.Fatal("만료된 서명을 받았다")
	}
}

func TestRegistryLikeStarlette(t *testing.T) {
	rg := newRegistry()
	ok := func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) }
	rg.handle([]string{"GET"}, "/health", ok)
	rg.handle([]string{"GET", "POST"}, "/api/v1/auth/saml/login", ok)
	rg.handle([]string{"DELETE"}, "/api/v1/tokens/{token_id}", ok)
	rg.handle([]string{"GET"}, "/api/v1/org/", ok)
	for _, c := range []struct {
		method, path string
		status       int
		allow        string
	}{
		{"GET", "/health", http.StatusTeapot, ""},
		{"HEAD", "/health", http.StatusMethodNotAllowed, "GET"}, // FastAPI 는 GET 에 HEAD 를 붙이지 않는다
		{"PATCH", "/health", http.StatusMethodNotAllowed, "GET"},
		{"GET", "/health/", http.StatusNotFound, ""}, // redirect_slashes=False
		{"PUT", "/api/v1/auth/saml/login", http.StatusMethodNotAllowed, "GET, POST"},
		{"GET", "/api/v1/tokens/t1", http.StatusMethodNotAllowed, "DELETE"},
		{"DELETE", "/api/v1/tokens/", http.StatusNotFound, ""},
		{"GET", "/api/v1/org/", http.StatusTeapot, ""},
		{"GET", "/api/v1/org/x/y", http.StatusNotFound, ""}, // 끝이 / 인 라우트가 그 아래를 받지 않는다
		{"POST", "/api/v1/org/", http.StatusMethodNotAllowed, "GET"},
	} {
		w := httptest.NewRecorder()
		rg.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		if w.Code != c.status || w.Header().Get("Allow") != c.allow {
			t.Errorf("%s %s: %d %q", c.method, c.path, w.Code, w.Header().Get("Allow"))
		}
	}
}

func TestSettingsAndSecurityCheck(t *testing.T) {
	env := map[string]string{"GATEWAY_RATE_LIMIT_ENABLED": "off", "GATEWAY_RATE_LIMIT_DEFAULT": " 7 ", "GATEWAY_CORS_ORIGINS": `["https://a", "https://b"]`,
		"GATEWAY_TEAM_ENFORCEMENT_FAILURE_MODE": "fail_closed", "GATEWAY_WORKSPACE_SERVICE_URL": "http://ws/"}
	s, err := loadSettings(func(k string) string { return env[k] })
	if err != nil || s.rateLimitOn || s.rateLimitUser != 7 || strings.Join(s.corsOrigins, ",") != "https://a,https://b" || !s.failClosed ||
		s.backends[workspace] != "http://ws" {
		t.Fatalf("%+v %v", s, err)
	}
	env["GATEWAY_TEAM_ENFORCEMENT_FAILURE_MODE"] = "maybe"
	if _, err := loadSettings(func(k string) string { return env[k] }); err == nil {
		t.Fatal("잘못된 실패 모드를 받았다")
	}
	if err := secretFinding("GATEWAY_JWT_SECRET", "change-me-please-0123456789abcdefghij", 32); err == nil {
		t.Fatal("자리표시값을 받았다")
	}
}

func TestMetricsLabelIsTheRoutePattern(t *testing.T) {
	g := &gateway{metrics: newMetrics()}
	rg := newRegistry()
	rg.handle([]string{"DELETE"}, "/api/v1/tokens/{token_id}", func(w http.ResponseWriter, r *http.Request) {})
	// 인증처럼 중간에서 요청을 복사해도 패턴이 라벨이 된다
	h := g.withMetrics(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rg.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, &user{})))
	}))
	for _, path := range []string{"/api/v1/tokens/t1", "/api/v1/tokens/t2", "/nope"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("DELETE", path, nil))
	}
	w := httptest.NewRecorder()
	g.metrics.ServeHTTP(w, nil)
	for _, want := range []string{`osi_api_requests_total{method="DELETE",endpoint="/api/v1/tokens/{token_id}",status="200"} 2`,
		`osi_api_requests_total{method="DELETE",endpoint="unmatched",status="404"} 1`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s 가 없다:\n%s", want, w.Body.String())
		}
	}
}
