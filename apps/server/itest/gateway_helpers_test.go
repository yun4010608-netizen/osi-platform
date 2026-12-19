//go:build integration

package itest

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// gateway 시험의 도우미 (parity/test_gateway.py·test_gateway_tfc.py 를 옮긴 것). gateway 의 모든 백엔드는 가짜 백엔드
// (OSI_ITEST_BACKEND, 아직 Python parity/fake_backend.py)라 응답 본문은 "백엔드가 받은 요청"이다.

// gwAllow 는 판정 모두 허용이다 (parity 의 _reset·tfc ALLOW).
var gwAllow = gwKV("allow", true, "reason", "granted", "effective_permissions", []any{"read", "plan", "apply", "admin"})

// gwViewHeaders 는 비교할 응답 헤더다 (parity 의 HEADERS).
var gwViewHeaders = []string{"content-type", "x-backend", "allow", "location", "retry-after", "x-ratelimit-limit",
	"content-security-policy", "x-content-type-options", "x-frame-options", "referrer-policy", "x-xss-protection",
	"access-control-allow-origin", "access-control-allow-credentials", "access-control-allow-methods",
	"access-control-allow-headers", "access-control-max-age", "vary", "cache-control", "x-accel-buffering", "tfp-api-version"}

// gwClient 는 리다이렉트를 따라가지 않는다 (httpx 기본). 백엔드 시간 초과 시험(가짜 백엔드가 12초 잔다)이 있어 60초.
var gwClient = &http.Client{Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
	return http.ErrUseLastResponse
}}

// ── 요청 ──

// gwReq 는 httpx 요청 인자(json=·content=·headers=)다.
type gwReq struct {
	body   *string
	ctype  string
	header http.Header
}

type gwOpt func(*gwReq)

// gwJSON 은 httpx 의 json= 이다: Python json.dumps 바이트 (", "·": ", ASCII 밖은 \uXXXX, 키 순서는 pyjson.Object 대로).
func gwJSON(v any) gwOpt {
	return func(r *gwReq) {
		s := pyjson.Dumps(v)
		r.body, r.ctype = &s, "application/json"
	}
}

// gwContent 는 httpx 의 content= 다 (그대로 보낸다).
func gwContent(s string) gwOpt { return func(r *gwReq) { r.body = &s } }

// gwHeader 는 헤더를 이름·값 번갈아 받는다. Host 는 연결 주소와 따로 보낸다.
func gwHeader(kv ...string) gwOpt {
	return func(r *gwReq) {
		for i := 0; i+1 < len(kv); i += 2 {
			r.header.Set(kv[i], kv[i+1])
		}
	}
}

func gwAuth(token string) gwOpt { return gwHeader("Authorization", "Bearer "+token) }

type gwResp struct {
	status int
	header http.Header
	body   []byte
}

// gwSend 는 요청 하나를 httpx 처럼 보낸다 (Accept: */*, 직접 준 Content-Type 이 json= 보다 앞선다).
func gwSend(t *testing.T, baseURL, method, path string, opts ...gwOpt) gwResp {
	t.Helper()
	rq := gwReq{header: http.Header{}}
	for _, o := range opts {
		o(&rq)
	}
	var body io.Reader
	if rq.body != nil {
		body = strings.NewReader(*rq.body)
	}
	req, err := http.NewRequest(method, baseURL+path, body)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "*/*")
	if rq.ctype != "" && rq.header.Get("Content-Type") == "" {
		req.Header.Set("Content-Type", rq.ctype)
	}
	for k, vs := range rq.header {
		if k == "Host" {
			req.Host = vs[0]
			continue
		}
		req.Header[k] = vs
	}
	resp, err := gwClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return gwResp{status: resp.StatusCode, header: resp.Header, body: raw}
}

// gwDecoded 는 응답 본문 JSON 이다 (키 순서를 지킨다).
func gwDecoded(t *testing.T, r gwResp) any {
	t.Helper()
	v, err := pyjson.Loads(r.body)
	if err != nil {
		t.Fatalf("JSON 이 아니다 (%d): %s", r.status, r.body)
	}
	return v
}

