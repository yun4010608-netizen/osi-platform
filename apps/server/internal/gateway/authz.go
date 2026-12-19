package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// 인가: 역할 검사(Python rbac.require_*)와 팀 접근(team_access.enforce_team_access·authorize_action). 라우트는 Python 의존성
// 순서대로 검사를 돈다. 하나라도 응답을 썼으면(거절) 거기서 멈춘다.

type check func(g *gateway, w http.ResponseWriter, r *http.Request) bool

func requireUser(w http.ResponseWriter, r *http.Request) *user {
	u := userFrom(r)
	if u == nil {
		httpapi.Detail(w, http.StatusUnauthorized, errNoUser.Error())
	}
	return u
}

func viewer() check {
	return func(_ *gateway, w http.ResponseWriter, r *http.Request) bool { return requireUser(w, r) != nil }
}

func operator() check {
	return func(_ *gateway, w http.ResponseWriter, r *http.Request) bool {
		u := requireUser(w, r)
		if u == nil {
			return false
		}
		if highestLevel(u.Roles) < roleLevel["operator"] {
			httpapi.Detail(w, http.StatusForbidden, "Operator 이상의 권한이 필요합니다.")
			return false
		}
		return true
	}
}

func admin() check {
	return func(_ *gateway, w http.ResponseWriter, r *http.Request) bool {
		u := requireUser(w, r)
		if u == nil {
			return false
		}
		if highestLevel(u.Roles) < roleLevel["administrator"] {
			httpapi.Detail(w, http.StatusForbidden, "관리자 권한이 필요합니다.")
			return false
		}
		return true
	}
}

// team 은 경로 값(param)의 리소스에 action 을 인가한다 (enforce_team_access).
func team(action, kind, param string) check {
	return func(g *gateway, w http.ResponseWriter, r *http.Request) bool {
		return g.authorizeAction(w, r, action, kind, r.PathValue(param))
	}
}

type decision struct {
	allow       bool
	reason      string
	permissions []string
}

var errAuthzUnavailable = errors.New("authorize 백엔드 도달 불가")

// authorizeAction 은 Python authorize_action 이다: 강제·shadow 가 모두 꺼져 있으면 아무것도 하지 않고, 조직 관리자는 묻지 않고
// 통과한다. 강제 모드에서 거절은 403(단 not_found 는 백엔드의 404 로 넘긴다), 도달 불가(fail_closed)는 503.
// shadow 모드는 막지 않고 기록만 한다.
func (g *gateway) authorizeAction(w http.ResponseWriter, r *http.Request, action, kind, id string) bool {
	status, detail := g.authorizeStatus(r, action, kind, id)
	if status != 0 {
		httpapi.Detail(w, status, detail)
		return false
	}
	return true
}

// authorizeStatus 는 authorizeAction 의 판정이다: 통과면 0, 아니면 Python HTTPException 의 상태·detail (TFC 라우트는 이것을
// JSON:API 오류로 바꾼다).
func (g *gateway) authorizeStatus(r *http.Request, action, kind, id string) (int, string) {
	enforce := g.cfg.teamEnforce && !g.cfg.teamShadow
	if !g.cfg.teamEnforce && !g.cfg.teamShadow {
		return 0, ""
	}
	u := userFrom(r)
	if u == nil {
		return http.StatusUnauthorized, errNoUser.Error()
	}
	if highestLevel(u.Roles) >= roleLevel["administrator"] {
		return 0, ""
	}
	d, err := g.authz.authorize(r.Context(), u, kind, id, action)
	if err != nil {
		if !enforce {
			g.log.Warn(fmt.Sprintf("shadow authz: 백엔드 도달 불가로 판정 불가, 차단 없이 통과 (identity=%s resource=%s:%s action=%s)",
				u.identity(), kind, id, action))
			return 0, ""
		}
		return http.StatusServiceUnavailable, "인가 서비스를 일시적으로 사용할 수 없습니다."
	}
	if d.allow || d.reason == "not_found" {
		return 0, ""
	}
	if !enforce {
		reason := or(d.reason, "unknown")
		g.metrics.incShadow(reason)
		g.log.Warn(fmt.Sprintf("shadow authz would-be denial: identity=%s teams=%v resource=%s:%s action=%s reason=%s effective_permissions=%v",
			u.identity(), u.Teams, kind, id, action, reason, d.permissions))
		return 0, ""
	}
	return http.StatusForbidden, "이 작업을 수행할 권한이 없습니다."
}

