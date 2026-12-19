// Package gateway 는 API 게이트웨이(Python osi.gateway, 바깥 포트 :8000)를 옮긴 것이다.
// 인증(JWT·API 토큰·서명 URL), 토큰 범위, 요청 제한, 역할·팀 인가 뒤 루프백의 각 서비스로 프록시한다.
//
// 미들웨어 순서는 Python 과 같다 (바깥 → 안): CORS → 보안 헤더 → 인증 → 토큰 범위 → 요청 제한 → 메트릭 → 라우트.
package gateway

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
	"osi/internal/logging"
	"osi/internal/mysql"
)

type gateway struct {
	cfg      settings
	rdb      redis.UniversalClient
	client   *http.Client // 백엔드 호출 (리다이렉트를 따라가지 않는다: 3xx 는 그대로 넘긴다)
	authz    *authzClient
	metrics  *metrics
	log      *slog.Logger
	draining atomic.Bool
}

// handler 는 실행기가 부르는 Drain(첫 종료 신호: /health 503)과 Close(Redis 닫기)를 갖는다.
type handler struct {
	http.Handler
	g *gateway
}

func (h handler) Drain()       { h.g.draining.Store(true) }
func (h handler) Close() error { return h.g.rdb.Close() }

// New 는 gateway 를 만든다. 설정은 Python gateway/config.py 와 같은 GATEWAY_ 환경 변수다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "gateway", "osi.gateway")
	production, err := mysql.Production(getenv)
	if err != nil {
		return nil, err
	}
	cfg, err := loadSettings(getenv)
	if err != nil {
		return nil, err
	}
	if err := securityCheck(getenv, cfg, production, log); err != nil {
		return nil, err
	}
	opt, err := redis.ParseURL(cfg.redisURL)
	if err != nil {
		return nil, err
	}
	g := &gateway{cfg: cfg, rdb: redis.NewClient(opt), log: log, metrics: newMetrics(),
		client: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	g.authz = newAuthzClient(g)
	log.Info("API 게이트웨이 시작 완료")
	return handler{Handler: g.chain(g.routes()), g: g}, nil
}

func (g *gateway) chain(h http.Handler) http.Handler {
	h = g.withMetrics(h)
	h = g.withRateLimit(h)
	h = g.withTokenScope(h)
	h = g.withAuth(h)
	h = withSecurityHeaders(h)
	h = g.withCORS(h)
	return g.recoverPanics(h)
}

// recoverPanics 는 Python general_exception_handler 다: 처리되지 않은 오류는 500 과 정해진 문구. Starlette 는 이것을 모든
// 미들웨어 바깥(ServerErrorMiddleware)에서 새 응답으로 만들어, 미들웨어가 붙이던 헤더(보안·CORS·요청 제한)가 없다.
func (g *gateway) recoverPanics(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				if u, ok := v.(unhandled); ok {
					v = u.err.Error()
				}
				g.log.Error("처리되지 않은 예외", "error", fmt.Sprint(v))
				clear(w.Header())
				httpapi.Detail(w, http.StatusInternalServerError, "내부 서버 오류가 발생했습니다.")
			}
		}()
		h.ServeHTTP(w, r)
	})
}

// registry 는 Python 선언 순서대로 등록한 라우트다. ServeMux 가 처리하고, 없는 요청은 Python(Starlette) 처럼 답한다:
// redirect_slashes=False 라 끝 슬래시가 달라도 307 이 아니라 404. 경로는 맞고 메서드가 다르면 405 와 Allow 헤더(경로가 맞는
// 첫 라우트의 메서드). FastAPI 는 GET 라우트에 HEAD 를 붙이지 않는다 (ServeMux 는 붙인다): HEAD 도 405.
type registry struct {
	mux    *http.ServeMux
	routes []registered
}

type registered struct {
	methods []string
	pattern []string // "/" 로 나눈 경로, "{이름}" 은 아무 한 마디
}

func newRegistry() *registry { return &registry{mux: http.NewServeMux()} }

// patternKey 는 맞은 라우트 패턴을 적을 *string 이다 (withMetrics 가 넣는다).
type patternKey struct{}

