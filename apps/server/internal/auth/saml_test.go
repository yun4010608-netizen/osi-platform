package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"html"
	"io"
	"log"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/crewjam/saml"
	"github.com/redis/go-redis/v9"
	dsig "github.com/russellhaering/goxmldsig"
)

// 시험 IdP: crewjam/saml 의 IdentityProvider 가 우리 SP 의 AuthnRequest 를 받아 서명한 응답 폼을 낸다.
type testIdP struct {
	idp     *saml.IdentityProvider
	cert    *x509.Certificate
	session *saml.Session
	sp      *saml.EntityDescriptor
}

func (t *testIdP) GetServiceProvider(*http.Request, string) (*saml.EntityDescriptor, error) {
	return t.sp, nil
}
func (t *testIdP) GetSession(http.ResponseWriter, *http.Request, *saml.IdpAuthnRequest) *saml.Session {
	return t.session
}

func newTestIdP(t *testing.T, base string) *testIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "test idp"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, _ := x509.ParseCertificate(der)
	metadataURL, _ := url.Parse(base + "/metadata")
	ssoURL, _ := url.Parse(base + "/sso")
	ti := &testIdP{cert: cert, session: &saml.Session{ID: "s1", NameID: "alice@example.com",
		NameIDFormat: string(saml.EmailAddressNameIDFormat), UserEmail: "alice@example.com", UserCommonName: "Alice Kim"}}
	ti.idp = &saml.IdentityProvider{Key: key, Certificate: cert, MetadataURL: *metadataURL, SSOURL: *ssoURL,
		ServiceProviderProvider: ti, SessionProvider: ti, Logger: log.New(io.Discard, "", 0)}
	return ti
}

func pemOf(c *x509.Certificate) string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}))
}

// testLogOutput 은 -v 일 때만 검증 실패 사유를 보인다 (거절 시험이 맞는 이유로 거절하는지 보려고)
func testLogOutput() io.Writer {
	if testing.Verbose() {
		return os.Stderr
	}
	return io.Discard
}

func testSAMLService(t *testing.T) (service, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	return service{cfg: settings{gatewayBaseURL: "https://osi.example.com/"}, rdb: redis.NewClient(&redis.Options{Addr: mr.Addr()}),
		log: slog.New(slog.NewTextHandler(testLogOutput(), nil))}, mr
}

var formValue = regexp.MustCompile(`name="(SAMLResponse|RelayState)" value="([^"]*)"`)

// startLogin 은 로그인 시작(요청 ID 를 Redis 에)과 IdP 로그인을 거쳐 IdP 가 ACS 로 보낼 폼을 돌려준다.
func startLogin(t *testing.T, s service, idp *testIdP, cfg *samlConfig, state string) url.Values {
	return startLoginAt(t, s, idp, cfg, state, time.Time{})
}

// startLoginAt 은 요청 시각을 at 으로 둔다 (IdP 시계를 과거로 돌린 만료 시험)
func startLoginAt(t *testing.T, s service, idp *testIdP, cfg *samlConfig, state string, at time.Time) url.Values {
	t.Helper()
	sp, err := s.serviceProvider(cfg)
	if err != nil {
		t.Fatal(err)
	}
	idp.sp = sp.Metadata()
	req, err := sp.MakeAuthenticationRequest(cfg.SSOURL, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		t.Fatal(err)
	}
	if !at.IsZero() {
		req.IssueInstant = at
	}
	if err := s.rdb.SetEx(context.Background(), samlRequestPrefix+state, req.ID, samlRequestTTL).Err(); err != nil {
		t.Fatal(err)
	}
	u, err := req.Redirect(state, sp)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	idp.idp.ServeSSO(rec, httptest.NewRequest(http.MethodGet, u.String(), nil))
	form := url.Values{}
	for _, m := range formValue.FindAllStringSubmatch(rec.Body.String(), -1) {
		form.Set(m[1], html.UnescapeString(m[2]))
	}
	if form.Get("SAMLResponse") == "" || form.Get("RelayState") != state {
		t.Fatalf("IdP 가 응답 폼을 내지 않았다: %d %s", rec.Code, rec.Body.String())
	}
	return form
}

func acs(t *testing.T, s service, cfg *samlConfig, form url.Values, cookie string) (*saml.Assertion, error) {
	t.Helper()
	_, acsURL := s.samlURLs()
	r := httptest.NewRequest(http.MethodPost, acsURL, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: samlStateCookie, Value: cookie})
	}
	if err := r.ParseForm(); err != nil {
		t.Fatal(err)
	}
	return s.samlAssertion(context.Background(), r, cfg)
}

func TestSAMLLoginRoundTrip(t *testing.T) {
	s, _ := testSAMLService(t)
	idp := newTestIdP(t, "https://idp.example.com")
	cfg := &samlConfig{Enabled: true, EntityID: "https://idp.example.com/metadata", SSOURL: "https://idp.example.com/sso",
		Certificate: pemOf(idp.cert)}

	form := startLogin(t, s, idp, cfg, "state-1")
	a, err := acs(t, s, cfg, form, "state-1")
	if err != nil {
		t.Fatal(err)
	}
	if email, name := samlIdentity(a); email != "alice@example.com" || name != "Alice Kim" {
		t.Fatalf("got %q %q", email, name)
	}
	// 같은 응답을 다시 보내면 (재생) 요청 ID 가 이미 쓰였다
	if _, err := acs(t, s, cfg, form, "state-1"); err == nil || !strings.Contains(err.Error(), "이미 사용") {
		t.Fatalf("재생을 받았다: %v", err)
	}
}

