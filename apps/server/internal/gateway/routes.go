package gateway

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// route 는 Python 라우트 하나다 (모듈·줄은 원본 위치: 405 의 Allow 를 Starlette 처럼 선언 순서로 정한다).
type route struct {
	mod     string
	line    int
	methods []string
	path    string
	backend backend
	target  string
	mode    mode
	checks  []check
}

// moduleOrder 는 Python main.py 의 include_router 순서다.
var moduleOrder = map[string]int{"metrics": -1, "health": 0, "auth": 1, "admin": 2, "workspaces": 3, "projects": 4, "org": 5,
	"runs": 6, "state": 7, "locks": 8, "secrets": 9, "tokens": 10, "oidc": 11, "well_known": 12, "tfc_compat": 13, "migration": 14, "webhook": 15}

// fill 은 백엔드 경로의 {이름} 을 경로 값으로 바꾼다 (쿼리 쪽은 쿼리로 이스케이프).
func fill(template string, r *http.Request) string {
	p, q, hasQuery := strings.Cut(template, "?")
	sub := func(s string, esc func(string) string) string {
		for {
			i := strings.IndexByte(s, '{')
			if i < 0 {
				return s
			}
			j := strings.IndexByte(s[i:], '}')
			s = s[:i] + esc(r.PathValue(s[i+1:i+j])) + s[i+j+1:]
		}
	}
	out := sub(p, url.PathEscape)
	if hasQuery {
		out += "?" + sub(q, url.QueryEscape)
	}
	return out
}

func (g *gateway) run(w http.ResponseWriter, r *http.Request, checks []check) bool {
	for _, c := range checks {
		if !c(g, w, r) {
			return false
		}
	}
	return true
}

func (g *gateway) routes() http.Handler {
	type entry struct {
		route
		h http.HandlerFunc
	}
	var entries []entry
	for _, rt := range routeTable {
		rt := rt
		entries = append(entries, entry{rt, func(w http.ResponseWriter, r *http.Request) {
			if g.run(w, r, rt.checks) {
				g.proxy(w, r, rt.backend, fill(rt.target, r), rt.mode, nil)
			}
		}})
	}
	special := func(mod string, line int, method, path string, h http.HandlerFunc) {
		entries = append(entries, entry{route{mod: mod, line: line, methods: []string{method}, path: path}, h})
	}
	special("metrics", 0, "GET", "/metrics", g.metrics.ServeHTTP)
	special("health", 17, "GET", "/health", g.health)
	special("health", 32, "GET", "/health/detailed", g.healthDetailed)
	special("well_known", 12, "GET", "/.well-known/terraform.json", g.terraformDiscovery)
	special("well_known", 23, "GET", "/app/settings/tokens", g.cliTokensRedirect)
	special("workspaces", 107, "GET", "/api/v1/workspaces", g.listWorkspaces)
	special("workspaces", 135, "POST", "/api/v1/workspaces", g.createWorkspace)
	special("workspaces", 167, "PUT", "/api/v1/workspaces/{workspace_id}", g.modelRoute(updateWorkspace, true,
		"/api/v1/workspaces/{workspace_id}", operator(), team("apply", "workspace", "workspace_id")))
	special("workspaces", 184, "PUT", "/api/v1/workspaces/{workspace_id}/approval-settings", g.modelRoute(approvalSettings, false,
		"/api/v1/workspaces/{workspace_id}", admin(), team("admin", "workspace", "workspace_id")))
	special("workspaces", 263, "GET", "/api/v1/workspaces/{workspace_id}/permissions", g.workspacePermissions)
	special("workspaces", 328, "POST", "/api/v1/workspaces/{workspace_id}/variables", g.modelRoute(createVariable, false,
		"/api/v1/workspaces/{workspace_id}/variables", operator(), team("apply", "workspace", "workspace_id")))
	special("workspaces", 345, "PATCH", "/api/v1/workspaces/{workspace_id}/variables/{variable_id}", g.modelRoute(updateVariable, true,
		"/api/v1/workspaces/{workspace_id}/variables/{variable_id}", operator(), team("apply", "workspace", "workspace_id")))
	special("workspaces", 395, "POST", "/api/v1/workspaces/{workspace_id}/team-access", g.modelRoute(teamAccess, false,
		"/api/v1/workspaces/{workspace_id}/team-access", admin(), team("admin", "workspace", "workspace_id")))
	special("workspaces", 428, "PUT", "/api/v1/workspaces/{workspace_id}/team-access/{team_id}", g.modelRoute(teamAccess, false,
		"/api/v1/workspaces/{workspace_id}/team-access/{team_id}", admin(), team("admin", "workspace", "workspace_id")))
	special("projects", 38, "POST", "/api/v1/projects", g.createProject)
	special("runs", 75, "POST", "/api/v1/runs", g.createRun)
	special("webhook", 187, "POST", "/api/v1/webhooks/github", g.githubWebhook)
	g.tfcRoutes(func(line int, method, path string, h http.HandlerFunc) { special("tfc_compat", line, method, path, h) })

	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if moduleOrder[a.mod] != moduleOrder[b.mod] {
			return moduleOrder[a.mod] < moduleOrder[b.mod]
		}
		return a.line < b.line
	})
	rg := newRegistry()
	for _, e := range entries {
		rg.handle(e.methods, e.path, e.h)
	}
	return rg
}

