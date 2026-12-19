package auth

import (
	"context"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"encoding/xml"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/crewjam/saml"
	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
)

// SAML 2.0 SP (SP-initiated, HTTP-Redirect 로 요청하고 HTTP-POST 로 응답을 받는다). Python 판은 동작하지 않았다:
// 웹은 GET /saml/login 을 부르는데 POST 만 있었고, ACS 는 사용자를 만들지도 화이트리스트·OTP 를 보지도 않고 토큰 JSON 을 냈다.
//
// 응답 검증은 crewjam/saml 이 한다: IdP 인증서 서명(Response 나 Assertion), Issuer, Destination·Recipient(ACS),
// Audience(SP Entity ID), 시각(NotBefore·NotOnOrAfter), InResponseTo. InResponseTo 는 로그인을 시작할 때 Redis 에 둔
// 요청 ID 하나만 받고(GETDEL 로 한 번만), 그 요청을 시작한 브라우저의 쿠키와 RelayState 가 같아야 한다. 여러 인스턴스 중
// 어디로 돌아와도 된다. IdP 가 먼저 보내는 응답(IdP-initiated), 암호화된 Assertion, 로그아웃(SLO), 요청 서명은 하지 않는다.

const (
	samlRequestPrefix = "saml_request:"
	samlRequestTTL    = 10 * time.Minute
	samlStateCookie   = "osi_saml_state"
	samlPath          = "/api/v1/auth/saml"
)

// samlURLs 는 IdP 에 등록하는 이 서비스의 주소다 (gateway 주소 아래).
func (s service) samlURLs() (entityID, acs string) {
	base := strings.TrimRight(s.cfg.gatewayBaseURL, "/")
	return base + samlPath + "/metadata", base + samlPath + "/acs"
}

// parseCertificate 는 IdP 서명 인증서다: PEM 이나 IdP 화면이 흔히 보여 주는 base64 DER.
func parseCertificate(raw string) (*x509.Certificate, error) {
	raw = strings.TrimSpace(raw)
	der := []byte(nil)
	if block, _ := pem.Decode([]byte(raw)); block != nil {
		der = block.Bytes
	} else {
		var err error
		if der, err = base64.StdEncoding.DecodeString(strings.Join(strings.Fields(raw), "")); err != nil {
			return nil, err
		}
	}
	return x509.ParseCertificate(der)
}

// validSSOURL 은 IdP 로그인 주소다: http(s) 절대 주소.
func validSSOURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != ""
}

// serviceProvider 는 설정으로 crewjam/saml SP 를 만든다. IdP 메타데이터는 설정의 Entity ID·SSO URL·인증서로 만든다.
func (s service) serviceProvider(cfg *samlConfig) (*saml.ServiceProvider, error) {
	cert, err := parseCertificate(cfg.Certificate)
	if err != nil {
		return nil, err
	}
	entityID, acs := s.samlURLs()
	metadataURL, err := url.Parse(entityID)
	if err != nil {
		return nil, err
	}
	acsURL, err := url.Parse(acs)
	if err != nil {
		return nil, err
	}
	idp := &saml.EntityDescriptor{EntityID: cfg.EntityID, IDPSSODescriptors: []saml.IDPSSODescriptor{{
		SSODescriptor: saml.SSODescriptor{RoleDescriptor: saml.RoleDescriptor{
			ProtocolSupportEnumeration: "urn:oasis:names:tc:SAML:2.0:protocol",
			KeyDescriptors: []saml.KeyDescriptor{{Use: "signing", KeyInfo: saml.KeyInfo{X509Data: saml.X509Data{
				X509Certificates: []saml.X509Certificate{{Data: base64.StdEncoding.EncodeToString(cert.Raw)}}}}}},
		}},
		SingleSignOnServices: []saml.Endpoint{{Binding: saml.HTTPRedirectBinding, Location: cfg.SSOURL}},
	}}}
	return &saml.ServiceProvider{EntityID: entityID, MetadataURL: *metadataURL, AcsURL: *acsURL, IDPMetadata: idp,
		AuthnNameIDFormat: saml.NameIDFormat(or(cfg.NameIDFormat, defaultNameIDFormat))}, nil
}

