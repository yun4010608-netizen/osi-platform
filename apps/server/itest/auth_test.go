//go:build integration

package itest

import (
	"crypto/rsa"
	"database/sql"
	"encoding/base64"
	"math/big"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"

	"osi/internal/pyjson"
)

// auth 서비스 (parity/test_auth.py 를 옮긴 것). 판마다 다른 사용자로 로그인·OTP·/me·비밀번호 변경·리프레시·로그아웃·internal·OIDC 를 돈다.

func authScenario(t *testing.T, authURL string, db *sql.DB, tag string) []any {
	data := authSeed(t, db, tag)
	n := authNewNorm(tag)
	var out []any
	call := func(rq request, note, sortKey string) response {
		r := do(t, authURL, rq)
		body := r.Ordered
		if sortKey != "" { // 기본 키(판마다 무작위 id) 순서라 이름으로 정렬해 비교한다
			body = authSorted(body, sortKey)
		}
		out = append(out, []any{rq.Method, strings.ReplaceAll(rq.Path, tag, "<tag>"), note, r.Status, n.norm(body), authCookies(r.Header)})
		return r
	}
	get := func(path string, headers map[string]string, note string) response {
		return call(authReq("GET", path, nil, headers), note, "")
	}
	post := func(path string, body any, headers map[string]string, note string) response {
		return call(authReq("POST", path, body, headers), note, "")
	}
	login := func(name, password string) response {
		return post("/api/v1/auth/login", pyjson.KV("username", name+"-"+tag, "password", password), nil, name)
	}
	field := func(r response, key string) string { return authStr(r.Decoded, key) }

	get("/health", nil, "")
	get("/api/v1/auth/providers", nil, "")
	post("/api/v1/auth/login", pyjson.Object{}, nil, "")
	post("/api/v1/auth/login", pyjson.KV("username", 1, "password", "x"), nil, "")
	login("alice", "wrong")
	login("dave", authPassword) // 비활성
	alice := login("alice", authPassword)
	bobOTP := field(login("bob", authPassword), "otp_token")
	carolOTP := field(login("carol", authPassword), "otp_token")
	eve := field(login("eve", authPassword), "access_token")
	login("nullie", authPassword)

	get("/api/v1/auth/me", nil, "")
	get("/api/v1/auth/me", authBearer("garbage"), "")
	get("/api/v1/auth/me", authBearer(field(alice, "access_token")), "alice")
	get("/api/v1/auth/me", authBearer(bobOTP), "otp 토큰")

	post("/api/v1/auth/otp/setup", nil, nil, "")
	post("/api/v1/auth/otp/setup", nil, authBearer(bobOTP), "확인된 OTP")
	secret := field(post("/api/v1/auth/otp/setup", nil, authBearer(carolOTP), "carol"), "secret")
	post("/api/v1/auth/otp/verify", pyjson.KV("otp_token", carolOTP), nil, "")
	post("/api/v1/auth/otp/verify", pyjson.KV("otp_token", carolOTP, "code", "abcdef"), nil, "")
	post("/api/v1/auth/otp/verify", pyjson.KV("otp_token", carolOTP, "code", authTOTP(t, secret)), nil, "carol")
	post("/api/v1/auth/otp/validate", pyjson.KV("otp_token", bobOTP, "code", "abcdef"), nil, "")
	post("/api/v1/auth/otp/validate", pyjson.KV("otp_token", bobOTP, "code", authTOTP(t, data["bob_secret"])), nil, "bob")
	post("/api/v1/auth/otp/validate", pyjson.KV("otp_token", carolOTP, "code", authTOTP(t, secret)), nil, "carol")
	post("/api/v1/auth/otp/validate", pyjson.KV("otp_token", "garbage", "code", "123456"), nil, "")

	post("/api/v1/auth/change-password", pyjson.KV("old_password", authPassword, "new_password", "short"), nil, "")
	post("/api/v1/auth/change-password", pyjson.KV("old_password", authPassword, "new_password", authNewPassword), nil, "")
	post("/api/v1/auth/change-password", pyjson.KV("old_password", "wrong", "new_password", authNewPassword), authBearer(eve), "")
	changed := post("/api/v1/auth/change-password", pyjson.KV("old_password", authPassword, "new_password", authNewPassword), authBearer(eve), "eve")
	get("/api/v1/auth/me", authBearer(field(changed, "access_token")), "eve")
	login("eve", authNewPassword)

	refresh, csrf := authCookieValue(t, alice.Header, "osi_refresh_token"), authCookieValue(t, alice.Header, "osi_csrf_token")
	cookies := "osi_refresh_token=" + refresh + "; osi_csrf_token=" + csrf
	post("/api/v1/auth/token/refresh", nil, nil, "")
	post("/api/v1/auth/token/refresh", nil, map[string]string{"Cookie": cookies}, "CSRF 없음")
	post("/api/v1/auth/token/refresh", nil, map[string]string{"Cookie": cookies, "X-CSRF-Token": "other"}, "CSRF 다름")
	first := post("/api/v1/auth/token/refresh", nil, map[string]string{"Cookie": cookies, "X-CSRF-Token": csrf}, "회전")
	again := do(t, authURL, authReq("POST", "/api/v1/auth/token/refresh", nil, map[string]string{"Cookie": cookies, "X-CSRF-Token": csrf}))
	out = append(out, []any{"POST", "refresh again", "유예 안", again.Status, jsonEqual(t, again.Decoded, first.Decoded), authCookies(again.Header)})
	logoutCookie := "osi_refresh_token=" + authCookieValue(t, first.Header, "osi_refresh_token")
	post("/api/v1/auth/logout", nil, authMerge(authBearer(field(first, "access_token")), map[string]string{"Cookie": logoutCookie}), "")
	post("/api/v1/auth/token/refresh", nil, map[string]string{"Cookie": logoutCookie + "; osi_csrf_token=x", "X-CSRF-Token": "x"}, "로그아웃한 토큰")
	post("/api/v1/auth/logout", nil, nil, "토큰 없음")

	call(authReq("POST", "/internal/users/batch", pyjson.KV("user_ids", []any{data["alice"], "missing", data["bob"]}), nil), "", "username")
	post("/internal/users/batch", pyjson.KV("user_ids", "x"), nil, "")
	for _, kind := range []string{"org", "team", "expired", "revoked"} {
		post("/internal/token/verify", pyjson.KV("token_hash", data["token_"+kind]), nil, kind)
	}
	post("/internal/token/verify", pyjson.Object{}, nil, "")
	post("/internal/service-token", pyjson.KV("service", "lock-service"), nil, "")
	post("/internal/service-token", pyjson.KV("service", "x", "run_state_key", "ws/a=b"), nil, "run 태그")
	post("/internal/service-token", pyjson.KV("service", "x", "run_state_key", "bad;key"), nil, "")
	post("/internal/service-token", pyjson.KV("service", "x", "issuer_url", "https://issuer.example.com/"), nil, "")
	post("/internal/service-token", pyjson.Object{}, nil, "")

	get("/.well-known/openid-configuration", nil, "")
	get("/.well-known/jwks.json", nil, "")
	post("/api/v1/oidc/token", pyjson.Object{}, nil, "")
	post("/api/v1/oidc/token", pyjson.KV("organization_id", "o", "project_id", "p", "workspace_id", "w", "run_id", "r",
		"state_key", "o/p/w.tfstate"), nil, "")
	post("/api/v1/oidc/token", pyjson.KV("organization_id", "o", "project_id", "p", "workspace_id", "w", "run_id", "r",
		"state_key", "bad'key"), nil, "")
	get("/api/v1/oidc/config", nil, "")
	call(authReq("PATCH", "/api/v1/oidc/config", pyjson.KV("token_expiration_minutes", 0, "key_rotation_interval_hours", 9000), nil), "", "")
	call(authReq("PATCH", "/api/v1/oidc/config", pyjson.KV("issuer_url", "ftp://x"), nil), "", "")
	get("/nope", nil, "")
	get("/api/v1/auth/login", nil, "")
	return out
}