// ── health ──

type dependencyStatus struct {
	Status    string   `json:"status"`
	LatencyMS *float64 `json:"latency_ms"`
	Error     *string  `json:"error"`
}

func healthBody(status string, services pyjson.Object) pyjson.Object {
	if services == nil {
		services = pyjson.Object{}
	}
	return pyjson.KV("status", status, "service", "api-gateway", "services", services)
}

// health 는 종료 전 드레인 중이면 503 이다: lb·readiness 가 새 요청을 다른 인스턴스로 보낸다 (들어온 요청은 처리한다).
func (g *gateway) health(w http.ResponseWriter, r *http.Request) {
	if g.draining.Load() {
		httpapi.JSON(w, http.StatusServiceUnavailable, healthBody("draining", nil))
		return
	}
	httpapi.JSON(w, http.StatusOK, healthBody("ok", nil))
}

func (g *gateway) healthDetailed(w http.ResponseWriter, r *http.Request) {
	services := pyjson.Object{}
	overall := "ok"
	client := &http.Client{Timeout: 5 * time.Second}
	for _, s := range []struct {
		name string
		b    backend
	}{{"workspace-service", workspace}, {"execution-engine", execution}, {"state-manager", state}, {"lock-manager", lock},
		{"secret-manager", secret}, {"auth-service", auth}} {
		st := dependencyStatus{Status: "ok"}
		req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, g.cfg.backends[s.b]+"/health", nil)
		resp, err := client.Do(req)
		if err != nil {
			g.log.Warn(fmt.Sprintf("%s 헬스체크 실패: %s", s.name, err))
			msg := err.Error()
			st = dependencyStatus{Status: "error", Error: &msg}
		} else {
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				st.Status = "error"
			}
		}
		if st.Status != "ok" {
			overall = "degraded"
		}
		services = append(services, pyjson.Field{Key: s.name, Value: st})
	}
	httpapi.JSON(w, http.StatusOK, healthBody(overall, services))
}

// ── well-known ──

func (g *gateway) terraformDiscovery(w http.ResponseWriter, r *http.Request) {
	base := g.cfg.gatewayBaseURL + "/api/v2/"
	httpapi.JSON(w, http.StatusOK, pyjson.KV("state.v2", base, "tfe.v2", base, "tfe.v2.1", base, "tfe.v2.2", base))
}

// cliTokensRedirect 는 CLI 가 여는 토큰 페이지를 웹으로 보낸다: 첫 CORS origin, 그것이 비었거나 localhost 면 localhost 가 아닌 첫 origin.
func (g *gateway) cliTokensRedirect(w http.ResponseWriter, r *http.Request) {
	front := ""
	if len(g.cfg.corsOrigins) > 0 {
		front = g.cfg.corsOrigins[0]
	}
	if front == "" || strings.Contains(front, "localhost") {
		for _, o := range g.cfg.corsOrigins {
			if !strings.Contains(o, "localhost") {
				front = o
				break
			}
		}
	}
	w.Header().Set("Location", strings.TrimRight(front, "/")+"/account?tab=tokens")
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusFound)
}

// ── 워크스페이스 ──

