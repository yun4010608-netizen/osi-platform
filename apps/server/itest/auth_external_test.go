//go:build integration

package itest

import (
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"net/url"
	"sort"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// auth 외부 로그인 (parity/test_auth_external.py 를 옮긴 것): Google 로그인(가짜 Google)과 CLI 로그인(code 발급·교환).

const authVerifier = "parity-cli-verifier-0123456789abcdefghijklmnop"

func authChallenge() string {
	sum := sha256.Sum256([]byte(authVerifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authGoogle() pyjson.Object {
	return pyjson.KV("enabled", true, "client_id", "parity-client", "client_secret", "parity-google-secret", "allowed_domains", []any{"example.com"})
}

// authLocalSession 은 parity 의 _session 이다: 로컬 로그인의 액세스 토큰과 쿠키 (Secure 쿠키라 직접 싣는다).
func authLocalSession(t *testing.T, authURL, username string) (string, map[string]string) {
	t.Helper()
	r := authLogin(t, authURL, username, authPassword)
	return authAccess(t, r), authJar(r.Header)
}

// authGoogleState 는 parity 의 _google_login 이다.
func authGoogleState(t *testing.T, authURL string) string {
	t.Helper()
	r := do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/google/login"})
	state := authStr(r.Decoded, "state")
	if r.Status != 200 || state == "" {
		t.Fatalf("Google 로그인 시작 %d %s", r.Status, r.Body)
	}
	return state
}

func authGoogleScenario(t *testing.T, authURL, fake string, db *sql.DB, tag string) []any {
	data := authSeed(t, db, tag)
	n := authNewNorm(tag)
	var out []any
	authClearSettings(t, db)
	calls, _ := do(t, fake, request{Method: "GET", Path: "/google/calls"}).Ordered.([]any)
	seen := len(calls)
	get := func(path string, params url.Values) response {
		return do(t, authURL, request{Method: "GET", Path: path, Params: params})
	}
	put := func(path string, body any) {
		if r := do(t, authURL, authReq("PUT", path, body, nil)); r.Status != 200 {
			t.Fatalf("%s %d %s", path, r.Status, r.Body)
		}
	}
	get("/api/v1/auth/providers", nil) // Python 은 이때 인스턴스 메모리의 프로바이더를 DB 에 맞췄다
	out = append(out, authRecord(get("/api/v1/auth/google/login", nil), n, "꺼짐"))
	out = append(out, authRecord(get("/api/v1/auth/google/callback", url.Values{"state": {"x"}, "code": {"y"}}), n, "꺼짐"))
	put("/api/v1/admin/auth/google", authGoogle())
	r := get("/api/v1/auth/google/login", nil)
	body, _ := r.Decoded.(map[string]any)
	authURLBase, query := authSplit(authStr(body, "authorization_url"))
	keys, params, stateSeen := []any{}, []any{}, false
	for k := range body {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i].(string) < keys[j].(string) })
	for _, kv := range authParseQsl(query) {
		v := kv[1]
		if kv[0] == "state" {
			stateSeen = stateSeen || v == body["state"]
			v = "<state>"
		}
		params = append(params, []any{kv[0], v})
	}
	if !stateSeen {
		t.Fatalf("authorization_url 에 state 가 없다: %v", body)
	}
	out = append(out, []any{"login", r.Status, keys, authURLBase, params})

	// callback 은 state 가 "" 이면 새로 받는다. code 는 없으면 보내지 않는다
	callback := func(note, state string, code ...string) response {
		if state == "" {
			state = authGoogleState(t, authURL)
		}
		q := url.Values{"state": {state}}
		if len(code) > 0 {
			q.Set("code", code[0])
		}
		r := get("/api/v1/auth/google/callback", q)
		out = append(out, authRecord(r, n, note))
		return r
	}
	out = append(out, authRecord(get("/api/v1/auth/google/callback", nil), n, "state 없음"))
	out = append(out, authRecord(get("/api/v1/auth/google/callback", url.Values{"state": {"unknown"}, "code": {"x"}}), n, "모르는 state"))
	state := authGoogleState(t, authURL)
	callback("code 없음", state)
	callback("같은 state 다시", state, "x")
	callback("토큰 교환 400", "", "bad")
	callback("access_token 없음", "", "noat")
	callback("사용자 정보 401", "", "uifail")
	callback("허용 안 된 도메인", "", "ok:1:x-"+tag+"@other.example:X")
	put("/api/v1/admin/auth/email-whitelist", pyjson.KV("email_whitelist", []any{"bob-" + tag + "@example.com"}))
	callback("화이트리스트", "", "ok:1:alice-"+tag+"@example.com:Alice")
	put("/api/v1/admin/auth/email-whitelist", pyjson.KV("email_whitelist", []any{}))
	callback("OTP 없음 → 토큰", "", "ok:1:alice-"+tag+"@example.com:Alice Google "+tag)
	var name, provider string
	if err := db.QueryRow("SELECT name, auth_provider FROM auth_users WHERE id = ?", data["alice"]).Scan(&name, &provider); err != nil {
		t.Fatal(err)
	}
	out = append(out, []any{"DB", n.norm([]any{name, provider})})
	r = callback("OTP 확인됨", "", "ok:1:bob-"+tag+"@example.com:bob "+tag)
	otpToken := authQueryParam(t, r.Header.Get("Location"), "otp_token")
	callback("OTP 설정 전", "", "ok:1:carol-"+tag+"@example.com:carol "+tag)
	r = do(t, authURL, authReq("POST", "/api/v1/auth/otp/validate", pyjson.KV("otp_token", otpToken, "code", authTOTP(t, data["bob_secret"])), nil))
	out = append(out, authRecord(r, n, "Google 뒤 OTP"))
	calls, _ = do(t, fake, request{Method: "GET", Path: "/google/calls"}).Ordered.([]any)
	calls = calls[min(seen, len(calls)):]
	forms, codes := []any{}, []any{}
	for _, f := range calls {
		kept := pyjson.Object{}
		obj, _ := f.(pyjson.Object)
		for _, field := range obj {
			if field.Key != "code" {
				kept = append(kept, field)
			}
		}
		forms = append(forms, kept)
	}
	normForms := n.norm(forms)
	for _, f := range calls {
		if c := getKey(f, "code"); !strings.HasPrefix(c, "ok:") {
			codes = append(codes, c)
		}
	}
	out = append(out, []any{"Google 이 받은 토큰 교환", normForms, codes})
	authClearSettings(t, db)
	return out
}

// Google 로그인 시나리오에 Python 판과 같은 상태 코드·본문·Location·쿠키이고, 가짜 Google 이 받은 토큰 교환도 같다.
func TestAuthGoogleScenario(t *testing.T) {
	authURL, fake, db := base(t, "auth"), base(t, "fake"), mysqlDB(t)
	golden(t, "auth/google_scenario", authGoogleScenario(t, authURL, fake, db, "gg"+randHex(6)))
}

func authCLIScenario(t *testing.T, authURL, jwtSecret string, db *sql.DB, rd *redis.Client, tag string) []any {
	data := authSeed(t, db, tag)
	n := authNewNorm(tag)
	var out []any
	out = append(out, authRecord(do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/cli/authorize",
		Params: url.Values{"redirect_uri": {"http://127.0.0.1:1/x"}}}), n, "웹으로"))
	access, cookies := authLocalSession(t, authURL, "alice-"+tag)
	csrf := map[string]string{"X-CSRF-Token": cookies["osi_csrf_token"]}
	form := pyjson.KV("code_challenge", authChallenge(), "redirect_uri", "http://127.0.0.1:10000/login?x=1", "description", "d-"+tag,
		"expiry_days", "1")

	// headers·cookie 가 nil 이면 기본(CSRF 헤더·로그인 쿠키), changes 의 nil 값은 그 칸을 뺀다
	authorize := func(note string, headers, cookie map[string]string, changes map[string]any) response {
		body := pyjson.Object{}
		for _, f := range form {
			v, changed := changes[f.Key]
			if !changed {
				v = f.Value
			}
			if v != nil {
				body = append(body, pyjson.Field{Key: f.Key, Value: v})
			}
		}
		if headers == nil {
			headers = csrf
		}
		if cookie == nil {
			cookie = cookies
		}
		r := do(t, authURL, authFormReq("/api/v1/auth/cli/authorize", body, authMerge(headers, map[string]string{"Cookie": authCookieHeader(cookie)})))
		out = append(out, authRecord(r, n, note))
		return r
	}
	authorize("쿠키 없음", nil, map[string]string{}, nil)
	authorize("CSRF 헤더 없음", map[string]string{}, nil, nil)
	authorize("CSRF 다름", map[string]string{"X-CSRF-Token": "different"}, nil, nil)
	authorize("code_challenge 없음", nil, nil, map[string]any{"code_challenge": nil})
	authorize("빈 redirect_uri", nil, nil, map[string]any{"redirect_uri": ""})
	authorize("루프백 아님", nil, nil, map[string]any{"redirect_uri": "https://evil.example/cb"})
	authorize("사용자 정보", nil, nil, map[string]any{"redirect_uri": "http://user@127.0.0.1:1/x"})
	authorize("숫자 아님", nil, nil, map[string]any{"expiry_days": "abc"})
	authorize("90일 넘음", nil, nil, map[string]any{"expiry_days": "90.5"})
	authorize("0일", nil, nil, map[string]any{"expiry_days": "0"})
	authorize("잘못된 refresh", nil, authMerge(cookies, map[string]string{"osi_refresh_token": "nope"}), nil)
	inactive, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"email": "dave-" + tag + "@example.com", "type": "refresh"}).
		SignedString([]byte(jwtSecret))
	if err != nil {
		t.Fatal(err)
	}
	authorize("비활성 사용자", nil, authMerge(cookies, map[string]string{"osi_refresh_token": inactive}), nil)
	r := do(t, authURL, authReq("POST", "/api/v1/auth/cli/authorize", form, authMerge(csrf, map[string]string{"Cookie": authCookieHeader(cookies)})))
	out = append(out, authRecord(r, n, "웹 화면처럼 JSON"))
	r = authorize("발급", nil, nil, map[string]any{"description": nil, "expiry_days": nil})
	code := authQueryParam(t, r.Header.Get("Location"), "code")
	stored, ok := authRedisGet(t, rd, "cli_auth_code:"+code)
	if !ok {
		t.Fatalf("Redis 에 code 가 없다: %s", code)
	}
	out = append(out, []any{"Redis 값", n.norm(strings.ReplaceAll(stored, data["alice"], "<alice>"))})

	exchange := func(note string, body pyjson.Object) response {
		r := do(t, authURL, authReq("POST", "/api/v1/auth/cli/token", body, nil))
		rec := authRecord(r, n, note) // 정규화(번호 매기기)는 버리는 칸까지 한다
		third := rec[2]
		if r.Status == 200 {
			third = "<api-token>"
		}
		out = append(out, []any{rec[0], rec[1], third})
		return r
	}
	exchange("빈 본문", pyjson.Object{})
	exchange("빈 값", pyjson.KV("code", "", "code_verifier", ""))
	exchange("모르는 code", pyjson.KV("code", "nope", "code_verifier", authVerifier))
	exchange("검증자 다름", pyjson.KV("code", code, "code_verifier", "wrong"))
	exchange("한 번 쓴 code", pyjson.KV("code", code, "code_verifier", authVerifier))
	code = authQueryParam(t, authorize("다시 발급", nil, nil, nil).Header.Get("Location"), "code")
	if r := exchange("교환", pyjson.KV("code", code, "code_verifier", authVerifier, "grant_type", "authorization_code")); r.Status != 200 {
		t.Fatalf("교환 %d %s", r.Status, r.Body)
	}
	tokens, _ := do(t, authURL, authReq("GET", "/api/v1/tokens", nil, authBearer(access))).Ordered.([]any)
	mine := []any{}
	for _, tok := range tokens {
		if getKey(tok, "description") == "d-"+tag {
			mine = append(mine, tok)
		}
	}
	out = append(out, []any{"만든 토큰", n.norm(mine)})
	do(t, authURL, authReq("POST", "/api/v1/auth/logout", nil, authMerge(csrf, authBearer(access), map[string]string{"Cookie": authCookieHeader(cookies)})))
	authorize("로그아웃한 refresh", nil, nil, nil)
	return out
}