// authKeysOut 은 기록용 바꾸기다: JWKS 의 RSA 공개 키 값(n)은 키를 만들 때마다 달라 자리표시로 (parity 의 _published_keys_out).
func authKeysOut(rows []any) []any {
	for _, row := range rows {
		r := row.([]any)
		body, ok := r[4].(pyjson.Object)
		if r[1] != "/.well-known/jwks.json" || !ok {
			continue
		}
		for i, f := range body {
			keys, ok := f.Value.([]any)
			if f.Key != "keys" || !ok {
				continue
			}
			for j, k := range keys {
				obj, _ := k.(pyjson.Object)
				key := append(pyjson.Object{}, obj...)
				for m := range key {
					if key[m].Key == "n" {
						key[m].Value = "<n>"
					}
				}
				keys[j] = key
			}
			body[i].Value = keys
		}
	}
	return rows
}

// 같은 시나리오에 Python 판과 같은 상태 코드·JSON·쿠키다.
func TestAuthScenario(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	// 기본 설정에서 시작한다. 유예 중인 이전 키(키 회전 시험이 남긴 것)는 없앤다: JWKS·OIDC 설정이 실행 이력에 따라 달라지지 않게
	authExec(t, db, "DELETE FROM auth_settings WHERE id IN ('global', 'oidc')")
	authExec(t, db, "UPDATE oidc_keys SET is_previous = 0, is_active = 0 WHERE is_previous = 1")
	golden(t, "auth/scenario", authKeysOut(authScenario(t, authURL, db, "go"+randHex(6))))
}