// authzClient 는 workspace 의 POST /internal/authorize 다 (5초, 연결 실패·시간 초과·5xx 는 두 번까지). 판정은 인스턴스마다 15초
// 캐시한다 (최대 1만 개, fail-open 판정은 캐시하지 않는다). 도달하지 못하면 fail_closed 는 오류, fail_open 은 허용.
type authzClient struct {
	g     *gateway
	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	d       decision
	expires time.Time
}

const (
	authzTimeout  = 5 * time.Second
	authzTTL      = 15 * time.Second
	authzMaxCache = 10_000
)

func newAuthzClient(g *gateway) *authzClient { return &authzClient{g: g, cache: map[string]cached{}} }

func sortedCopy(v []string) []string {
	out := slices.Clone(v)
	slices.Sort(out)
	return out
}

func (c *authzClient) authorize(ctx context.Context, u *user, kind, id, action string) (decision, error) {
	key := strings.Join([]string{u.identity(), strings.Join(sortedCopy(u.Teams), "\x1f"), strings.Join(sortedCopy(u.AdminTeams), "\x1f"),
		kind, id, action}, "\x1e")
	c.mu.Lock()
	if e, ok := c.cache[key]; ok {
		if time.Now().Before(e.expires) {
			c.mu.Unlock()
			return e.d, nil
		}
		delete(c.cache, key)
	}
	c.mu.Unlock()
	d, err := c.fetch(ctx, u, kind, id, action)
	if err != nil || d.reason == "fail_open" {
		return d, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	t := time.Now()
	for k, e := range c.cache {
		if !t.Before(e.expires) {
			delete(c.cache, k)
		}
	}
	if _, ok := c.cache[key]; !ok && len(c.cache) >= authzMaxCache {
		oldest := ""
		for k, e := range c.cache {
			if oldest == "" || e.expires.Before(c.cache[oldest].expires) {
				oldest = k
			}
		}
		delete(c.cache, oldest)
	}
	c.cache[key] = cached{d, t.Add(authzTTL)}
	return d, nil
}

func (c *authzClient) unavailable(detail string) (decision, error) {
	if c.g.cfg.failClosed {
		c.g.log.Warn("authorize 백엔드 도달 불가, fail-closed로 거부(503): " + detail)
		return decision{}, errAuthzUnavailable
	}
	c.g.metrics.incFailOpen()
	c.g.log.Warn("authorize 백엔드 도달 불가, fail-open으로 허용: " + detail)
	return decision{allow: true, reason: "fail_open", permissions: []string{}}, nil
}

func (c *authzClient) fetch(ctx context.Context, u *user, kind, id, action string) (decision, error) {
	authType := "jwt"
	if u.APIToken {
		authType = "api_token"
	}
	payload, _ := json.Marshal(map[string]any{
		"subject":  map[string]any{"identity": u.identity(), "roles": orEmpty(u.Roles), "teams": orEmpty(u.Teams), "admin_teams": orEmpty(u.AdminTeams), "auth_type": authType},
		"resource": map[string]string{"kind": kind, "id": id},
		"action":   action,
	})
	url := c.g.cfg.backends[workspace] + "/internal/authorize"
	for attempt := 1; attempt <= proxyAttempts; attempt++ {
		rctx, cancel := context.WithTimeout(ctx, authzTimeout)
		req, _ := http.NewRequestWithContext(rctx, http.MethodPost, url, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.g.client.Do(req)
		if err != nil {
			cancel()
			if attempt < proxyAttempts {
				time.Sleep(proxyBackoff * time.Duration(attempt))
				continue
			}
			return c.unavailable(err.Error())
		}
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		cancel()
		if resp.StatusCode >= 500 {
			if attempt < proxyAttempts {
				time.Sleep(proxyBackoff * time.Duration(attempt))
				continue
			}
			return c.unavailable(fmt.Sprintf("authorize backend returned %d", resp.StatusCode))
		}
		var v map[string]any
		if json.Unmarshal(raw, &v) != nil || v == nil {
			return c.unavailable("invalid authorize response body")
		}
		allow, present := v["allow"]
		if !present {
			return c.unavailable("malformed authorize decision")
		}
		perms := []string{}
		if list, ok := v["effective_permissions"].([]any); ok {
			for _, p := range list {
				perms = append(perms, str(p))
			}
		}
		return decision{allow: truthy(allow), reason: str(v["reason"]), permissions: perms}, nil
	}
	return c.unavailable("authorize backend unreachable")
}

// truthy 는 Python bool(값) 이다.
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	case pyjson.Object:
		return len(x) > 0
	case pyjson.Int:
		return x != "0"
	}
	return true
}

func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}
