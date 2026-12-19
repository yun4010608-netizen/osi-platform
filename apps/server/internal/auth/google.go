package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
	"osi/internal/mysql"
)

// Google 로그인 (Python auth/google_oauth.py, routes/auth.py google_login·google_callback).

const (
	oauthStatePrefix = "oauth_state:"
	oauthStateTTL    = 10 * time.Minute
)

// googleEndpoints 는 Google OAuth 주소다. 테스트만 바꾼다.
type googleEndpoints struct{ auth, token, userinfo string }

var google = googleEndpoints{
	auth:     "https://accounts.google.com/o/oauth2/v2/auth",
	token:    "https://oauth2.googleapis.com/token",
	userinfo: "https://www.googleapis.com/oauth2/v2/userinfo",
}

// query 는 Python urlencode 다: 넣은 순서 그대로 (url.Values.Encode 는 키를 정렬한다).
func query(pairs ...string) string {
	parts := make([]string, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		parts = append(parts, url.QueryEscape(pairs[i])+"="+url.QueryEscape(pairs[i+1]))
	}
	return strings.Join(parts, "&")
}

// redirect 는 Starlette RedirectResponse(302) 다: 본문 없이 Location 만.
func redirect(w http.ResponseWriter, location string) {
	w.Header().Set("Location", location)
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusFound)
}

// googleRedirectURI 는 gateway 의 콜백 경로다. Python 은 /api 가 빠진 /v1/auth/google/callback 이라 gateway 가 401 을 냈다.
func (s service) googleRedirectURI() string {
	return strings.TrimRight(s.cfg.gatewayBaseURL, "/") + "/api/v1/auth/google/callback"
}

// googleConfigOr404 는 DB 의 설정을 읽는다. Python 은 인스턴스 메모리의 프로바이더를 먼저 봐서, 다른 인스턴스에서
// 끈 뒤에도 그 인스턴스가 다시 읽을 때까지 로그인을 받았다.
func (s service) googleConfigOr404(w http.ResponseWriter, r *http.Request) (*googleConfig, authSettings, bool) {
	a, err := s.st.loadAuthSettings(r.Context())
	if err != nil {
		s.fail(w, err)
		return nil, a, false
	}
	if !a.googleEnabled() {
		httpapi.Detail(w, http.StatusNotFound, "Google OAuth가 활성화되지 않았습니다.")
		return nil, a, false
	}
	return a.Google, a, true
}

// googleUser 는 Google 이 알려 준 사용자다.
type googleUser struct {
	Email         string `json:"email"`
	Name          string `json:"name"`
	VerifiedEmail bool   `json:"verified_email"`
}

// errGoogle 은 Google 이 실패를 돌려준 경우다 (Python 은 502).
type errGoogle struct {
	status int
	detail string
}

func (e errGoogle) Error() string { return e.detail }