// 발급한 토큰으로 /me 를 받고, 회전한 리프레시 토큰을 다시 보내면 유예 캐시의 같은 결과다 (parity 의 두 판 섞기 시험을 Go 판 하나로).
func TestAuthTokensAndRefreshGrace(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "x" + randHex(6)
	authSeed(t, db, tag)
	token := authAccess(t, authLogin(t, authURL, "alice-"+tag, authPassword))
	me := do(t, authURL, authReq("GET", "/api/v1/auth/me", nil, authBearer(token)))
	if me.Status != 200 || authStr(me.Decoded, "username") != "alice-"+tag {
		t.Fatalf("/me %d %s", me.Status, me.Body)
	}
	headers := authRefreshHeaders(t, authLogin(t, authURL, "alice-"+tag, authPassword))
	a, b := authRefresh(t, authURL, headers), authRefresh(t, authURL, headers)
	if a.Status != 200 || b.Status != 200 || !jsonEqual(t, a.Decoded, b.Decoded) {
		t.Fatalf("리프레시 %d %s / %d %s", a.Status, a.Body, b.Status, b.Body)
	}
}

// 비밀번호를 바꾸면 새 비밀번호로 로그인한다 (NULL must_change_password 사용자 포함).
func TestAuthPasswordChangedThenLogin(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "p" + randHex(6)
	authSeed(t, db, tag)
	for _, name := range []string{"alice", "nullie"} {
		token := authAccess(t, authLogin(t, authURL, name+"-"+tag, authPassword))
		r := do(t, authURL, authReq("POST", "/api/v1/auth/change-password",
			pyjson.KV("old_password", authPassword, "new_password", authNewPassword), authBearer(token)))
		if r.Status != 200 {
			t.Fatalf("%s 비밀번호 변경 %d %s", name, r.Status, r.Body)
		}
		authLogin(t, authURL, name+"-"+tag, authNewPassword)
	}
}

// Run 토큰은 JWKS 의 키로 검증되고, claims 가 Python 판과 같다 (iat·exp 빼고).
func TestAuthRunTokenVerifiesWithPublishedKeys(t *testing.T) {
	authURL := base(t, "auth")
	body := pyjson.KV("organization_id", "o", "project_id", "p", "workspace_id", "w", "run_id", "r", "state_key", "o/p/w")
	keys := authList(do(t, authURL, request{Method: "GET", Path: "/.well-known/jwks.json"}).Decoded, "keys")
	r := do(t, authURL, authReq("POST", "/api/v1/oidc/token", body, nil))
	token := authStr(r.Decoded, "token")
	if token == "" {
		t.Fatalf("Run 토큰 %d %s", r.Status, r.Body)
	}
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(tok *jwt.Token) (any, error) {
		for _, k := range keys {
			if authGet(k, "kid") == tok.Header["kid"] {
				n, err := base64.RawURLEncoding.DecodeString(authStr(k, "n"))
				if err != nil {
					return nil, err
				}
				e, err := base64.RawURLEncoding.DecodeString(authStr(k, "e"))
				if err != nil {
					return nil, err
				}
				return &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}, nil
			}
		}
		return nil, jwt.ErrTokenUnverifiable
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithAudience("aws"))
	if err != nil {
		t.Fatalf("JWKS 로 검증하지 못했다: %v", err)
	}
	delete(claims, "iat")
	delete(claims, "exp")
	golden(t, "auth/run_token_claims", map[string]any(claims))
	want := map[string]any{"principal_tags": map[string]any{"osi-kind": []any{"run"}, "osi-state-key": []any{"o/p/w"}},
		"transitive_tag_keys": []any{"osi-kind", "osi-state-key"}}
	if !jsonEqual(t, claims["https://aws.amazon.com/tags"], want) {
		t.Fatalf("세션 태그 %v", claims["https://aws.amazon.com/tags"])
	}
}