// spMetadata 는 IdP 에 줄 SP 메타데이터다. IdP 설정 전에도 낸다 (IdP 에 먼저 등록해야 IdP 인증서를 받는다).
func (s service) spMetadata(nameIDFormat string) ([]byte, error) {
	entityID, acs := s.samlURLs()
	metadataURL, _ := url.Parse(entityID)
	acsURL, _ := url.Parse(acs)
	sp := saml.ServiceProvider{EntityID: entityID, MetadataURL: *metadataURL, AcsURL: *acsURL,
		AuthnNameIDFormat: saml.NameIDFormat(or(nameIDFormat, defaultNameIDFormat)), MetadataValidDuration: 7 * 24 * time.Hour}
	out, err := xml.MarshalIndent(sp.Metadata(), "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), out...), nil
}

// samlIdentity 는 Assertion 의 이메일과 이름이다. 이메일은 NameID 가 이메일이면 그것, 아니면 email 속성
// (Entra ID·ADFS 의 claims URI 포함). 이름은 displayName·cn·name 속성, 없으면 이메일 앞부분 (Python 과 같다).
func samlIdentity(a *saml.Assertion) (email, name string) {
	attr := func(names ...string) string {
		for _, st := range a.AttributeStatements {
			for _, at := range st.Attributes {
				for _, n := range names {
					if (strings.EqualFold(at.Name, n) || strings.EqualFold(at.FriendlyName, n)) && len(at.Values) > 0 &&
						strings.TrimSpace(at.Values[0].Value) != "" {
						return strings.TrimSpace(at.Values[0].Value)
					}
				}
			}
		}
		return ""
	}
	if a.Subject != nil && a.Subject.NameID != nil {
		nameID := strings.TrimSpace(a.Subject.NameID.Value)
		if a.Subject.NameID.Format == string(saml.EmailAddressNameIDFormat) || strings.Contains(nameID, "@") {
			email = nameID
		}
	}
	if email == "" {
		email = attr("email", "mail", "emailAddress", "http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress")
	}
	name = attr("displayName", "cn", "name", "http://schemas.microsoft.com/identity/claims/displayname")
	if name == "" {
		name, _, _ = strings.Cut(email, "@")
	}
	return email, name
}

func (s service) samlConfigOr404(w http.ResponseWriter, r *http.Request) (*samlConfig, authSettings, bool) {
	a, err := s.st.loadAuthSettings(r.Context())
	if err != nil {
		s.fail(w, err)
		return nil, a, false
	}
	if !a.samlEnabled() {
		httpapi.Detail(w, http.StatusNotFound, "SAML SSO가 활성화되지 않았습니다.")
		return nil, a, false
	}
	return a.SAML, a, true
}

func (s service) samlStateCookie(w http.ResponseWriter, value string, maxAge int) {
	// IdP 가 다른 사이트에서 POST 로 돌려보내므로 SameSite=None (Secure 가 필요하다)
	http.SetCookie(w, &http.Cookie{Name: samlStateCookie, Value: value, Path: samlPath, Domain: s.cfg.cookieDomain, MaxAge: maxAge,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteNoneMode})
}

// errSAML 은 웹 로그인 화면에 보일 이유다. 자세한 이유는 로그에만 남긴다.
type errSAML string

func (e errSAML) Error() string { return string(e) }

// samlAssertion 은 ACS 로 온 응답을 확인한다: 이 브라우저가 시작한 요청인지, 그 요청에 대한 응답인지(한 번만), 서명 등.
func (s service) samlAssertion(ctx context.Context, r *http.Request, cfg *samlConfig) (*saml.Assertion, error) {
	state := r.PostForm.Get("RelayState")
	cookie, err := r.Cookie(samlStateCookie)
	if state == "" || err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(state)) != 1 {
		return nil, errSAML("로그인 요청을 시작한 브라우저가 아닙니다. 다시 로그인하세요.")
	}
	requestID, err := s.rdb.GetDel(ctx, samlRequestPrefix+state).Result()
	if errors.Is(err, redis.Nil) {
		return nil, errSAML("로그인 요청이 만료되었거나 이미 사용되었습니다. 다시 로그인하세요.")
	}
	if err != nil {
		return nil, err
	}
	sp, err := s.serviceProvider(cfg)
	if err != nil {
		return nil, err
	}
	raw, err := base64.StdEncoding.DecodeString(r.PostForm.Get("SAMLResponse"))
	if err != nil {
		return nil, errSAML("SAML 응답을 읽을 수 없습니다.")
	}
	// HTTP-POST 만 받는다 (ParseResponse 는 artifact·SimpleSign 도 받는다). 서명이 없으면 거절한다
	assertion, err := sp.ParseXMLResponse(raw, []string{requestID}, sp.AcsURL)
	if err != nil {
		var invalid *saml.InvalidResponseError
		if errors.As(err, &invalid) {
			s.log.Warn("SAML 응답 검증 실패", "error", invalid.PrivateErr)
		} else {
			s.log.Warn("SAML 응답 검증 실패", "error", err)
		}
		return nil, errSAML("SAML 응답을 확인하지 못했습니다. 관리자에게 문의하세요.")
	}
	return assertion, nil
}