// gwView 는 parity 의 view(): [상태, 본문, 주요 헤더, Set-Cookie 줄 수]. 본문은 Content-Type 과 상관없이 JSON 으로 읽히면
// JSON (httpx r.json(): UTF-8 BOM 은 건너뛰고, UTF-8 이 아니면 실패), 아니면 문자열. allow 는 정렬한다 (Starlette 는 순서가 없다).
func gwView(r gwResp) []any {
	var body any = string(r.body)
	if raw := bytes.TrimPrefix(r.body, []byte("\ufeff")); utf8.Valid(raw) {
		if v, err := pyjson.Loads(raw); err == nil {
			body = v
		}
	}
	headers := pyjson.Object{}
	for _, k := range gwViewHeaders {
		vs := r.header.Values(k)
		if len(vs) == 0 {
			continue
		}
		v := strings.Join(vs, ", ")
		if k == "allow" {
			parts := strings.Split(v, ", ")
			sort.Strings(parts)
			v = strings.Join(parts, ", ")
		}
		headers = append(headers, pyjson.Field{Key: k, Value: v})
	}
	return []any{r.status, body, headers, len(r.header.Values("Set-Cookie"))}
}

// ── JSON 값 ──

func gwKV(pairs ...any) pyjson.Object { return pyjson.KV(pairs...) }

// gwWith 는 Python {**o, k: v} 다: 있는 키는 그 자리에서 바꾸고 없는 키는 뒤에 붙인다 (o 는 그대로).
func gwWith(o pyjson.Object, pairs ...any) pyjson.Object {
	out := append(pyjson.Object{}, o...)
	for _, f := range pyjson.KV(pairs...) {
		found := false
		for i := range out {
			if out[i].Key == f.Key {
				out[i].Value, found = f.Value, true
			}
		}
		if !found {
			out = append(out, f)
		}
	}
	return out
}

// gwPop 은 Python dict.pop 이다: 키를 뺀 객체와 그 값 (없으면 ok=false).
func gwPop(o pyjson.Object, key string) (pyjson.Object, any, bool) {
	out := pyjson.Object{}
	var val any
	ok := false
	for _, f := range o {
		if f.Key == key {
			val, ok = f.Value, true
			continue
		}
		out = append(out, f)
	}
	return out, val, ok
}

// gwGet 은 JSON 값에서 키를 따라간 값이다 (없으면 nil).
func gwGet(v any, keys ...string) any {
	for _, k := range keys {
		switch x := v.(type) {
		case pyjson.Object:
			v = nil
			for _, f := range x {
				if f.Key == k {
					v = f.Value
				}
			}
		case map[string]any:
			v = x[k]
		default:
			return nil
		}
	}
	return v
}

func gwLoads(s string) any {
	v, err := pyjson.Loads([]byte(s))
	if err != nil {
		panic(err)
	}
	return v
}

// gwStrings 는 JSON 값의 문자열마다 f 를 적용한다 (객체 키는 그대로).
func gwStrings(v any, f func(string) string) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := make(pyjson.Object, len(x))
		for i, fd := range x {
			out[i] = pyjson.Field{Key: fd.Key, Value: gwStrings(fd.Value, f)}
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for k, val := range x {
			out[k] = gwStrings(val, f)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = gwStrings(e, f)
		}
		return out
	case string:
		return f(x)
	}
	return v
}

// gwScrubs 는 parity 의 SCRUB: 실행마다 다른 토큰·무작위 이름 (기대값을 기록할 때 Python 판도 같은 자리표시로 바꿨다).
var gwScrubs = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`eyJ[A-Za-z0-9_-]*\.[A-Za-z0-9_-]*\.[A-Za-z0-9_-]*`), "<jwt>"},
	{regexp.MustCompile(`osi-[a-z]+-[0-9a-f]{32}`), "<api-token>"},
	{regexp.MustCompile(`(^|[^0-9A-Za-z_]|%3A)u-[0-9a-f]{8}\b`), "${1}u-<tag>"}, // URL 인코딩된 값(cli%3Au-…) 안도
	{regexp.MustCompile(`\bbot-[0-9a-f]{6}\b`), "bot-<tag>"},
}

