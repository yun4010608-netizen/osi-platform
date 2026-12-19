//go:build integration

package itest

import (
	"bytes"
	"compress/flate"
	"database/sql"
	"encoding/base64"
	"io"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"osi/internal/pyjson"
)

// auth SAML (parity/test_auth_saml.py 를 옮긴 것, 처음부터 Go 판만 봤다): 로그인 시작, SP 메타데이터·SP 정보, 설정 저장 검증,
// ACS 의 거절. IdP 와 끝까지 도는 흐름은 Go 단위 테스트(시험 IdP)와 Keycloak 시험이 본다.

const (
	authSAMLBase = "http://localhost:8000" // AUTH_GATEWAY_BASE_URL 기본값
	authSSO      = "http://127.0.0.1:9/idp/sso"
)

func authSAML(t *testing.T) pyjson.Object {
	return pyjson.KV("enabled", true, "entity_id", "http://127.0.0.1:9/idp", "sso_url", authSSO, "certificate", authCert(t))
}

// authSAMLWith 는 SAML 설정에서 한 칸을 바꾼 것이다.
func authSAMLWith(t *testing.T, key string, value any) pyjson.Object {
	out := pyjson.Object{}
	for _, f := range authSAML(t) {
		if f.Key == key {
			f.Value = value
		}
		out = append(out, f)
	}
	return out
}

// authSAMLOn 은 parity 의 saml_on 이다.
func authSAMLOn(t *testing.T, authURL string, db *sql.DB) {
	t.Helper()
	authClearSettings(t, db)
	if r := do(t, authURL, authReq("PUT", "/api/v1/admin/auth/saml", authSAML(t), nil)); r.Status != 200 {
		t.Fatalf("SAML 켜기 %d %s", r.Status, r.Body)
	}
	t.Cleanup(func() { db.Exec("DELETE FROM auth_settings WHERE id = 'global'") })
}

// 설정을 저장할 때 인증서·sso_url 을 검사한다 (400). PEM 머리 없는 base64 DER 도 받는다.
func TestAuthValidatesSAMLSettingsOnSave(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	authClearSettings(t, db)
	t.Cleanup(func() { db.Exec("DELETE FROM auth_settings WHERE id = 'global'") })
	for _, c := range []struct{ key, value, detail string }{{"certificate", "CERT", "certificate"}, {"sso_url", "idp.example.com/sso", "sso_url"}} {
		r := do(t, authURL, authReq("PUT", "/api/v1/admin/auth/saml", authSAMLWith(t, c.key, c.value), nil))
		detail := authStr(r.Decoded, "detail")
		if r.Status != 400 || !strings.Contains(detail, c.detail) {
			t.Fatalf("%s: %d %s", c.key, r.Status, r.Body)
		}
	}
	lines := strings.Split(strings.TrimRight(authCert(t), "\n"), "\n")
	der := strings.Join(lines[1:len(lines)-1], "") // IdP 화면이 흔히 보여 주는 PEM 머리 없는 base64
	if r := do(t, authURL, authReq("PUT", "/api/v1/admin/auth/saml", authSAMLWith(t, "certificate", der), nil)); r.Status != 200 {
		t.Fatalf("base64 DER %d %s", r.Status, r.Body)
	}
}