func (s service) googleProfile(ctx context.Context, cfg *googleConfig, code string) (googleUser, error) {
	client := &http.Client{Timeout: 5 * time.Second} // httpx 기본값
	form := url.Values{"code": {code}, "client_id": {cfg.ClientID}, "client_secret": {cfg.ClientSecret},
		"redirect_uri": {s.googleRedirectURI()}, "grant_type": {"authorization_code"}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, google.token, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := client.Do(req)
	if err != nil {
		return googleUser{}, err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	if err != nil {
		return googleUser{}, err
	}
	if resp.StatusCode != http.StatusOK {
		s.log.Error(fmt.Sprintf("Google 토큰 교환 실패: status=%d, body=%s, redirect_uri=%s", resp.StatusCode, head(string(body), 500),
			s.googleRedirectURI()))
		return googleUser{}, errGoogle{http.StatusBadGateway, fmt.Sprintf("Google 토큰 교환 실패: %d", resp.StatusCode)}
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &token); err != nil {
		return googleUser{}, err
	}
	if token.AccessToken == "" {
		return googleUser{}, errGoogle{http.StatusBadGateway, "Google 토큰 교환에 실패했습니다."}
	}
	req, _ = http.NewRequestWithContext(ctx, http.MethodGet, google.userinfo, nil)
	req.Header.Set("Authorization", "Bearer "+token.AccessToken)
	if resp, err = client.Do(req); err != nil {
		return googleUser{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return googleUser{}, errGoogle{http.StatusBadGateway, "Google 사용자 정보 조회에 실패했습니다."}
	}
	var u googleUser
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&u); err != nil {
		return googleUser{}, err
	}
	return u, nil
}

// whitelisted 는 Python EmailWhitelistValidator.validate 다: 비면 모두, "@도메인" 은 끝이 같으면, 나머지는 같으면.
func whitelisted(email string, list []string) bool {
	if len(list) == 0 {
		return true
	}
	email = strings.ToLower(strings.TrimSpace(email))
	for _, entry := range list {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if strings.HasPrefix(entry, "@") && strings.HasSuffix(email, entry) || email == entry {
			return true
		}
	}
	return false
}

// externalAccount 는 이메일의 사용자를 찾고, 없으면 viewer 로 만든다 (비밀번호 없음). 동시에 처음 들어오면 한쪽이
// 유일 키에 걸려 다시 읽는다 (Python 은 500).
func (s service) externalAccount(ctx context.Context, provider, email, name string) (*userRow, error) {
	for attempt := 0; attempt < 2; attempt++ {
		u, err := s.st.userByEmail(ctx, email)
		if err != nil || u != nil {
			return u, err
		}
		username, err := s.st.insertUser(ctx, email, name, "viewer", "", provider, false)
		if errors.Is(err, errEmailTaken) || mysql.Duplicate(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		s.log.Info(fmt.Sprintf("%s 사용자 자동 등록: email=%s, username=%s", map[string]string{"google": "OAuth", "saml": "SAML"}[provider],
			email, username))
	}
	return s.st.userByEmail(ctx, email)
}

func (s service) googleRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/google/login", func(w http.ResponseWriter, r *http.Request) {
		cfg, _, ok := s.googleConfigOr404(w, r)
		if !ok {
			return
		}
		state := randomURLSafe(32)
		if err := s.rdb.SetEx(r.Context(), oauthStatePrefix+state, "1", oauthStateTTL).Err(); err != nil {
			s.fail(w, err)
			return
		}
		authURL := google.auth + "?" + query("client_id", cfg.ClientID, "redirect_uri", s.googleRedirectURI(), "response_type", "code",
			"scope", "openid email profile", "state", state, "access_type", "offline", "prompt", "consent")
		httpapi.JSON(w, http.StatusOK, struct {
			AuthorizationURL string `json:"authorization_url"`
			State            string `json:"state"`
		}{authURL, state})
	})

	mux.HandleFunc("GET /api/v1/auth/google/callback", func(w http.ResponseWriter, r *http.Request) {
		cfg, settings, ok := s.googleConfigOr404(w, r)
		if !ok {
			return
		}
		ctx := r.Context()
		state := r.URL.Query().Get("state")
		if state == "" {
			httpapi.Detail(w, http.StatusForbidden, "인증 요청이 유효하지 않습니다")
			return
		}
		// 한 번만 쓴다: 읽고 지우기를 한 명령으로 (Python 은 GET 뒤 DELETE 라 동시에 오면 둘 다 통과했다)
		if err := s.rdb.GetDel(ctx, oauthStatePrefix+state).Err(); errors.Is(err, redis.Nil) {
			httpapi.Detail(w, http.StatusForbidden, "인증 요청이 유효하지 않습니다")
			return
		} else if err != nil {
			s.fail(w, err)
			return
		}
		code := r.URL.Query().Get("code")
		if code == "" {
			httpapi.Detail(w, http.StatusBadRequest, "인증 코드가 없습니다.")
			return
		}
		profile, err := s.googleProfile(ctx, cfg, code)
		var gerr errGoogle
		if errors.As(err, &gerr) {
			httpapi.Detail(w, gerr.status, gerr.detail)
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		// Python 은 확인되지 않은 이메일도 받아, 남의 이메일로 만든 Google 계정이 그 사용자로 들어올 수 있었다
		if !profile.VerifiedEmail || profile.Email == "" {
			httpapi.Detail(w, http.StatusForbidden, "Google 계정의 이메일이 확인되지 않았습니다.")
			return
		}
		email := profile.Email
		if len(cfg.AllowedDomains) > 0 {
			domain := ""
			if i := strings.LastIndex(email, "@"); i >= 0 {
				domain = email[i+1:]
			}
			if !contains(cfg.AllowedDomains, domain) {
				httpapi.Detail(w, http.StatusForbidden, fmt.Sprintf("도메인 '%s'은(는) 허용되지 않습니다.", domain))
				return
			}
		}
		s.externalLogin(w, r, "google", email, profile.Name, settings, func(status int, detail string) { httpapi.Detail(w, status, detail) })
	})
}

// externalLogin 은 Google·SAML 이 확인한 이메일로 들어오게 한다: 화이트리스트, 사용자 찾기·만들기, 비활성 거절, 이름 갱신,
// 팀, OTP 화면 또는 토큰·쿠키, 그리고 웹 /auth/callback 으로. deny 는 거절을 알리는 방식이다 (Google 은 Python 과 같은
// JSON, SAML 은 IdP 에서 POST 로 온 브라우저라 웹 로그인 화면으로 돌려보낸다).
func (s service) externalLogin(w http.ResponseWriter, r *http.Request, provider, email, name string, settings authSettings,
	deny func(status int, detail string)) {
	ctx, ip, userAgent := r.Context(), clientIP(r), or(r.Header.Get("User-Agent"), "unknown")
	if !whitelisted(email, settings.EmailWhitelist) {
		s.audit(true, "whitelist_rejection", "email", email, "ip", ip)
		deny(http.StatusForbidden, "허용되지 않은 이메일입니다. 관리자에게 문의하세요")
		return
	}
	u, err := s.externalAccount(ctx, provider, email, name)
	if err != nil || u == nil {
		s.fail(w, errors.Join(err, errors.New(provider+" 사용자를 만들지 못했다")))
		return
	}
	// Python 은 비활성 사용자도 Google 로는 들어왔다 (비활성화가 로컬 로그인만 막았다)
	if u.isActive.Valid && !u.isActive.Bool {
		s.audit(true, "login_failure", "reason", "inactive", "identifier", email, "ip", ip)
		deny(http.StatusForbidden, "비활성화된 계정입니다. 관리자에게 문의하세요")
		return
	}
	if u.name != name {
		if _, err := s.st.exec(ctx, "UPDATE auth_users SET name = ? WHERE id = ?", name, u.id); err != nil {
			s.fail(w, err)
			return
		}
	}
	info := userInfo{email: email, name: name, provider: provider, roles: []string{u.role}}
	if info, err = s.withTeams(ctx, info, u.username, u.email); err != nil {
		s.fail(w, err)
		return
	}
	front := s.cfg.frontendFromCORS()
	// OTP 를 쓰는 사용자는 OTP 화면으로. Python 은 처음 들어온 사용자(방금 만든 행)는 OTP 없이 토큰을 줬다
	if boolOr(u.otpEnabled, false) {
		needsSetup := u.otpSecret.String == "" || !boolOr(u.otpVerified, false)
		s.audit(false, "login_success", "email", email, "provider", provider, "ip", ip, "user_agent", userAgent)
		redirect(w, front+"/auth/callback?"+query("otp_required", "true", "otp_setup_required", strconv.FormatBool(needsSetup),
			"otp_token", s.sign.otp(info)))
		return
	}
	pair := s.issue(ctx, info)
	s.audit(false, "login_success", "email", email, "provider", provider, "ip", ip, "user_agent", userAgent)
	s.setAuthCookies(w, pair.refresh)
	redirect(w, front+"/auth/callback?"+query("access_token", pair.access, "expires_in", strconv.Itoa(pair.expiresIn)))
}