// listWorkspaces 는 쿼리 형식을 FastAPI 처럼 검사하고(틀리면 422) 받은 쿼리를 그대로 넘긴다.
func (g *gateway) listWorkspaces(w http.ResponseWriter, r *http.Request) {
	if !g.run(w, r, []check{viewer()}) {
		return
	}
	if _, errs := httpapi.QueryValues(r, httpapi.Spec{Name: "name", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "project_id", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "organization_id", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "status", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "tag", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "locked", Kind: httpapi.Bool, Default: false},
		httpapi.Spec{Name: "limit", Kind: httpapi.Int, Default: int64(20)},
		httpapi.Spec{Name: "offset", Kind: httpapi.Int, Default: int64(0)}); errs != nil {
		httpapi.Validation(w, errs)
		return
	}
	g.proxy(w, r, workspace, "/api/v1/workspaces/", subject, nil)
}

func (g *gateway) createWorkspace(w http.ResponseWriter, r *http.Request) {
	if !g.run(w, r, []check{operator()}) {
		return
	}
	body, values, ok := g.validateModel(w, r, createWorkspace, false)
	if !ok {
		return
	}
	projectID, _ := values["project_id"].(string)
	if !g.authorizeAction(w, r, "apply", "project", projectID) {
		return
	}
	g.proxy(w, r, workspace, "/api/v1/workspaces/", plain, body)
}

// modelRoute 는 본문을 pydantic 모델로 검사해 다시 쓴 JSON 을 보내는 라우트다 (검사는 의존성 순서, 본문 검증은 그 뒤).
func (g *gateway) modelRoute(m model, unsetOnly bool, target string, checks ...check) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !g.run(w, r, checks) {
			return
		}
		body, _, ok := g.validateModel(w, r, m, unsetOnly)
		if ok {
			g.proxy(w, r, workspace, fill(target, r), plain, body)
		}
	}
}

var roleCeiling = map[int][]string{3: {"read", "plan", "apply", "admin"}, 2: {"read", "plan", "apply"}, 1: {"read"}}

// workspacePermissions 는 화면이 버튼을 보일지 정하는 이 사용자의 액션이다: 역할 상한과 팀 판정(read 로 물은 effective_permissions)의 교집합.
func (g *gateway) workspacePermissions(w http.ResponseWriter, r *http.Request) {
	if !g.run(w, r, []check{viewer()}) {
		return
	}
	u, id := userFrom(r), r.PathValue("workspace_id")
	ceiling := roleCeiling[highestLevel(u.Roles)]
	actions := ceiling
	if enforce := g.cfg.teamEnforce && !g.cfg.teamShadow; enforce && highestLevel(u.Roles) < roleLevel["administrator"] {
		d, err := g.authz.authorize(r.Context(), u, "workspace", id, "read")
		switch {
		case err != nil:
			actions = intersect(ceiling, []string{"read"}) // 불확실하면 읽기만 (백엔드가 쓸 때 다시 본다)
		case d.reason == "fail_open" || d.reason == "flag_disabled_open" || d.reason == "administrator_bypass":
		default:
			actions = intersect(ceiling, d.permissions)
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("workspace_id", id, "actions", orEmpty(actions), "can_manage_variables", slices.Contains(actions, "apply")))
}

func intersect(order, set []string) []string {
	out := []string{}
	for _, a := range order {
		if slices.Contains(set, a) {
			out = append(out, a)
		}
	}
	return out
}

// createProject: 전역 operator 이상(역할 이름 그대로) 또는 어느 팀이든 팀 관리자.
func (g *gateway) createProject(w http.ResponseWriter, r *http.Request) {
	if !g.run(w, r, []check{viewer()}) {
		return
	}
	u := userFrom(r)
	if !slices.ContainsFunc(u.Roles, func(s string) bool { return s == "operator" || s == "administrator" }) && len(u.AdminTeams) == 0 {
		httpapi.Detail(w, http.StatusForbidden, "프로젝트 생성 권한이 없습니다.")
		return
	}
	g.proxy(w, r, workspace, "/api/v1/projects/", subject, nil)
}

// createRun 은 본문의 operation·auto_apply 로 필요한 권한(plan·apply)을 정하고 대상 워크스페이스에 인가한다. 본문은 그대로 보내고,
// 실행한 사람은 인증한 주체를 X-Subject-User 로 넘긴다 (workspace 가 본문 user_id 대신 쓴다).
func (g *gateway) createRun(w http.ResponseWriter, r *http.Request) {
	if !g.run(w, r, []check{operator()}) {
		return
	}
	raw, err := readBody(r)
	if err != nil {
		g.writeError(w, err)
		return
	}
	var body map[string]any
	if json.Unmarshal(raw, &body) != nil || body == nil {
		body = map[string]any{}
	}
	action := "apply"
	if strings.ToLower(strings.TrimSpace(pyStr(get(body, "operation", ""), ""))) == "plan" && !truthy(body["auto_apply"]) {
		action = "plan"
	}
	if !g.authorizeAction(w, r, action, "workspace", pyStr(get(body, "workspace_id", ""), "")) {
		return
	}
	g.proxy(w, r, workspace, "/api/v1/runs/", subject, raw)
}

// get 은 Python dict.get(key, def) 다: 키가 없을 때만 def (값이 null 이면 nil).
func get(m map[string]any, key string, def any) any {
	if v, ok := m[key]; ok {
		return v
	}
	return def
}

// pyStr 은 Python str(값) 이다 (None 은 "None").
func pyStr(v any, _ string) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		return pyjson.Dumps(x)
	case pyjson.Int:
		return string(x)
	}
	return fmt.Sprint(v) // shortcut: list·dict 는 Python repr 이 아니다. 오류 문구에만 쓰여 그런 값이 오지 않는다
}