// gwScrub 은 parity 의 scrub(): 정규식을 차례로, 그다음 시험이 만든 무작위 이름(tags)을 <tag> 로.
func gwScrub(v any, tags []string) any {
	return gwStrings(v, func(s string) string {
		for _, r := range gwScrubs {
			s = r.re.ReplaceAllString(s, r.repl)
		}
		for _, tag := range tags {
			s = strings.ReplaceAll(s, tag, "<tag>")
		}
		return s
	})
}

// ── 기대값 ──

// gwGolden 은 got 이 Python 판 기대값 testdata/golden/<name>.json (매개변수 시험이면 그 안의 key) 과 같은지 본다.
// 다르면 다른 곳만 보인다 (parity 의 diff).
func gwGolden(t *testing.T, name, key string, got any) {
	t.Helper()
	raw, err := os.ReadFile("testdata/golden/" + name + ".json")
	if err != nil {
		t.Fatalf("기대값 %s 가 없다 (PARITY_RECORD 로 Python 판에서 기록한다): %v", name, err)
	}
	var want any
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if key != "" {
		w, ok := want.(map[string]any)[key]
		if !ok {
			t.Fatalf("기대값 %s 에 %q 가 없다", name, key)
		}
		want = w
	}
	if g := plain(t, got); !reflect.DeepEqual(want, g) {
		lines := gwDiff(want, g, "")
		if len(lines) > 40 {
			lines = append(lines[:40], fmt.Sprintf("… %d 곳 더", len(lines)-40))
		}
		t.Errorf("%s[%s] 이 Python 판과 다르다\n%s", name, key, strings.Join(lines, "\n"))
	}
}

