package workspace

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
)

// notPorted 는 일부러 옮기지 않은 Python 라우트다 (부르는 곳이 없다).
var notPorted = map[string]bool{
	"GET /docs": true, "GET /docs/oauth2-redirect": true, "GET /openapi.json": true, "GET /redoc": true,
	"POST /api/v1/plans/parse": true, "POST /api/v1/plans/parse/export": true, "GET /api/v1/plans/runs/{run_id}/plan-visualization": true,
	"GET /api/v1/runs/{run_id}/state-diff": true, "GET /api/v1/runs/{run_id}/error-context": true, "GET /api/v1/runs/{run_id}/logs": true,
	"GET /api/v1/workspaces/{workspace_id}/backend-config": true, "POST /api/v1/workspaces/{workspace_id}/backend-config": true,
	"PATCH /api/v1/workspaces/{workspace_id}/backend-config": true, "DELETE /api/v1/workspaces/{workspace_id}/backend-config": true,
	"GET /api/v1/workspaces/{workspace_id}/backend-config/hcl": true, "PATCH /api/v1/workspaces/{workspace_id}": true,
	"POST /api/v1/runs/{run_id}/approvals": true, "POST /api/v1/approvals/{approval_id}/approve": true,
	"POST /api/v1/approvals/{approval_id}/reject": true,
}

// testdata/python_routes.txt 는 Python workspace 앱의 라우트다 (app.openapi() 경로 + /metrics 같은 일반 Route, 2026-12-18).
// 옮기지 않기로 한 것 빼고 모두 Go mux 에 맞는 패턴이 있어야 한다 (8e 에서 켜기 전에 빠진 라우트를 잡는다).
func TestPythonRoutesPorted(t *testing.T) {
	s := &service{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	for _, f := range []func(*http.ServeMux){s.internalRoutes, s.orgRoutes, s.policyRoutes, s.settingsRoutes, s.accessRoutes, s.projectRoutes,
		s.workspaceRoutes, s.variableRoutes, s.runRoutes, s.runControlRoutes, s.vcsRoutes} {
		f(mux)
	}
	if _, pattern := mux.Handler(httptest.NewRequest("GET", "/no-such-route/x1", nil)); pattern != "" {
		t.Fatalf("없는 경로가 %q 에 맞는다 (모든 경로를 받는 패턴이 있으면 이 시험이 의미 없다)", pattern)
	}
	f, err := os.Open("testdata/python_routes.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	param := regexp.MustCompile(`\{[^}]+\}`)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		route := sc.Text()
		if notPorted[route] {
			continue
		}
		method, path, _ := strings.Cut(route, " ")
		if _, pattern := mux.Handler(httptest.NewRequest(method, param.ReplaceAllString(path, "x1"), nil)); pattern == "" {
			t.Errorf("Go 에 없음: %s", route)
		}
	}
}