// 로그인 시작: AuthnRequest 를 Redis 의 요청 ID 와 묶고, 브라우저 짝 쿠키를 준다.
func TestAuthSAMLLoginStartsATrackedRequest(t *testing.T) {
	authURL, db, rd := base(t, "auth"), mysqlDB(t), authRedis(t)
	authSAMLOn(t, authURL, db)
	r := do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/saml/login"})
	body, _ := r.Decoded.(map[string]any)
	if r.Status != 200 || body == nil {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	state, authorization := authStr(body, "state"), authStr(body, "authorization_url")
	u, err := url.Parse(authorization)
	if err != nil {
		t.Fatal(err)
	}
	if body["sso_url"] != authorization || u.Scheme+"://"+u.Host+u.Path != authSSO {
		t.Fatalf("주소 %v", body)
	}
	query := u.Query()
	if !deepEqual(query["RelayState"], []string{state}) {
		t.Fatalf("RelayState %v", query["RelayState"])
	}
	deflated, err := base64.StdEncoding.DecodeString(query.Get("SAMLRequest"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(flate.NewReader(bytes.NewReader(deflated)))
	if err != nil {
		t.Fatal(err)
	}
	authn := string(raw)
	requestID, ok := authRedisGet(t, rd, "saml_request:"+state)
	if !ok || requestID == "" || !strings.Contains(authn, `ID="`+requestID+`"`) {
		t.Fatalf("요청 ID %q, AuthnRequest %s", requestID, authn)
	}
	for _, want := range []string{`AssertionConsumerServiceURL="` + authSAMLBase + `/api/v1/auth/saml/acs"`, `Destination="` + authSSO + `"`,
		">" + authSAMLBase + "/api/v1/auth/saml/metadata</saml:Issuer>", `ProtocolBinding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST"`} {
		if !strings.Contains(authn, want) {
			t.Errorf("%s 가 없다: %s", want, authn)
		}
	}
	want := []any{pyjson.KV("name", "osi_saml_state", "value", "<random>", "httponly", true, "secure", true, "samesite", "none",
		"path", "/api/v1/auth/saml", "deleted", false)}
	if got := authCookies(r.Header); !jsonEqual(t, got, want) {
		t.Errorf("쿠키 %v", got)
	}
	if !strings.Contains(strings.Join(r.Header.Values("Set-Cookie"), ", "), "osi_saml_state="+state) {
		t.Errorf("짝 쿠키 값 %v", r.Header.Values("Set-Cookie"))
	}
}

// ACS 는 쿠키 없음·한 번만·꺼짐을 로그인 화면으로 돌려보낸다.
func TestAuthSAMLACSRejectsBackToTheLoginPage(t *testing.T) {
	authURL, db, rd := base(t, "auth"), mysqlDB(t), authRedis(t)
	authSAMLOn(t, authURL, db)
	acs := func(response, relay, cookie string) response {
		headers := map[string]string{}
		if cookie != "" {
			headers["Cookie"] = "osi_saml_state=" + cookie
		}
		return do(t, authURL, authFormReq("/api/v1/auth/saml/acs", pyjson.KV("SAMLResponse", response, "RelayState", relay), headers))
	}
	errorOf := func(r response) string {
		t.Helper()
		if r.Status != 302 {
			t.Fatalf("%d %s", r.Status, r.Body)
		}
		location := r.Header.Get("Location")
		if base, _ := authSplit(location); base != "http://localhost:3000/auth/callback" {
			t.Fatalf("돌아갈 곳 %s", location)
		}
		return authQueryParam(t, location, "error")
	}
	state := authStr(do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/saml/login"}).Decoded, "state")
	if e := errorOf(acs("x", state, "")); !strings.Contains(e, "브라우저") { // 쿠키 없음: 요청은 그대로 남는다
		t.Fatalf("쿠키 없음 %q", e)
	}
	if _, ok := authRedisGet(t, rd, "saml_request:"+state); !ok {
		t.Fatal("쿠키 없는 요청이 SAML 요청을 지웠다")
	}
	if e := errorOf(acs(base64.StdEncoding.EncodeToString([]byte("<x/>")), state, state)); !strings.Contains(e, "확인하지 못했습니다") {
		t.Fatalf("잘못된 응답 %q", e)
	}
	if _, ok := authRedisGet(t, rd, "saml_request:"+state); ok { // 한 번 쓰면 사라진다
		t.Fatal("쓴 SAML 요청이 남았다")
	}
	if e := errorOf(acs("x", state, state)); !strings.Contains(e, "만료되었거나 이미 사용") {
		t.Fatalf("다시 씀 %q", e)
	}
	var deleted []any
	for _, c := range authCookies(acs("x", state, state).Header) {
		if getKey(c, "name") == "osi_saml_state" {
			for _, f := range c.(pyjson.Object) {
				if f.Key == "deleted" {
					deleted = append(deleted, f.Value)
				}
			}
		}
	}
	if !deepEqual(deleted, []any{true}) { // 짝 쿠키를 지운다
		t.Fatalf("짝 쿠키 지우기 %v", deleted)
	}
	do(t, authURL, request{Method: "DELETE", Path: "/api/v1/admin/auth/saml"})
	if e := errorOf(acs("x", state, state)); !strings.Contains(e, "활성화되지 않았습니다") {
		t.Fatalf("꺼짐 %q", e)
	}
	if r := do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/saml/login"}); r.Status != 404 {
		t.Fatalf("꺼진 뒤 로그인 %d", r.Status)
	}
}

// IdP 에 SP 를 먼저 등록해야 IdP 인증서를 받으므로 SAML 을 켜기 전에도 SP 메타데이터·정보를 낸다.
func TestAuthServesSPMetadataAndInfoBeforeSAMLIsSetUp(t *testing.T) {
	authURL, db := base(t, "auth"), mysqlDB(t)
	authClearSettings(t, db)
	r := do(t, authURL, request{Method: "GET", Path: "/api/v1/auth/saml/metadata"})
	text := string(r.Body)
	if r.Status != 200 || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/xml") {
		t.Fatalf("%d %s %s", r.Status, r.Header.Get("Content-Type"), text)
	}
	if !strings.Contains(text, `entityID="`+authSAMLBase+`/api/v1/auth/saml/metadata"`) ||
		!strings.Contains(text, `Location="`+authSAMLBase+`/api/v1/auth/saml/acs"`) {
		t.Fatalf("메타데이터 %s", text)
	}
	validUntil := regexp.MustCompile(`validUntil="[^"]+"`) // 지금부터 7일이라 부를 때마다 다르다
	posted := string(do(t, authURL, request{Method: "POST", Path: "/api/v1/auth/saml/metadata"}).Body)
	if validUntil.ReplaceAllString(posted, "") != validUntil.ReplaceAllString(text, "") {
		t.Fatalf("POST 메타데이터가 다르다\n%s\n%s", posted, text)
	}
	got := do(t, authURL, request{Method: "GET", Path: "/api/v1/admin/auth/saml/service-provider"}).Decoded
	want := map[string]any{"entity_id": authSAMLBase + "/api/v1/auth/saml/metadata", "acs_url": authSAMLBase + "/api/v1/auth/saml/acs",
		"metadata_url": authSAMLBase + "/api/v1/auth/saml/metadata"}
	if !jsonEqual(t, got, want) {
		t.Fatalf("SP 정보 %v", got)
	}
}