// gwDiff 는 parity 의 diff(): 두 값의 다른 곳만.
func gwDiff(a, b any, at string) []string {
	am, aok := a.(map[string]any)
	bm, bok := b.(map[string]any)
	if aok && bok {
		keys := map[string]bool{}
		for k := range am {
			keys[k] = true
		}
		for k := range bm {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		var out []string
		for _, k := range sorted {
			av, ok := am[k]
			if !ok {
				av = "<없음>"
			}
			bv, ok := bm[k]
			if !ok {
				bv = "<없음>"
			}
			out = append(out, gwDiff(av, bv, at+"."+k)...)
		}
		return out
	}
	al, aok := a.([]any)
	bl, bok := b.([]any)
	if aok && bok && len(al) == len(bl) {
		var out []string
		for i := range al {
			out = append(out, gwDiff(al[i], bl[i], fmt.Sprintf("%s[%d]", at, i))...)
		}
		return out
	}
	if reflect.DeepEqual(a, b) {
		return nil
	}
	ar, _ := json.Marshal(a)
	br, _ := json.Marshal(b)
	return []string{fmt.Sprintf("%s: Python=%s Go=%s", at, ar, br)}
}

// gwCase 는 시험 하나가 본 결과다 (parity 의 _seen·_tags). check 로 Python 판 기대값과 견준다.
type gwCase struct {
	t     *testing.T
	seen  []any
	tags  []string
	authz any // tfc 의 판정 (nil 이면 gwAllow)
}

// gwStart 는 parity 의 _reset: 가짜 백엔드의 기록·정해 둔 응답을 지우고 판정을 모두 허용으로.
func gwStart(t *testing.T) *gwCase {
	t.Helper()
	gwBackend(t, "/test/reset", pyjson.Object{})
	gwBackend(t, "/test/authz", gwAllow)
	return &gwCase{t: t}
}

// same 은 parity test_gateway 의 same(): 보내고 view 를 모은다.
func (c *gwCase) same(baseURL, method, path string, opts ...gwOpt) []any {
	c.t.Helper()
	v := gwView(gwSend(c.t, baseURL, method, path, opts...))
	c.seen = append(c.seen, v)
	return v
}

// tfc 는 parity test_gateway_tfc 의 same(): run() 의 [view, 백엔드가 받은 요청] 을 모으고 응답을 돌려준다.
func (c *gwCase) tfc(baseURL, method, path string, programs []pyjson.Object, opts ...gwOpt) gwResp {
	c.t.Helper()
	authz := c.authz
	if authz == nil {
		authz = gwAllow
	}
	v, r := gwTfcRun(c.t, baseURL, authz, method, path, programs, opts...)
	c.seen = append(c.seen, v)
	return r
}

// check 는 모은 결과를 Python 판 기대값 name (매개변수 시험이면 그 안의 key) 과 견준다.
func (c *gwCase) check(name, key string) {
	c.t.Helper()
	seen := c.seen
	if seen == nil {
		seen = []any{}
	}
	gwGolden(c.t, name, key, gwScrub(seen, c.tags))
}

// ── 가짜 백엔드 ──

// gwBackend 는 parity 의 backend(): payload 가 있으면 POST (JSON), 없으면 GET.
func gwBackend(t *testing.T, path string, payload any) any {
	t.Helper()
	method, opts := "GET", []gwOpt(nil)
	if payload != nil {
		method, opts = "POST", []gwOpt{gwJSON(payload)}
	}
	r := gwSend(t, base(t, "backend"), method, path, opts...)
	v, err := pyjson.Loads(r.body)
	if err != nil {
		t.Fatalf("가짜 백엔드 %s %s: %d %s", method, path, r.status, r.body)
	}
	return v
}

// gwP 는 parity tfc 의 P(): 가짜 백엔드가 그 요청에 낼 응답. more 는 "raw", 원문 · "mode", "drop"|"sleep".
func gwP(method, path string, status int, body any, more ...any) pyjson.Object {
	return append(gwKV("method", method, "path", path, "status", status, "json", body), gwKV(more...)...)
}

var gwTfcNorms = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`ts=\d+&sig=[0-9a-f]{32}`), "ts=<ts>&sig=<sig>"},
	{regexp.MustCompile(`/log/\d+-[0-9a-f]{32}`), "/log/<sig>"},
	{regexp.MustCompile(`cv-[0-9a-f]{20}`), "cv-<id>"},
	{regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?\+00:00`), "<now>"},
}

// gwTfcNorm 은 parity tfc 의 norm(): 서명 URL·설정 버전 id·지금 시각을 자리표시로.
func gwTfcNorm(v any) any {
	return gwStrings(v, func(s string) string {
		for _, r := range gwTfcNorms {
			s = r.re.ReplaceAllLiteralString(s, r.repl)
		}
		return s
	})
}

// gwTfcRun 은 parity tfc 의 run(): 가짜 백엔드를 비우고 판정·응답을 정한 뒤 Host: gateway.example 로 보낸다 (두 판의 URL 이
// 같도록, 점이 있어 https). 돌려주는 값은 정규화한 [view, 백엔드가 받은 요청] 과 응답.
func gwTfcRun(t *testing.T, baseURL string, authz any, method, path string, programs []pyjson.Object, opts ...gwOpt) ([]any, gwResp) {
	t.Helper()
	gwBackend(t, "/test/reset", pyjson.Object{})
	gwBackend(t, "/test/authz", authz)
	drop := false
	for _, p := range programs {
		gwBackend(t, "/test/program", p)
		drop = drop || gwGet(p, "mode") == "drop"
	}
	r := gwSend(t, baseURL, method, path, append([]gwOpt{gwHeader("Host", "gateway.example")}, opts...)...)
	requests := gwTfcNorm(gwBackend(t, "/test/requests", nil))
	if list, ok := requests.([]any); ok && drop {
		// 재사용하던 연결이 응답 없이 끊기면 Go Transport 는 멱등 요청을 한 번 더 보낸다 (Python 은 호출마다 새 연결)
		kept := []any{}
		for i, x := range list {
			if i == 0 || !reflect.DeepEqual(x, list[i-1]) || gwGet(x, "method") != "GET" {
				kept = append(kept, x)
			}
		}
		requests = kept
	}
	return []any{gwTfcNorm(gwView(r)), requests}, r
}

// ── 토큰 ──

// gwSecret 은 gateway 가 검사하는 JWT 비밀값이다 (run.sh 의 AUTH_JWT_SECRET).
func gwSecret(t *testing.T) string {
	t.Helper()
	for _, k := range []string{"OSI_ITEST_AUTH_JWT_SECRET", "AUTH_JWT_SECRET"} {
		if s := os.Getenv(k); s != "" {
			return s
		}
	}
	t.Skip("OSI_ITEST_AUTH_JWT_SECRET 이 없다 (itest/run.sh 가 준다)")
	return ""
}

// gwUser 는 parity 의 token() 인자다. 빈 값은 token() 기본값: Roles 가 nil 이면 administrator (빈 목록은 역할 없음),
// admin@example.com, admin. Extra 는 마지막에 덮어쓴다 (type·exp·tv·jti 와 빈 이메일처럼 기본값이 아닌 빈 값).
type gwUser struct {
	Roles             []string
	Email, Username   string
	Teams, AdminTeams []string
	Extra             map[string]any
}

func gwOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func gwList(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func (u gwUser) token(t *testing.T) string {
	t.Helper()
	roles := u.Roles
	if roles == nil {
		roles = []string{"administrator"}
	}
	email, username := gwOr(u.Email, "admin@example.com"), gwOr(u.Username, "admin")
	now := time.Now().Unix()
	claims := jwt.MapClaims{"sub": email, "email": email, "name": username, "roles": roles, "teams": gwList(u.Teams),
		"admin_teams": gwList(u.AdminTeams), "provider": "local", "type": "access", "jti": uuid4(), "iat": now,
		"exp": now + 3600, "username": username}
	for k, v := range u.Extra {
		claims[k] = v
	}
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(gwSecret(t)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// gwFresh 는 parity tfc 의 user(): 역할 기본 operator, 이메일·이름은 부를 때마다 새로 (u-<무작위>, 요청 제한·판정 캐시가
// 섞이지 않게).
func gwFresh(t *testing.T, u gwUser) string {
	t.Helper()
	tag := randHex(8)
	if u.Roles == nil {
		u.Roles = []string{"operator"}
	}
	u.Email, u.Username = gwOr(u.Email, "u-"+tag+"@example.com"), gwOr(u.Username, "u-"+tag)
	return u.token(t)
}

// gwRegister 는 가짜 백엔드의 API 토큰 검증(/internal/token/verify)에 osi-<name>-<무작위> 를 넣는다.
func gwRegister(t *testing.T, name string, subject pyjson.Object) string {
	t.Helper()
	tok := "osi-" + name + "-" + randHex(32)
	h := sha256.Sum256([]byte(tok))
	gwBackend(t, "/test/tokens", gwKV(hex.EncodeToString(h[:]), subject))
	return tok
}

// gwAPIToken 은 parity tfc 의 api_token(): operator 봇의 범위 제한 토큰.
func gwAPIToken(t *testing.T, scopeType string, resources ...string) string {
	t.Helper()
	tok := "osi-tfc-" + randHex(32)
	h := sha256.Sum256([]byte(tok))
	gwBackend(t, "/test/tokens", gwKV(hex.EncodeToString(h[:]), gwKV("username", "bot", "email", "bot-"+tok[len(tok)-6:]+"@example.com",
		"name", "Bot", "roles", []string{"operator"}, "teams", []string{}, "admin_teams", []string{}, "scope_type", scopeType,
		"scope_resources", gwList(resources))))
	return tok
}

// gwSigned 는 parity tfc 의 signed(): gateway 가 내는 서명 URL 의 만료 시각과 서명.
func gwSigned(t *testing.T, purpose, resource string, seconds int64) (int64, string) {
	t.Helper()
	expires := time.Now().Unix() + seconds
	mac := hmac.New(sha256.New, []byte("osi-signed-url\n"+gwSecret(t)))
	fmt.Fprintf(mac, "%s\n%s\n%d", purpose, resource, expires)
	return expires, hex.EncodeToString(mac.Sum(nil))[:32]
}

func gwRedis(t *testing.T) *redis.Client {
	t.Helper()
	opt, err := redis.ParseURL(base(t, "redis"))
	if err != nil {
		t.Fatal(err)
	}
	rd := redis.NewClient(opt)
	t.Cleanup(func() { rd.Close() })
	return rd
}

var gwCtx = context.Background()