func TestSAMLRejects(t *testing.T) {
	s, _ := testSAMLService(t)
	idp := newTestIdP(t, "https://idp.example.com")
	cfg := &samlConfig{Enabled: true, EntityID: "https://idp.example.com/metadata", SSOURL: "https://idp.example.com/sso",
		Certificate: pemOf(idp.cert)}
	reject := func(name string, form url.Values, cookie string, c *samlConfig) {
		t.Helper()
		if a, err := acs(t, s, c, form, cookie); err == nil {
			t.Fatalf("%s: 받았다 (%v)", name, a.Subject.NameID.Value)
		}
	}

	reject("다른 브라우저 (쿠키 없음)", startLogin(t, s, idp, cfg, "st-a"), "", cfg)
	reject("다른 브라우저 (쿠키 다름)", startLogin(t, s, idp, cfg, "st-b"), "st-other", cfg)

	// 다른 요청에 대한 응답: A 의 응답을 B 의 state 로
	formA := startLogin(t, s, idp, cfg, "st-c")
	formB := startLogin(t, s, idp, cfg, "st-d")
	formA.Set("RelayState", "st-d")
	reject("다른 요청의 응답", formA, "st-d", cfg)
	_ = formB

	// 다른 IdP 키로 서명한 응답
	other := newTestIdP(t, "https://idp.example.com")
	cfgOther := *cfg
	cfgOther.Certificate = pemOf(other.cert)
	form := startLogin(t, s, other, &cfgOther, "st-e")
	reject("등록하지 않은 IdP 인증서", form, "st-e", cfg)

	// 서명 뒤 내용을 바꾼 응답
	form = startLogin(t, s, idp, cfg, "st-f")
	raw, _ := base64.StdEncoding.DecodeString(form.Get("SAMLResponse"))
	form.Set("SAMLResponse", base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(string(raw), "alice@example.com", "admin@example.com"))))
	reject("바꾼 응답", form, "st-f", cfg)

	// 다른 Issuer (설정한 IdP Entity ID 가 아니다)
	form = startLogin(t, s, idp, cfg, "st-g")
	cfgIssuer := *cfg
	cfgIssuer.EntityID = "https://evil.example.com/metadata"
	reject("다른 Issuer", form, "st-g", &cfgIssuer)

	// 만료된 응답: IdP 시계가 한 시간 전
	hourAgo := time.Now().Add(-time.Hour)
	idp.idp.Clock = dsig.NewFakeClockAt(hourAgo)
	form = startLoginAt(t, s, idp, cfg, "st-h", hourAgo)
	reject("만료", form, "st-h", cfg)
	idp.idp.Clock = nil

	// 서명이 없는 응답
	form = startLogin(t, s, idp, cfg, "st-i")
	raw, _ = base64.StdEncoding.DecodeString(form.Get("SAMLResponse"))
	unsigned := regexp.MustCompile(`(?s)<ds:Signature.*?</ds:Signature>`).ReplaceAllString(string(raw), "")
	form.Set("SAMLResponse", base64.StdEncoding.EncodeToString([]byte(unsigned)))
	reject("서명 없음", form, "st-i", cfg)
}

func TestSAMLIdentityAndCertificateForms(t *testing.T) {
	a := &saml.Assertion{Subject: &saml.Subject{NameID: &saml.NameID{Format: string(saml.PersistentNameIDFormat), Value: "f81d4fae"}},
		AttributeStatements: []saml.AttributeStatement{{Attributes: []saml.Attribute{
			{Name: "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress", Values: []saml.AttributeValue{{Value: "bob@example.com"}}},
			{Name: "http://schemas.microsoft.com/identity/claims/displayname", Values: []saml.AttributeValue{{Value: "Bob"}}},
		}}}}
	if email, name := samlIdentity(a); email != "bob@example.com" || name != "Bob" {
		t.Fatalf("Entra ID 속성: %q %q", email, name)
	}
	a = &saml.Assertion{Subject: &saml.Subject{NameID: &saml.NameID{Value: "carol@example.com"}}}
	if email, name := samlIdentity(a); email != "carol@example.com" || name != "carol" {
		t.Fatalf("NameID 만: %q %q", email, name)
	}

	idp := newTestIdP(t, "https://idp.example.com")
	bare := base64.StdEncoding.EncodeToString(idp.cert.Raw)
	wrapped := ""
	for i := 0; i < len(bare); i += 64 {
		wrapped += bare[i:min(i+64, len(bare))] + "\n"
	}
	for name, raw := range map[string]string{"PEM": pemOf(idp.cert), "base64": bare, "줄바꿈 base64": wrapped} {
		if c, err := parseCertificate(raw); err != nil || !c.Equal(idp.cert) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if _, err := parseCertificate("CERT"); err == nil {
		t.Fatal("CERT 를 받았다")
	}
}

func TestSPMetadata(t *testing.T) {
	s, _ := testSAMLService(t)
	out, err := s.spMetadata("")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`entityID="https://osi.example.com/api/v1/auth/saml/metadata"`,
		`Location="https://osi.example.com/api/v1/auth/saml/acs"`, `WantAssertionsSigned="true"`,
		`urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST`, defaultNameIDFormat} {
		if !strings.Contains(string(out), want) {
			t.Fatalf("메타데이터에 %s 가 없다:\n%s", want, out)
		}
	}
}