func (s service) samlRoutes(mux *http.ServeMux) {
	login := func(w http.ResponseWriter, r *http.Request) {
		cfg, _, ok := s.samlConfigOr404(w, r)
		if !ok {
			return
		}
		sp, err := s.serviceProvider(cfg)
		if err != nil {
			s.fail(w, err)
			return
		}
		req, err := sp.MakeAuthenticationRequest(cfg.SSOURL, saml.HTTPRedirectBinding, saml.HTTPPostBinding)
		if err != nil {
			s.fail(w, err)
			return
		}
		state := randomURLSafe(32)
		if err := s.rdb.SetEx(r.Context(), samlRequestPrefix+state, req.ID, samlRequestTTL).Err(); err != nil {
			s.fail(w, err)
			return
		}
		u, err := req.Redirect(state, sp)
		if err != nil {
			s.fail(w, err)
			return
		}
		s.samlStateCookie(w, state, int(samlRequestTTL/time.Second))
		// 웹은 authorization_url 을 읽는다 (Google 과 같다). sso_url 은 예전 POST 응답의 키
		httpapi.JSON(w, http.StatusOK, struct {
			AuthorizationURL string `json:"authorization_url"`
			SSOURL           string `json:"sso_url"`
			State            string `json:"state"`
		}{u.String(), u.String(), state})
	}
	mux.HandleFunc("GET "+samlPath+"/login", login)
	mux.HandleFunc("POST "+samlPath+"/login", login)

	mux.HandleFunc("POST "+samlPath+"/acs", func(w http.ResponseWriter, r *http.Request) {
		front := s.cfg.frontendFromCORS()
		deny := func(status int, detail string) {
			redirect(w, front+"/auth/callback?"+query("error", detail))
		}
		a, err := s.st.loadAuthSettings(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		if !a.samlEnabled() {
			deny(http.StatusNotFound, "SAML SSO가 활성화되지 않았습니다.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		if err := r.ParseForm(); err != nil {
			deny(http.StatusBadRequest, "SAML 응답을 읽을 수 없습니다.")
			return
		}
		s.samlStateCookie(w, "", -1) // 성공이든 실패든 한 번 쓴 쿠키는 지운다
		assertion, err := s.samlAssertion(r.Context(), r, a.SAML)
		var reason errSAML
		if errors.As(err, &reason) {
			deny(http.StatusUnauthorized, string(reason))
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		email, name := samlIdentity(assertion)
		if !strings.Contains(email, "@") {
			s.log.Warn("SAML Assertion 에 이메일이 없다 (NameID 도 email 속성도 아니다)")
			deny(http.StatusUnauthorized, "SAML 응답에 이메일이 없습니다. IdP 의 NameID 를 이메일로 설정하세요.")
			return
		}
		s.externalLogin(w, r, "saml", email, name, a, deny)
	})

	metadata := func(w http.ResponseWriter, r *http.Request) {
		a := s.settingsOrDefault(r.Context())
		format := ""
		if a.SAML != nil {
			format = a.SAML.NameIDFormat
		}
		out, err := s.spMetadata(format)
		if err != nil {
			s.fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/xml")
		w.Write(out)
	}
	mux.HandleFunc("GET "+samlPath+"/metadata", metadata)
	mux.HandleFunc("POST "+samlPath+"/metadata", metadata)

	mux.HandleFunc("GET /api/v1/admin/auth/saml/service-provider", func(w http.ResponseWriter, r *http.Request) {
		entityID, acs := s.samlURLs()
		httpapi.JSON(w, http.StatusOK, struct {
			EntityID    string `json:"entity_id"`
			ACSURL      string `json:"acs_url"`
			MetadataURL string `json:"metadata_url"`
		}{entityID, acs, entityID})
	})
}
