package gateway

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
)

// ── CORS (Starlette CORSMiddleware: allow_origins=설정, credentials, 모든 메서드·헤더) ──

const preflightVary = "Origin, Access-Control-Request-Method, Access-Control-Request-Headers, Access-Control-Request-Private-Network"

func (g *gateway) withCORS(next http.Handler) http.Handler {
	allowed := func(origin string) bool {
		return slices.Contains(g.cfg.corsOrigins, "*") || slices.Contains(g.cfg.corsOrigins, origin)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin, hasOrigin := r.Header.Get("Origin"), r.Header["Origin"] != nil
		if hasOrigin && r.Method == http.MethodOptions && r.Header["Access-Control-Request-Method"] != nil {
			h := w.Header()
			h.Set("Vary", preflightVary)
			h.Set("Access-Control-Allow-Methods", "DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT, QUERY")
			h.Set("Access-Control-Max-Age", "600")
			h.Set("Access-Control-Allow-Credentials", "true")
			var failures []string
			if allowed(origin) {
				h.Set("Access-Control-Allow-Origin", origin)
			} else {
				failures = append(failures, "origin")
			}
			if !slices.Contains([]string{"DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT", "QUERY"}, r.Header.Get("Access-Control-Request-Method")) {
				failures = append(failures, "method")
			}
			if r.Header["Access-Control-Request-Headers"] != nil {
				h.Set("Access-Control-Allow-Headers", r.Header.Get("Access-Control-Request-Headers"))
			}
			if r.Header["Access-Control-Request-Private-Network"] != nil {
				failures = append(failures, "private-network")
			}
			text, status := "OK", http.StatusOK
			if len(failures) > 0 {
				text, status = "Disallowed CORS "+strings.Join(failures, ", "), http.StatusBadRequest
			}
			h.Set("Content-Type", "text/plain; charset=utf-8")
			h.Set("Content-Length", strconv.Itoa(len(text)))
			w.WriteHeader(status)
			w.Write([]byte(text))
			return
		}
		// Origin 이 없어도 Vary: Origin 은 붙는다 (Starlette 의 마지막 갈래)
		next.ServeHTTP(hooked(w, func(int) {
			h := w.Header()
			if hasOrigin {
				h.Set("Access-Control-Allow-Credentials", "true")
				if allowed(origin) {
					h.Set("Access-Control-Allow-Origin", origin)
				}
			}
			h.Set("Vary", strings.Join(append(slices.Clone(h.Values("Vary")), "Origin"), ", "))
		}), r)
	})
}

// ── 보안 헤더 (모든 응답에 덮어쓴다) ──

var securityHeaders = [][2]string{
	{"Content-Security-Policy", "script-src 'self'"},
	{"X-Content-Type-Options", "nosniff"},
	{"X-Frame-Options", "DENY"},
	{"Referrer-Policy", "strict-origin-when-cross-origin"},
	{"X-XSS-Protection", "1; mode=block"},
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(hooked(w, func(int) {
			for _, h := range securityHeaders {
				w.Header().Set(h[0], h[1])
			}
		}), r)
	})
}

// ── 인증 ──

var (
	signedQuery = []struct {
		re      *regexp.Regexp
		purpose string
	}{
		{regexp.MustCompile(`^/api/v2/state-versions/([^/]+)/download$`), "state-download"},
		{regexp.MustCompile(`^/api/v2/configuration-versions/([^/]+)/upload$`), "configuration-upload"},
	}
	planLog = regexp.MustCompile(`^/api/v2/plans/([^/]+)/log/(\d+)-([0-9a-f]+)$`)
)

// signedOK 는 서명 URL 이다. 맞으면 사용자 없이 통과, 아니면 일반 인증으로 간다 (Python 과 같다).
func (g *gateway) signedOK(r *http.Request) bool {
	for _, s := range signedQuery {
		if m := s.re.FindStringSubmatch(r.URL.Path); m != nil {
			return g.verifySigned(s.purpose, m[1], httpapi.Query(r, "ts"), httpapi.Query(r, "sig"))
		}
	}
	if m := planLog.FindStringSubmatch(r.URL.Path); m != nil {
		return g.verifySigned("plan-log", m[1], m[2], m[3])
	}
	return false
}

func (g *gateway) withAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPublic(r.URL.Path) || r.Method == http.MethodOptions || g.signedOK(r) {
			next.ServeHTTP(w, r)
			return
		}
		header := r.Header.Get("Authorization")
		if !strings.HasPrefix(header, "Bearer ") {
			httpapi.Detail(w, http.StatusUnauthorized, "인증 토큰이 필요합니다.")
			return
		}
		token := header[len("Bearer "):]
		var u *user
		if strings.HasPrefix(token, "osi-") {
			var err error
			if u, err = g.verifyAPIToken(r.Context(), token); err != nil {
				httpapi.Detail(w, http.StatusUnauthorized, err.Error())
				return
			}
		} else {
			claims := g.verifyAccess(token)
			if claims == nil {
				httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않거나 만료된 토큰입니다.")
				return
			}
			if g.revoked(r.Context(), claims) {
				httpapi.Detail(w, http.StatusUnauthorized, "로그아웃되었거나 무효화된 토큰입니다.")
				return
			}
			// 임시 비밀번호를 아직 바꾸지 않았다: 비밀번호 변경·내 정보·로그아웃만
			if b, _ := claims["pwd_change_required"].(bool); b && !allowedBeforePasswordChange[r.URL.Path] {
				httpapi.JSON(w, http.StatusForbidden, map[string]string{"detail": "임시 비밀번호를 먼저 바꿔야 합니다.", "code": "password_change_required"})
				return
			}
			u = jwtUser(claims)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), userKey{}, u)))
	})
}