// ── GitHub 웹훅 ──

// githubWebhook 은 서명이 있는 push·pull_request(opened·synchronize)만 workspace 로 넘긴다 (응답을 기다리지 않는다:
// GitHub 은 10초 안에 답을 받아야 한다). GATEWAY_GITHUB_WEBHOOK_SECRET 이 있으면 여기서 서명을 확인한다.
func (g *gateway) githubWebhook(w http.ResponseWriter, r *http.Request) {
	signature, event, delivery := r.Header.Get("X-Hub-Signature-256"), r.Header.Get("X-Github-Event"), r.Header.Get("X-Github-Delivery")
	raw, err := readBody(r)
	if err != nil {
		g.writeError(w, err)
		return
	}
	if signature == "" {
		g.log.Warn(fmt.Sprintf("서명 없는 웹훅 거부: event=%s, delivery_id=%s", event, delivery))
		httpapi.Detail(w, http.StatusUnauthorized, "웹훅 서명이 없습니다.")
		return
	}
	verified := false
	if g.cfg.webhookSecret != "" {
		mac := hmac.New(sha256.New, []byte(g.cfg.webhookSecret))
		mac.Write(raw)
		if !hmac.Equal([]byte("sha256="+hex.EncodeToString(mac.Sum(nil))), []byte(signature)) {
			g.log.Warn(fmt.Sprintf("웹훅 서명 검증 실패: event=%s, delivery_id=%s", event, delivery))
			httpapi.Detail(w, http.StatusUnauthorized, "웹훅 서명 검증에 실패했습니다.")
			return
		}
		verified = true
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil || payload == nil {
		// shortcut: Python 은 JSON 이 아니거나 객체가 아니면 처리되지 않은 예외로 500 이었다. 같게 둔다 (GitHub 은 늘 객체를 보낸다)
		httpapi.Detail(w, http.StatusInternalServerError, "내부 서버 오류가 발생했습니다.")
		return
	}
	if event != "push" && event != "pull_request" {
		httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "ignored", "event", event))
		return
	}
	if event == "pull_request" {
		if action, _ := get(payload, "action", "").(string); action != "opened" && action != "synchronize" {
			httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "ignored", "action", get(payload, "action", "")))
			return
		}
	}
	g.log.Info(fmt.Sprintf("웹훅 이벤트 수신: event=%s, delivery_id=%s", event, delivery))
	forward, _ := json.Marshal(map[string]any{"event_type": event, "delivery_id": delivery, "payload": json.RawMessage(raw),
		"signature": signature, "raw_body_b64": base64.StdEncoding.EncodeToString(raw), "gateway_verified": verified})
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 30*time.Second)
		defer cancel()
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, g.cfg.backends[workspace]+"/internal/webhooks/github", bytes.NewReader(forward))
		req.Header.Set("Content-Type", "application/json")
		resp, err := g.client.Do(req)
		if err != nil {
			g.log.Error("Workspace Service 웹훅 전달 중 오류 발생", "error", err.Error())
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
			g.log.Error(fmt.Sprintf("Workspace Service 웹훅 전달 실패: status=%d, body=%s", resp.StatusCode, b))
		}
	}()
	httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "accepted", "event", event))
}