func (rg *registry) handle(methods []string, path string, h http.HandlerFunc) {
	pattern := path
	if strings.HasSuffix(path, "/") {
		pattern += "{$}" // ServeMux 는 끝이 / 인 패턴을 그 아래 모든 경로로 받는다. Starlette 는 그 경로만
	}
	for _, m := range methods {
		rg.mux.HandleFunc(m+" "+pattern, h)
	}
	rg.routes = append(rg.routes, registered{methods: methods, pattern: strings.Split(path, "/")})
}

func (p registered) matches(path []string) bool {
	if len(p.pattern) != len(path) {
		return false
	}
	for i, seg := range p.pattern {
		if strings.HasPrefix(seg, "{") {
			if path[i] == "" {
				return false
			}
		} else if seg != path[i] {
			return false
		}
	}
	return true
}

func (rg *registry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodHead {
		if _, pattern := rg.mux.Handler(r); pattern != "" {
			if p, ok := r.Context().Value(patternKey{}).(*string); ok {
				*p = pattern[strings.IndexByte(pattern, ' ')+1:]
			}
			rg.mux.ServeHTTP(w, r)
			return
		}
	}
	path := strings.Split(r.URL.Path, "/")
	for _, p := range rg.routes {
		if p.matches(path) {
			w.Header().Set("Allow", strings.Join(p.methods, ", "))
			httpapi.Detail(w, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}
	}
	httpapi.Detail(w, http.StatusNotFound, "Not Found")
}

// hookWriter 는 응답 헤더를 쓰기 직전에 hook 을 부른다 (Starlette 미들웨어가 응답 시작 메시지를 고치는 자리).
type hookWriter struct {
	http.ResponseWriter
	hook   func(status int)
	status int
	wrote  bool
}

func (w *hookWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.wrote, w.status = true, status
	if w.hook != nil {
		w.hook(status)
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *hookWriter) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *hookWriter) Flush() {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *hookWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func hooked(w http.ResponseWriter, hook func(int)) *hookWriter {
	return &hookWriter{ResponseWriter: w, hook: hook, status: http.StatusOK}
}

// readBody 는 프록시할 본문이다. 재시도할 때 다시 보내려고 메모리에 둔다 (lb 는 100MB 까지 받는다).
func readBody(r *http.Request) ([]byte, error) {
	if r.Body == nil {
		return nil, nil
	}
	return io.ReadAll(io.LimitReader(r.Body, 101<<20))
}

func isPublic(path string) bool { return publicPaths[path] }

// publicPaths 는 인증 없이 여는 경로다 (Python _PUBLIC_PATHS). /docs·/redoc·/openapi.json 은 Go 판에서 내지 않아 404.
var publicPaths = map[string]bool{
	"/health": true, "/api/v1/auth/providers": true, "/api/v1/auth/google/login": true, "/api/v1/auth/google/callback": true,
	"/api/v1/auth/saml/login": true, "/api/v1/auth/saml/acs": true, "/api/v1/auth/saml/metadata": true, "/api/v1/auth/login": true,
	"/api/v1/auth/otp/validate": true, "/api/v1/auth/otp/setup": true, "/api/v1/auth/otp/verify": true,
	"/api/v1/auth/token/refresh": true, "/.well-known/openid-configuration": true, "/.well-known/jwks.json": true,
	"/api/.well-known/openid-configuration": true, "/api/.well-known/jwks.json": true, "/api/v1/webhooks/github": true,
	"/docs": true, "/redoc": true, "/openapi.json": true, "/.well-known/terraform.json": true, "/api/v1/auth/cli/authorize": true,
	"/api/v1/auth/cli/token": true, "/app/settings/tokens": true,
}

// allowedBeforePasswordChange 는 임시 비밀번호 상태에서도 쓸 수 있는 경로다.
var allowedBeforePasswordChange = map[string]bool{
	"/api/v1/auth/change-password": true, "/api/v1/auth/me": true, "/api/v1/auth/logout": true,
}

func now() time.Time { return time.Now() }

func joinComma(list []string) string { return strings.Join(list, ",") }