// ── API 토큰 범위 (/api/v1/workspaces|state|locks/{id}, /api/v1/projects/{id}) ──

var (
	workspacePaths = []*regexp.Regexp{regexp.MustCompile(`^/api/v1/workspaces/([^/]+)`), regexp.MustCompile(`^/api/v1/state/([^/]+)`),
		regexp.MustCompile(`^/api/v1/locks/([^/]+)`)}
	projectPath = regexp.MustCompile(`^/api/v1/projects/([^/]+)`)
)

func scopeAllows(scopeType string, resources []string, kind, id string) bool {
	switch {
	case scopeType == "organization":
		return true
	case scopeType == "project" && kind == "project":
		return slices.Contains(resources, id)
	case scopeType == "project" && kind == "workspace":
		return true // 워크스페이스가 어느 프로젝트인지 여기서는 모른다: 백엔드가 본다
	case scopeType == "workspace" && kind == "workspace":
		return slices.Contains(resources, id)
	}
	return false
}

func (g *gateway) withTokenScope(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u := userFrom(r); u != nil && u.APIToken {
			kind, id := "", ""
			for _, re := range workspacePaths {
				if m := re.FindStringSubmatch(r.URL.Path); m != nil {
					kind, id = "workspace", m[1]
					break
				}
			}
			if kind == "" {
				if m := projectPath.FindStringSubmatch(r.URL.Path); m != nil {
					kind, id = "project", m[1]
				}
			}
			if kind != "" && !scopeAllows(u.ScopeType, u.ScopeResources, kind, id) {
				g.log.Warn(fmt.Sprintf("Token scope 접근 거부: scope_type=%s, resource=%s:%s", u.ScopeType, kind, id))
				httpapi.Detail(w, http.StatusForbidden, "토큰의 접근 범위를 벗어난 리소스입니다")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// ── 요청 제한 (Redis sorted set 슬라이딩 윈도우, Python 과 같은 키라 섞여 도는 동안 함께 센다) ──

const (
	loginFailLimit  = 10
	loginWindow     = 300
	loginBlock      = 900
	refreshLimit    = 30
	refreshWindow   = 60
	apiTokenLimit   = 1000
	apiTokenWindow  = 60
	tooManyRequests = "요청 횟수가 제한을 초과했습니다."
)

func limited(w http.ResponseWriter, retryAfter int, headers map[string]string) {
	for k, v := range headers {
		w.Header().Set(k, v)
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	httpapi.JSON(w, http.StatusTooManyRequests, struct {
		Detail     string `json:"detail"`
		RetryAfter int    `json:"retry_after"`
	}{tooManyRequests, retryAfter})
}

// member 는 sorted set 의 한 요청이다. Python 은 str(time.time()) 이라 같은 시각의 요청이 하나로 셌다.
func member(t float64) string {
	b := make([]byte, 4)
	rand.Read(b)
	return strconv.FormatFloat(t, 'f', 6, 64) + "-" + hex.EncodeToString(b)
}

func unix(t time.Time) float64 { return float64(t.UnixNano()) / 1e9 }

// window 는 ZREMRANGEBYSCORE·ZADD·ZCARD·EXPIRE 한 묶음이고 지금 수를 돌려준다.
func (g *gateway) window(ctx context.Context, key string, seconds int) (int64, float64, error) {
	t := unix(now())
	pipe := g.rdb.TxPipeline()
	pipe.ZRemRangeByScore(ctx, key, "0", strconv.FormatFloat(t-float64(seconds), 'f', -1, 64))
	pipe.ZAdd(ctx, key, redis.Z{Score: t, Member: member(t)})
	card := pipe.ZCard(ctx, key)
	pipe.Expire(ctx, key, time.Duration(seconds)*time.Second)
	_, err := pipe.Exec(ctx)
	return card.Val(), t, err
}

func (g *gateway) withRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !g.cfg.rateLimitOn || r.Method == http.MethodOptions {
			next.ServeHTTP(w, r)
			return
		}
		ctx, ip, u := r.Context(), g.cfg.trusted.clientIP(r.RemoteAddr, r.Header.Get("X-Forwarded-For")), userFrom(r)
		// 사용자의 email 은 비어 있어도 그 값을 쓴다 (Python 의 user dict 에는 email 키가 늘 있어 get(…, 기본값) 이 빈 문자열을 준다)
		who := ip
		if u != nil {
			who = u.Email
		}
		switch r.URL.Path {
		case "/api/v1/auth/login", "/api/v1/auth/google/login":
			// IP 마다 5분에 실패 10번이면 15분 막는다. 실패는 응답이 401·403 일 때 센다
			blocked, err := g.rdb.Get(ctx, "ratelimit:login:blocked:"+ip).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				g.log.Warn("로그인 rate limit 확인 실패: " + err.Error())
			} else if blocked != "" {
				ttl, _ := g.rdb.TTL(ctx, "ratelimit:login:blocked:"+ip).Result()
				limited(w, max(1, int(ttl.Seconds())), nil)
				return
			}
			t := unix(now())
			pipe := g.rdb.TxPipeline()
			pipe.ZRemRangeByScore(ctx, "ratelimit:login:"+ip, "0", strconv.FormatFloat(t-loginWindow, 'f', -1, 64))
			card := pipe.ZCard(ctx, "ratelimit:login:"+ip)
			if _, err := pipe.Exec(ctx); err != nil {
				g.log.Warn("로그인 rate limit 확인 실패: " + err.Error())
			} else if card.Val() >= loginFailLimit {
				g.rdb.SetEx(ctx, "ratelimit:login:blocked:"+ip, "1", loginBlock*time.Second)
				limited(w, loginBlock, nil)
				return
			}
			hw := hooked(w, nil)
			next.ServeHTTP(hw, r)
			if hw.status == http.StatusUnauthorized || hw.status == http.StatusForbidden {
				t := unix(now())
				pipe := g.rdb.TxPipeline()
				pipe.ZAdd(ctx, "ratelimit:login:"+ip, redis.Z{Score: t, Member: member(t)})
				pipe.Expire(ctx, "ratelimit:login:"+ip, loginWindow*time.Second)
				if _, err := pipe.Exec(context.WithoutCancel(ctx)); err != nil {
					g.log.Warn("로그인 실패 기록 실패: " + err.Error())
				}
			}
			return
		case "/api/v1/auth/token/refresh":
			if n, _, err := g.window(ctx, "ratelimit:refresh:"+who, refreshWindow); err != nil {
				g.log.Warn("토큰 갱신 rate limit 확인 실패: " + err.Error())
			} else if n > refreshLimit {
				limited(w, refreshWindow, nil)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if u != nil && u.APIToken {
			if n, _, err := g.window(ctx, "ratelimit:api_token:"+who, apiTokenWindow); err != nil {
				g.log.Warn("API Token rate limit 확인 실패: " + err.Error())
			} else if n > apiTokenLimit {
				limited(w, apiTokenWindow, nil)
				return
			}
		}
		limit, key := g.cfg.rateLimitUser, "ratelimit:"+who
		if u != nil {
			if slices.Contains(u.Roles, "administrator") {
				limit = g.cfg.rateLimitAdmin
			}
		}
		n, t, err := g.window(ctx, key, g.cfg.rateLimitWindow)
		if err != nil {
			g.log.Warn("Rate limiting 처리 실패, 요청 통과: " + err.Error())
			next.ServeHTTP(w, r)
			return
		}
		headers := map[string]string{"X-RateLimit-Limit": strconv.Itoa(limit),
			"X-RateLimit-Remaining": strconv.Itoa(max(0, limit-int(n))), "X-RateLimit-Reset": strconv.Itoa(int(t) + g.cfg.rateLimitWindow)}
		if n > int64(limit) {
			// 가장 오래된 요청이 창에서 빠질 때까지. Python 은 계산이 늘 0 이 되어 1초였다
			retry := 1
			if oldest, err := g.rdb.ZRangeWithScores(ctx, key, 0, 0).Result(); err == nil && len(oldest) == 1 {
				retry = max(1, int(math.Ceil(oldest[0].Score+float64(g.cfg.rateLimitWindow)-t)))
			}
			limited(w, retry, headers)
			return
		}
		for k, v := range headers {
			w.Header().Set(k, v)
		}
		next.ServeHTTP(w, r)
	})
}

// ── 메트릭 (Prometheus 텍스트, GET /metrics 는 인증이 필요하다 — Python 과 같다) ──

func (g *gateway) withMetrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/metrics" {
			next.ServeHTTP(w, r)
			return
		}
		// 라우트 패턴은 registry 가 적는다 (인증이 r.WithContext 로 요청을 복사해 r.Pattern 은 여기서 보이지 않는다).
		// 경로 대신 패턴이라 id 가 라벨이 되지 않는다. Python 은 UUID·숫자만 바꿔 ws_… 같은 id 가 라벨이 됐다
		var endpoint string
		start, hw := now(), hooked(w, nil)
		next.ServeHTTP(hw, r.WithContext(context.WithValue(r.Context(), patternKey{}, &endpoint)))
		g.metrics.observe(r.Method, or(endpoint, "unmatched"), hw.status, now().Sub(start).Seconds())
	})
}
