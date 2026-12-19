//go:build integration

package itest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pquerna/otp/totp"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"osi/internal/pyjson"
)

// auth 서비스 시험들이 같이 쓰는 것 (parity/test_auth.py 의 _seed·Normalizer·_cookies, test_auth_external.py 의 _location·_record).

const (
	authPassword    = "parity-password-1"
	authNewPassword = "parity-password-2"
)

var (
	authTime      = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{1,6})?(Z|[+-]\d\d:\d\d)?$`)
	authUUID      = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	authKeyID     = regexp.MustCompile(`key_\d{8}_[0-9a-f]{8}`)
	authOTPSecret = regexp.MustCompile(`\b[A-Z2-7]{32}\b`)
)

func authExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

// authCount 는 SELECT COUNT(*) 한 칸이다.
func authCount(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// authClearSettings 는 두 판이 같이 쓰던 인증 설정 행을 지운다 (시나리오마다 기본값에서 시작한다).
func authClearSettings(t *testing.T, db *sql.DB) {
	t.Helper()
	authExec(t, db, "DELETE FROM auth_settings WHERE id = 'global'")
}

var (
	authHashOnce sync.Once
	authHashed   string
)

// authPasswordHash 는 PASSWORD 의 bcrypt 해시다 (Python hash_password 와 같은 12 라운드, 사용자마다 다시 만들 필요는 없다).
func authPasswordHash(t *testing.T) string {
	t.Helper()
	authHashOnce.Do(func() {
		h, err := bcrypt.GenerateFromPassword([]byte(authPassword), 12)
		if err == nil {
			authHashed = string(h)
		}
	})
	if authHashed == "" {
		t.Fatal("bcrypt 해시를 만들지 못했다")
	}
	return authHashed
}

// authRandomBase32 는 pyotp.random_base32() 다 (32자).
func authRandomBase32() string {
	b := make([]byte, 20)
	rand.Read(b)
	return base32.StdEncoding.EncodeToString(b)
}

// authTOTP 는 pyotp.TOTP(secret).now() 다.
func authTOTP(t *testing.T, secret string) string {
	t.Helper()
	code, err := totp.GenerateCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return code
}

// authSeed 는 parity 의 _seed 다: 판마다 쓸 사용자·팀·API 토큰을 넣고 id·OTP 비밀값·토큰 해시를 돌려준다.
func authSeed(t *testing.T, db *sql.DB, tag string) map[string]string {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Microsecond)
	out := map[string]string{"bob_secret": authRandomBase32()}
	users := []struct {
		name, role   string
		active       int
		must         any
		otpOn, otpOK int
		secret       any
	}{
		{"alice", "operator", 1, 0, 0, 0, nil},
		{"bob", "viewer", 1, 0, 1, 1, out["bob_secret"]},
		{"carol", "viewer", 1, 0, 1, 0, nil},
		{"dave", "viewer", 0, 0, 0, 0, nil},
		{"eve", "viewer", 1, 1, 0, 0, nil},
		{"nullie", "viewer", 1, nil, 0, 0, nil}, // must_change_password NULL: Python 은 null 을 그대로 낸다
	}
	for _, u := range users {
		id := uuid4()
		out[u.name] = id
		authExec(t, db, "INSERT INTO auth_users (id, username, email, name, password_hash, role, must_change_password, auth_provider,"+
			" is_active, created_at, otp_enabled, otp_verified, otp_secret, otp_failed_attempts)"+
			" VALUES (?, ?, ?, ?, ?, ?, ?, 'local', ?, ?, ?, ?, ?, 0)",
			id, u.name+"-"+tag, u.name+"-"+tag+"@example.com", u.name+" "+tag, authPasswordHash(t), u.role, u.must, u.active, now,
			u.otpOn, u.otpOK, u.secret)
	}
	// 팀은 기본 키 순서로 읽힌다: 판마다 순서가 같게 정렬해 둔다
	teams := []string{uuid4(), uuid4()}
	sort.Strings(teams)
	out["team1"], out["team2"] = teams[0], teams[1]
	// 옛 평면 목록과 새 형식을 섞는다 (Python json.dumps 형식 그대로)
	members1 := pyjson.Dumps([]any{"alice-" + tag, pyjson.KV("username", "bob-"+tag, "team_role", "admin")})
	members2 := pyjson.Dumps([]any{pyjson.KV("username", "alice-"+tag+"@example.com", "team_role", "admin")})
	for _, team := range [][3]string{{out["team1"], "team1-" + tag, members1}, {out["team2"], "team2-" + tag, members2}} {
		authExec(t, db, "INSERT INTO auth_teams (id, name, description, members, created_at) VALUES (?, ?, '', ?, ?)",
			team[0], team[1], team[2], now)
	}
	day := 24 * time.Hour
	for _, tok := range []struct {
		kind, scope string
		resources   []any
		expires     time.Time
		active      int
	}{
		{"org", "organization", []any{"org-1"}, now.Add(day), 1},
		{"team", "team", []any{out["team2"], "team-x"}, now.Add(day), 1},
		{"expired", "organization", []any{}, now.Add(-time.Minute), 1},
		{"revoked", "organization", []any{}, now.Add(day), 0},
	} {
		sum := sha256.Sum256([]byte(tag + "-" + tok.kind))
		hash := hex.EncodeToString(sum[:])
		out["token_"+tok.kind] = hash
		authExec(t, db, "INSERT INTO api_tokens (id, user_id, description, token_hash, scope_type, scope_resources, created_at,"+
			" expires_at, is_active) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			uuid4(), out["alice"], tok.kind, hash, tok.scope, pyjson.Dumps(tok.resources), now, tok.expires, tok.active)
	}
	return out
}

// authJWT 는 parity 의 _jwt 다: JWT 꼴이면 header·claims (키 순서를 지킨 JSON).
func authJWT(s string) (header, claims any, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 || !strings.HasPrefix(s, "eyJ") {
		return nil, nil, false
	}
	var vals [2]any
	for i, p := range parts[:2] {
		raw, err := base64.URLEncoding.DecodeString(p + strings.Repeat("=", (4-len(p)%4)%4))
		if err != nil {
			return nil, nil, false
		}
		v, err := pyjson.Loads(raw)
		if err != nil {
			return nil, nil, false
		}
		vals[i] = v
	}
	return vals[0], vals[1], true
}

// authClaim 은 JWT claims 의 한 값이다 (없으면 nil).
func authClaim(t *testing.T, token, key string) any {
	t.Helper()
	_, claims, ok := authJWT(token)
	if !ok {
		t.Fatalf("JWT 가 아니다: %q", token)
	}
	o, _ := claims.(pyjson.Object)
	for _, f := range o {
		if f.Key == key {
			return f.Value
		}
	}
	return nil
}

// authNorm 은 parity 의 Normalizer 다: 토큰(JWT 는 header·claims 로 풀어 iat·exp·jti 만), uuid·키 id(처음 본 순서로 <idN>·<keyN>,
// 번호는 둘이 같이 센다), 시각, OTP 비밀값, 판 이름을 자리표시로. 키도 바꾼다. 응답의 키 순서대로 본다 (pyjson.Object).
type authNorm struct {
	tag string
	ids map[string]string
}

func authNewNorm(tag string) *authNorm { return &authNorm{tag: tag, ids: map[string]string{}} }

func (n *authNorm) id(v, kind string) string {
	if p, ok := n.ids[v]; ok {
		return p
	}
	p := "<" + kind + strconv.Itoa(len(n.ids)+1) + ">"
	n.ids[v] = p
	return p
}

func (n *authNorm) norm(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			k, _ := n.str(f.Key).(string) // 키가 JWT 인 일은 없다 (Python 에서도 dict 키가 될 수 없다)
			out = append(out, pyjson.Field{Key: k, Value: n.norm(f.Value)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = n.norm(e)
		}
		return out
	case string:
		return n.str(x)
	}
	return v
}

func (n *authNorm) str(s string) any {
	if header, claims, ok := authJWT(s); ok {
		obj, _ := claims.(pyjson.Object) // claims 가 객체가 아니면 Python 은 dict() 에서 실패한다
		c := append(pyjson.Object{}, obj...)
		iat, exp := -1, -1
		for i, f := range c {
			switch f.Key {
			case "iat":
				iat = i
			case "exp":
				exp = i
			case "jti":
				c[i].Value = "<jti>"
			}
		}
		if iat >= 0 && exp >= 0 {
			c[exp].Value = "<iat+" + authDelta(c[exp].Value, c[iat].Value) + ">"
			c[iat].Value = "<iat>"
		}
		return pyjson.Object{{Key: "<jwt>", Value: n.norm(pyjson.Object{{Key: "header", Value: header}, {Key: "claims", Value: c}})}}
	}
	if authTime.MatchString(s) {
		return "<time>"
	}
	s = authUUID.ReplaceAllStringFunc(s, func(m string) string { return n.id(m, "id") })
	s = authKeyID.ReplaceAllStringFunc(s, func(m string) string { return n.id(m, "key") })
	s = authOTPSecret.ReplaceAllString(s, "<otp-secret>")
	return strings.ReplaceAll(s, n.tag, "<tag>")
}

// authDelta 는 Python 의 exp - iat 를 str 로 쓴 것이다 (정수끼리면 정수, 아니면 float repr).
func authDelta(exp, iat any) string {
	e, eok := exp.(pyjson.Int)
	i, iok := iat.(pyjson.Int)
	if eok && iok {
		a, _ := strconv.ParseInt(string(e), 10, 64)
		b, _ := strconv.ParseInt(string(i), 10, 64)
		return strconv.FormatInt(a-b, 10)
	}
	num := func(v any) float64 {
		switch x := v.(type) {
		case pyjson.Int:
			f, _ := strconv.ParseFloat(string(x), 64)
			return f
		case float64:
			return x
		}
		return 0
	}
	return pyjson.Float(num(exp) - num(iat))
}

// authCookies 는 parity 의 _cookies 다: Set-Cookie 마다 이름, 값의 꼴, 속성(소문자). 이름순.
func authCookies(h http.Header) []any {
	type cookie struct {
		name string
		obj  pyjson.Object
	}
	var list []cookie
	for _, raw := range h.Values("Set-Cookie") {
		parts := strings.Split(raw, ";")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		name, value, _ := strings.Cut(parts[0], "=")
		flags := map[string]string{}
		for _, a := range parts[1:] {
			k, v, _ := strings.Cut(a, "=")
			flags[strings.ToLower(k)] = strings.ToLower(v)
		}
		kind := "<random>"
		if value == "" || value == `""` {
			kind = "<empty>"
		} else if _, _, ok := authJWT(value); ok {
			kind = "<jwt>"
		}
		get := func(k string) any {
			if v, ok := flags[k]; ok {
				return v
			}
			return nil
		}
		_, httponly := flags["httponly"]
		_, secure := flags["secure"]
		list = append(list, cookie{name, pyjson.KV("name", name, "value", kind, "httponly", httponly, "secure", secure,
			"samesite", get("samesite"), "path", get("path"), "deleted", flags["max-age"] == "0")})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].name < list[j].name })
	out := []any{}
	for _, c := range list {
		out = append(out, c.obj)
	}
	return out
}

// authCookieValue 는 parity 의 _cookie_value 다 (Set-Cookie 의 값 그대로).
func authCookieValue(t *testing.T, h http.Header, name string) string {
	t.Helper()
	for _, raw := range h.Values("Set-Cookie") {
		k, v, _ := strings.Cut(strings.Split(raw, ";")[0], "=")
		if k == name {
			return v
		}
	}
	t.Fatalf("쿠키 %s 이 없다: %v", name, h.Values("Set-Cookie"))
	return ""
}

// authJar 는 httpx 의 r.cookies 다: 지우는(Max-Age=0) 쿠키를 뺀 이름→값.
func authJar(h http.Header) map[string]string {
	out := map[string]string{}
	for _, c := range (&http.Response{Header: h}).Cookies() {
		if c.MaxAge >= 0 {
			out[c.Name] = c.Value
		}
	}
	return out
}

// authCookieHeader 는 parity 의 _cookie_header 다 (빈 dict 면 빈 Cookie 헤더).
func authCookieHeader(cookies map[string]string) string {
	names := make([]string, 0, len(cookies))
	for k := range cookies {
		names = append(names, k)
	}
	sort.Strings(names)
	pairs := make([]string, len(names))
	for i, k := range names {
		pairs[i] = k + "=" + cookies[k]
	}
	return strings.Join(pairs, "; ")
}

func authBearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

// authMerge 는 헤더 dict 를 합친다 ({**a, **b}).
func authMerge(hs ...map[string]string) map[string]string {
	out := map[string]string{}
	for _, h := range hs {
		for k, v := range h {
			out[k] = v
		}
	}
	return out
}

// authReq 는 JSON 본문(nil 이면 본문 없음)과 헤더가 있는 요청이다.
func authReq(method, path string, body any, headers map[string]string) request {
	rq := request{Method: method, Path: path, Headers: headers}
	if body != nil {
		rq.JSON, rq.HasJSON = body, true
	}
	return rq
}

// authFormReq 는 httpx 의 data= 요청이다 (폼 인코딩, 키 순서대로).
func authFormReq(path string, form pyjson.Object, headers map[string]string) request {
	pairs := make([]string, len(form))
	for i, f := range form {
		pairs[i] = url.QueryEscape(f.Key) + "=" + url.QueryEscape(f.Value.(string))
	}
	return request{Method: "POST", Path: path, Content: strings.Join(pairs, "&"),
		Headers: authMerge(map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, headers)}
}

// authSplit 은 urlsplit 의 scheme://netloc/path 와 query 다.
func authSplit(raw string) (string, string) {
	rest, scheme := raw, ""
	if i := strings.Index(rest, ":"); i > 0 && authSchemeOK(rest[:i]) {
		scheme, rest = strings.ToLower(rest[:i]), rest[i+1:]
	}
	netloc := ""
	if strings.HasPrefix(rest, "//") {
		rest = rest[2:]
		j := strings.IndexAny(rest, "/?#")
		if j < 0 {
			j = len(rest)
		}
		netloc, rest = rest[:j], rest[j:]
	}
	if j := strings.Index(rest, "#"); j >= 0 {
		rest = rest[:j]
	}
	path, query, _ := strings.Cut(rest, "?")
	return scheme + "://" + netloc + path, query
}

func authSchemeOK(s string) bool {
	for i, r := range s {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if i == 0 && !letter || !letter && !(r >= '0' && r <= '9') && !strings.ContainsRune("+-.", r) {
			return false
		}
	}
	return true
}

// authParseQsl 은 parse_qsl 이다 (빈 값·= 없는 항목은 뺀다, 순서를 지킨다).
func authParseQsl(q string) [][2]string {
	unquote := func(s string) string {
		s = strings.ReplaceAll(s, "+", " ")
		if u, err := url.PathUnescape(s); err == nil {
			return u
		}
		return s
	}
	var out [][2]string
	for _, part := range strings.Split(q, "&") {
		k, v, ok := strings.Cut(part, "=")
		if part == "" || !ok || v == "" {
			continue
		}
		out = append(out, [2]string{unquote(k), unquote(v)})
	}
	return out
}

// authQueryParam 은 dict(parse_qsl(urlsplit(location).query))[name] 이다.
func authQueryParam(t *testing.T, location, name string) string {
	t.Helper()
	_, q := authSplit(location)
	v, found := "", false
	for _, kv := range authParseQsl(q) {
		if kv[0] == name {
			v, found = kv[1], true
		}
	}
	if !found {
		t.Fatalf("%s 에 %s 가 없다", location, name)
	}
	return v
}

// authLocation 은 parity 의 _location 이다: 주소와 쿼리 (code·state 는 자리표시, 나머지 값은 정규화).
func authLocation(h http.Header, n *authNorm) any {
	if _, ok := h["Location"]; !ok {
		return nil
	}
	base, q := authSplit(strings.Join(h.Values("Location"), ", "))
	params := []any{}
	for _, kv := range authParseQsl(q) {
		var v any = "<random>"
		if kv[0] != "code" && kv[0] != "state" {
			v = n.norm(kv[1])
		}
		params = append(params, []any{kv[0], v})
	}
	return pyjson.KV("url", base, "query", params)
}

// authRecord 는 parity 의 _record 다: (note, 상태, 본문, Location, 쿠키). 정규화 순서(번호 매기기)도 같다.
func authRecord(r response, n *authNorm, note string) []any {
	body := n.norm(r.Ordered)
	location := authLocation(r.Header, n)
	return []any{note, r.Status, body, location, n.norm(authCookies(r.Header))}
}

// authSorted 는 목록을 sort_key 값으로 정렬한다 (Python sorted, 안정 정렬).
func authSorted(body any, key string) any {
	list, ok := body.([]any)
	if !ok {
		return body
	}
	list = append([]any{}, list...)
	sort.SliceStable(list, func(i, j int) bool { return getKey(list[i], key) < getKey(list[j], key) })
	return list
}

// authLogin 은 parity 의 _login 이다 (200 이어야 한다).
func authLogin(t *testing.T, authURL, username, password string) response {
	t.Helper()
	r := do(t, authURL, authReq("POST", "/api/v1/auth/login", pyjson.KV("username", username, "password", password), nil))
	if r.Status != 200 {
		t.Fatalf("로그인 %s: %d %s", username, r.Status, r.Body)
	}
	return r
}

// authRefreshHeaders 는 로그인·비밀번호 변경 응답의 쿠키로 만든 리프레시 요청 헤더다.
func authRefreshHeaders(t *testing.T, r response) map[string]string {
	t.Helper()
	refresh, csrf := authCookieValue(t, r.Header, "osi_refresh_token"), authCookieValue(t, r.Header, "osi_csrf_token")
	return map[string]string{"Cookie": "osi_refresh_token=" + refresh + "; osi_csrf_token=" + csrf, "X-CSRF-Token": csrf}
}

// authGet 은 JSON 객체의 한 값이다 (객체가 아니거나 없으면 nil: 응답이 달라도 panic 으로 시험 전체를 멈추지 않는다).
func authGet(v any, key string) any {
	m, _ := v.(map[string]any)
	return m[key]
}

func authStr(v any, key string) string {
	s, _ := authGet(v, key).(string)
	return s
}

func authList(v any, key string) []any {
	l, _ := authGet(v, key).([]any)
	return l
}

func authAccess(t *testing.T, r response) string {
	t.Helper()
	s := authStr(r.Decoded, "access_token")
	if s == "" {
		t.Fatalf("access_token 이 없다: %d %s", r.Status, r.Body)
	}
	return s
}

func authRefresh(t *testing.T, authURL string, headers map[string]string) response {
	t.Helper()
	return do(t, authURL, authReq("POST", "/api/v1/auth/token/refresh", nil, headers))
}

func authRedis(t *testing.T) *redis.Client {
	t.Helper()
	opt, err := redis.ParseURL(base(t, "redis"))
	if err != nil {
		t.Fatal(err)
	}
	rd := redis.NewClient(opt)
	t.Cleanup(func() { rd.Close() })
	return rd
}

// authRedisGet 은 키의 값이다 (없으면 "", false).
func authRedisGet(t *testing.T, rd *redis.Client, key string) (string, bool) {
	t.Helper()
	v, err := rd.Get(context.Background(), key).Result()
	if err == redis.Nil {
		return "", false
	}
	if err != nil {
		t.Fatal(err)
	}
	return v, true
}

var (
	authCertOnce sync.Once
	authCertPEM  string
)

// authCert 는 parity 의 CERT 다: 시험용 IdP 자체 서명 인증서 (PEM).
func authCert(t *testing.T) string {
	t.Helper()
	authCertOnce.Do(func() {
		key, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			return
		}
		now := time.Now()
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "parity idp"},
			Issuer: pkix.Name{CommonName: "parity idp"}, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(24 * time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			return
		}
		authCertPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	})
	if authCertPEM == "" {
		t.Fatal("시험 인증서를 만들지 못했다")
	}
	return authCertPEM
}

// authCertOut 은 기록용 바꾸기다: 실행마다 새로 만드는 인증서를 <cert> 로 (본문 그대로, JSON 문자열 안의 꼴도).
func authCertOut(v any, cert string) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			out = append(out, pyjson.Field{Key: f.Key, Value: authCertOut(f.Value, cert)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = authCertOut(e, cert)
		}
		return out
	case string:
		return strings.ReplaceAll(strings.ReplaceAll(x, cert, "<cert>"), strings.ReplaceAll(cert, "\n", `\n`), "<cert>")
	}
	return v
}

// authHTTPRequest 는 do 와 같은 요청을 만든다 (동시에 보낼 것을 미리 만들어 둔다).
func authHTTPRequest(t *testing.T, baseURL string, rq request) *http.Request {
	t.Helper()
	u := baseURL + rq.Path
	if len(rq.Params) > 0 {
		u += "?" + rq.Params.Encode()
	}
	var body io.Reader
	if rq.HasJSON {
		raw, err := json.Marshal(rq.JSON)
		if err != nil {
			t.Fatal(err)
		}
		body = bytes.NewReader(raw)
	} else if rq.Content != "" {
		body = strings.NewReader(rq.Content)
	}
	req, err := http.NewRequest(rq.Method, u, body)
	if err != nil {
		t.Fatal(err)
	}
	if rq.HasJSON {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range rq.Headers {
		req.Header.Set(k, v)
	}
	return req
}

// authParallel 은 요청들을 한꺼번에 보낸다 (고루틴에서는 t.Fatal 을 부를 수 없어 오류는 모아서 본다).
func authParallel(t *testing.T, baseURL string, rqs []request) []response {
	t.Helper()
	reqs := make([]*http.Request, len(rqs))
	for i, rq := range rqs {
		reqs[i] = authHTTPRequest(t, baseURL, rq)
	}
	out := make([]response, len(reqs))
	errs := make([]error, len(reqs))
	var wg sync.WaitGroup
	for i, req := range reqs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			resp, err := client.Do(req)
			if err != nil {
				errs[i] = err
				return
			}
			defer resp.Body.Close()
			raw, _ := io.ReadAll(resp.Body)
			out[i] = response{Status: resp.StatusCode, Header: resp.Header, Body: raw, Decoded: string(raw)}
			var v any
			if json.Unmarshal(raw, &v) == nil {
				out[i].Decoded = v
			}
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// authStatuses 는 상태 코드 목록이다 (정렬해서).
func authStatuses(rs []response) []int {
	out := make([]int, len(rs))
	for i, r := range rs {
		out[i] = r.Status
	}
	sort.Ints(out)
	return out
}