// 같은 리프레시 쿠키로 동시에 온 요청 중 하나만 새 쌍을 내고 나머지는 같은 결과를 받는다 (조건부 회전).
func TestAuthRotatesRefreshTokenOnceUnderConcurrency(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "c" + randHex(6)
	authSeed(t, db, tag)
	headers := authRefreshHeaders(t, authLogin(t, authURL, "alice-"+tag, authPassword))
	rqs := make([]request, 8)
	for i := range rqs {
		rqs[i] = authReq("POST", "/api/v1/auth/token/refresh", nil, headers)
	}
	results := authParallel(t, authURL, rqs)
	tokens, withCookie := map[any]bool{}, 0
	for _, r := range results {
		if r.Status != 200 {
			t.Fatalf("리프레시 %d %s", r.Status, r.Body)
		}
		tokens[authGet(r.Decoded, "access_token")] = true
		if len(r.Header.Values("Set-Cookie")) > 0 {
			withCookie++
		}
	}
	if len(tokens) != 1 {
		t.Errorf("액세스 토큰 %d 가지", len(tokens))
	}
	if withCookie != 1 { // 새 리프레시 쿠키는 이긴 요청 하나만 낸다
		t.Errorf("Set-Cookie 를 낸 응답 %d 개", withCookie)
	}
}

// 비활성 사용자는 리프레시를 거절한다.
func TestAuthRefusesRefreshForDeactivatedUser(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	tag := "d" + randHex(6)
	authSeed(t, db, tag)
	headers := authRefreshHeaders(t, authLogin(t, authURL, "alice-"+tag, authPassword))
	authExec(t, db, "UPDATE auth_users SET is_active = 0 WHERE username = ?", "alice-"+tag)
	r := authRefresh(t, authURL, headers)
	if r.Status != 401 || authStr(r.Decoded, "detail") != "사용자를 찾을 수 없습니다. 다시 로그인해 주세요." {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
}

// OIDC 설정 변경을 DB 에 둔다 (모든 인스턴스가 같은 값, 재시작해도 남는다).
func TestAuthKeepsOIDCConfigChanges(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	t.Cleanup(func() { db.Exec("DELETE FROM auth_settings WHERE id = 'oidc'") })
	r := do(t, authURL, authReq("PATCH", "/api/v1/oidc/config", pyjson.KV("token_expiration_minutes", 60), nil))
	if r.Status != 200 || authGet(r.Decoded, "token_expiration_minutes") != float64(60) {
		t.Fatalf("바꾸기 %d %s", r.Status, r.Body)
	}
	if got := authGet(do(t, authURL, request{Method: "GET", Path: "/api/v1/oidc/config"}).Decoded, "token_expiration_minutes"); got != float64(60) {
		t.Fatalf("읽기 %v", got)
	}
	tok := do(t, authURL, authReq("POST", "/api/v1/oidc/token", pyjson.KV("organization_id", "o", "project_id", "p", "workspace_id", "w", "run_id", "r"), nil))
	if got := authGet(tok.Decoded, "expires_in"); got != float64(3600) {
		t.Fatalf("expires_in %v", got)
	}
}

// 키 회전을 잠금·트랜잭션으로 해서 동시에 돌아도 현재 키는 하나다. 이전 키는 JWKS 에 남는다 (auth 시험 가운데 마지막에 돈다).
func TestAuthKeyRotationKeepsOneCurrentKey(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	config := func() map[string]any {
		m, _ := do(t, authURL, request{Method: "GET", Path: "/api/v1/oidc/config"}).Decoded.(map[string]any)
		return m
	}
	before := config()["current_key_id"]
	rqs := make([]request, 5)
	for i := range rqs {
		rqs[i] = request{Method: "POST", Path: "/api/v1/oidc/rotate-keys"}
	}
	for _, r := range authParallel(t, authURL, rqs) {
		if r.Status != 200 {
			t.Fatalf("회전 %d %s", r.Status, r.Body)
		}
	}
	if n := authCount(t, db, "SELECT COUNT(*) FROM oidc_keys WHERE is_current = 1"); n != 1 {
		t.Fatalf("현재 키 %d 개", n)
	}
	current := config()
	kids := map[any]bool{}
	for _, k := range authList(do(t, authURL, request{Method: "GET", Path: "/.well-known/jwks.json"}).Decoded, "keys") {
		kids[authGet(k, "kid")] = true
	}
	if !kids[current["current_key_id"]] || !kids[current["previous_key_id"]] || before == current["current_key_id"] {
		t.Fatalf("회전 전 %v, 뒤 %v, JWKS %v", before, current, kids)
	}
}