// CLI 로그인 시나리오에 Python 판과 같은 응답이고, Redis 에 두는 code 의 형식도 같다.
func TestAuthCLIScenario(t *testing.T) {
	authURL, secret, db := base(t, "auth"), base(t, "auth_jwt_secret"), mysqlDB(t)
	golden(t, "auth/cli_scenario", authCLIScenario(t, authURL, secret, db, authRedis(t), "cg"+randHex(6)))
}

// authGoogleOn 은 parity 의 google_on 이다: Google 로그인을 켜고 끝나면 설정 행을 지운다.
func authGoogleOn(t *testing.T, authURL string, db *sql.DB) {
	t.Helper()
	authClearSettings(t, db)
	if r := do(t, authURL, authReq("PUT", "/api/v1/admin/auth/google", authGoogle(), nil)); r.Status != 200 {
		t.Fatalf("Google 켜기 %d %s", r.Status, r.Body)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM auth_settings WHERE id = 'global'") })
}

// authGoogleCallback 은 parity 의 _callback 이다.
func authGoogleCallback(t *testing.T, authURL, code string) response {
	t.Helper()
	state := authGoogleState(t, authURL)
	return do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/google/callback", Params: url.Values{"state": {state}, "code": {code}}})
}

// 한 인스턴스가 낸 CLI code·Google state 를 받는다 (parity 의 두 판 섞기 시험을 Go 판 하나로).
func TestAuthCLICodeAndGoogleState(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "x" + randHex(6)
	authSeed(t, db, tag)
	_, cookies := authLocalSession(t, authURL, "alice-"+tag)
	r := do(t, authURL, authFormReq("/api/v1/auth/cli/authorize", pyjson.KV("code_challenge", authChallenge(), "redirect_uri", "http://localhost:9/cb"),
		map[string]string{"X-CSRF-Token": cookies["osi_csrf_token"], "Cookie": authCookieHeader(cookies)}))
	code := authQueryParam(t, r.Header.Get("Location"), "code")
	if r := do(t, authURL, authReq("POST", "/api/v1/auth/cli/token", pyjson.KV("code", code, "code_verifier", authVerifier), nil)); r.Status != 200 {
		t.Fatalf("교환 %d %s", r.Status, r.Body)
	}
	authGoogleOn(t, authURL, db)
	do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/providers"})
	r = authGoogleCallback(t, authURL, "ok:1:alice-"+tag+"@example.com:A")
	if r.Status != 302 || !strings.Contains(r.Header.Get("Location"), "access_token=") {
		t.Fatalf("콜백 %d %s %s", r.Status, r.Header.Get("Location"), r.Body)
	}
}

// 처음 들어온 Google 사용자는 OTP 설정 화면으로 간다 (otp_enabled 기본값대로). Python 은 OTP 없이 토큰을 줬다.
func TestAuthFirstGoogleLoginGoesThroughOTP(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	authGoogleOn(t, authURL, db)
	email := "new-" + randHex(8) + "@example.com"
	r := authGoogleCallback(t, authURL, "ok:1:"+email+":New")
	if r.Status != 302 || !strings.Contains(r.Header.Get("Location"), "otp_setup_required=true") {
		t.Fatalf("콜백 %d %s", r.Status, r.Header.Get("Location"))
	}
	rows, err := db.Query("SELECT username, role, auth_provider, otp_enabled, password_hash FROM auth_users WHERE email = ?", email)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got [][]any
	for rows.Next() {
		var username, role, provider string
		var otp int
		var hash sql.NullString
		if err := rows.Scan(&username, &role, &provider, &otp, &hash); err != nil {
			t.Fatal(err)
		}
		got = append(got, []any{username, role, provider, otp, hash.Valid, hash.String})
	}
	want := [][]any{{strings.Split(email, "@")[0], "viewer", "google", 1, true, ""}}
	if !deepEqual(got, want) {
		t.Fatalf("행 %v", got)
	}
}

// 확인 안 된 이메일·비활성 사용자는 거절한다 (Python 은 둘 다 받았다).
func TestAuthRejectsUnverifiedEmailAndInactiveUser(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	authGoogleOn(t, authURL, db)
	tag := "gv" + randHex(6)
	authSeed(t, db, tag)
	if r := authGoogleCallback(t, authURL, "ok:0:alice-"+tag+"@example.com:A"); r.Status != 403 {
		t.Fatalf("확인 안 된 이메일 %d", r.Status)
	}
	r := authGoogleCallback(t, authURL, "ok:1:dave-"+tag+"@example.com:D")
	if r.Status != 403 || len(r.Header.Values("Set-Cookie")) > 0 {
		t.Fatalf("비활성 사용자 %d %v", r.Status, r.Header.Values("Set-Cookie"))
	}
}

// state·CLI code 는 동시에 와도 한 번만 쓴다.
func TestAuthUsesStateAndCLICodeOnceUnderConcurrency(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	authGoogleOn(t, authURL, db)
	state := authGoogleState(t, authURL)
	rqs := make([]request, 8)
	for i := range rqs {
		rqs[i] = request{Method: "GET", Path: "/api/v1/auth/google/callback", Params: url.Values{"state": {state}, "code": {"bad"}}}
	}
	if codes := authStatuses(authParallel(t, authURL, rqs)); !deepEqual(codes, []int{403, 403, 403, 403, 403, 403, 403, 502}) {
		t.Fatalf("state %v", codes)
	}
	tag := "cc" + randHex(6)
	authSeed(t, db, tag)
	_, cookies := authLocalSession(t, authURL, "alice-"+tag)
	r := do(t, authURL, authFormReq("/api/v1/auth/cli/authorize", pyjson.KV("code_challenge", authChallenge(), "redirect_uri", "http://[::1]:9/cb"),
		map[string]string{"X-CSRF-Token": cookies["osi_csrf_token"], "Cookie": authCookieHeader(cookies)}))
	code := authQueryParam(t, r.Header.Get("Location"), "code")
	for i := range rqs {
		rqs[i] = authReq("POST", "/api/v1/auth/cli/token", pyjson.KV("code", code, "code_verifier", authVerifier), nil)
	}
	if codes := authStatuses(authParallel(t, authURL, rqs)); !deepEqual(codes, []int{200, 400, 400, 400, 400, 400, 400, 400}) {
		t.Fatalf("code %v", codes)
	}
}
