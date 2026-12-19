package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
	"github.com/redis/go-redis/v9"
	"golang.org/x/crypto/bcrypt"

	"osi/internal/httpapi"
	"osi/internal/pytime"
)

const (
	refreshCookie = "osi_refresh_token"
	csrfCookie    = "osi_csrf_token"
	gracePeriod   = 10 * time.Second
	// rotatingMark 는 회전에서 이긴 요청이 유예 캐시를 쓰기 전까지 블랙리스트에 두는 값이다 (그 밖의 블랙리스트 값은 "1")
	rotatingMark = "rotating"
	otpIssuer    = "OSI Platform"
)

// 응답 본문 (필드 순서는 Python dict 와 같다)
type tokenBody struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
	ExpiresIn   int    `json:"expires_in"`
}

type userBody struct {
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Role     string `json:"role"`
}

type teamBody struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	TeamRole string `json:"team_role"`
}

// fail 은 auth 의 전역 예외 처리기와 같다 (Python 은 500 을 JSON 으로 낸다).
func (s service) fail(w http.ResponseWriter, err error) {
	s.log.Error("처리되지 않은 예외: " + err.Error())
	httpapi.Detail(w, http.StatusInternalServerError, "내부 서버 오류가 발생했습니다.")
}

func bearer(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		return "", false
	}
	parts := strings.Split(h, " ")
	return parts[1], true
}

func clientIP(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return "unknown"
}

func randomURLSafe(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func boolOr(b sql.NullBool, def bool) bool {
	if !b.Valid {
		return def
	}
	return b.Bool
}

// nullable 은 Python 이 None 을 그대로 내는 값이다 (JSON null).
func nullable(valid, value bool) *bool {
	if !valid {
		return nil
	}
	return &value
}

// audit 은 Python AuditLogger 다: 구조화 로그 한 줄 (event_type, timestamp, 그 밖의 필드).
func (s service) audit(warning bool, event string, kv ...any) {
	args := append([]any{"event_type", event, "timestamp", pytime.IsoFormat(time.Now().UTC())}, kv...)
	if warning {
		s.log.Warn("audit_event", args...)
	} else {
		s.log.Info("audit_event", args...)
	}
}

func (s service) setAuthCookies(w http.ResponseWriter, refresh string) {
	for _, c := range []*http.Cookie{
		{Name: refreshCookie, Value: refresh, HttpOnly: true},
		{Name: csrfCookie, Value: randomURLSafe(32)},
	} {
		c.Secure, c.SameSite, c.Path, c.Domain = true, http.SameSiteNoneMode, "/", s.cfg.cookieDomain
		http.SetCookie(w, c)
	}
}

func (s service) deleteAuthCookies(w http.ResponseWriter) {
	for _, name := range []string{refreshCookie, csrfCookie} {
		http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", Domain: s.cfg.cookieDomain, MaxAge: -1,
			Expires: time.Unix(0, 0), SameSite: http.SameSiteLaxMode})
	}
}

// settingsOrDefault 는 Python get_auth_settings 다: 읽지 못하면 기본값.
func (s service) settingsOrDefault(ctx context.Context) authSettings {
	a, err := s.st.loadAuthSettings(ctx)
	if err != nil {
		s.log.Warn("인증 설정 조회 실패, 기본 설정 사용: " + err.Error())
	}
	return a
}

// issue 는 DB 의 세션 설정(액세스 분·리프레시 일)으로 토큰 쌍을 만든다 (create_token_pair_with_settings).
func (s service) issue(ctx context.Context, u userInfo) tokenPair {
	a := s.settingsOrDefault(ctx)
	v, err := s.tokenVersion(ctx, u.email)
	if err != nil {
		s.log.Warn("토큰 버전 조회 실패, 0 으로 발급: " + err.Error())
	}
	u.tokenVersion = v
	return s.sign.pair(u, a.SessionTimeoutMinutes, a.RefreshTokenExpireDays)
}

// withTeams 는 사용자 이름·이메일로 팀과 관리 팀을 채운다 (JWT teams·admin_teams 클레임).
func (s service) withTeams(ctx context.Context, u userInfo, identities ...string) (userInfo, error) {
	teams, err := s.st.teams(ctx)
	if err != nil {
		return u, err
	}
	resolved := userTeams(teams, identities...)
	u.teams, u.adminTeams = teamIDs(resolved, false), teamIDs(resolved, true)
	return u, nil
}

func localUser(u *userRow) userInfo {
	provider := u.provider
	if provider == "" {
		provider = "local"
	}
	return userInfo{email: u.email, name: u.name, username: u.username, provider: provider,
		mustChangePassword: boolOr(u.mustChangePassword, false), roles: []string{u.role}}
}

func checkPassword(password, hash string) bool {
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), bcryptInput(password)) == nil
}

// bcryptInput 은 앞 72바이트다 (Python passwords.py 와 같다. Go bcrypt 는 72바이트를 넘으면 거부한다).
func bcryptInput(password string) []byte {
	b := []byte(password)
	if len(b) > 72 {
		b = b[:72]
	}
	return b
}

// pyQuote 는 Python urllib.parse.quote(s, safe="") 다 (pyotp 가 provisioning URI 에 쓴다).
func pyQuote(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if 'A' <= c && c <= 'Z' || 'a' <= c && c <= 'z' || '0' <= c && c <= '9' || c == '_' || c == '.' || c == '-' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(hexByte(c)))
		}
	}
	return b.String()
}

func hexByte(c byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[c>>4], digits[c&0xf]})
}

// totpValid 는 pyotp TOTP.verify(code, valid_window=1) 다 (SHA1·6자리·30초, 앞뒤 한 칸).
func totpValid(code, secret string, now time.Time) bool {
	if code != strings.TrimSpace(code) { // pquerna 는 앞뒤 공백을 지우지만 pyotp 는 그대로 비교한다
		return false
	}
	ok, err := totp.ValidateCustom(code, secret, now, totp.ValidateOpts{Period: 30, Skew: 1, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
	return err == nil && ok
}

func (s service) blacklisted(ctx context.Context, jti string) (bool, error) {
	n, err := s.rdb.Exists(ctx, "token_blacklist:"+jti).Result()
	return n > 0, err
}

func (s service) blacklist(ctx context.Context, jti string, exp int64) error {
	ttl := max(exp-s.sign.now().Unix(), 1)
	return s.rdb.SetEx(ctx, "token_blacklist:"+jti, "1", time.Duration(ttl)*time.Second).Err()
}

// grace 는 회전한 리프레시 토큰의 결과다 (10초 동안 같은 토큰으로 다시 오면 같은 액세스 토큰을 준다).
func (s service) grace(ctx context.Context, jti string) (json.RawMessage, error) {
	data, err := s.rdb.Get(ctx, "token_grace:"+jti).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Python 은 json.dumps 기본 형식(", ")으로 저장한다. 응답은 다시 직렬화해 같은 모양으로 낸다.
	var cached tokenBody
	if json.Unmarshal(data, &cached) != nil {
		s.log.Warn("Grace Period 캐시 파싱 실패: jti=" + jti)
		return nil, nil
	}
	return json.Marshal(cached)
}

func (s service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		httpapi.JSON(w, http.StatusOK, struct {
			Status   string         `json:"status"`
			Service  string         `json:"service"`
			Services map[string]any `json:"services"`
		}{"ok", "auth-service", map[string]any{}})
	})
	s.authRoutes(mux)
	s.internalRoutes(mux)
	s.oidcRoutes(mux)
	s.adminRoutes(mux)
	s.teamRoutes(mux)
	s.apiTokenRoutes(mux)
	s.googleRoutes(mux)
	s.cliRoutes(mux)
	s.samlRoutes(mux)
	return httpapi.Router(mux)
}

func (s service) authRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/providers", func(w http.ResponseWriter, r *http.Request) {
		a := s.settingsOrDefault(r.Context())
		type provider struct {
			Name        string `json:"name"`
			DisplayName string `json:"display_name"`
			Type        string `json:"type"`
		}
		providers := []provider{}
		if a.googleEnabled() {
			providers = append(providers, provider{"google", "Google", "oauth2"})
		}
		if a.samlEnabled() {
			providers = append(providers, provider{"saml", "SAML SSO", "saml"})
		}
		httpapi.JSON(w, http.StatusOK, struct {
			Providers        []provider `json:"providers"`
			LocalAuthEnabled bool       `json:"local_auth_enabled"`
		}{providers, a.LocalAuthEnabled})
	})

	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		body, errs := httpapi.StringBody(r, httpapi.Required("username"), httpapi.Required("password"))
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		ctx, ip := r.Context(), clientIP(r)
		userAgent := or(r.Header.Get("User-Agent"), "unknown")
		if !s.settingsOrDefault(ctx).LocalAuthEnabled {
			s.audit(true, "login_failure", "reason", "local_auth_disabled", "identifier", body["username"], "ip", ip)
			httpapi.Detail(w, http.StatusForbidden, "로컬 인증이 비활성화되었습니다")
			return
		}
		u, err := s.st.user(ctx, "username = ? AND is_active = 1", body["username"])
		if err != nil {
			s.fail(w, err)
			return
		}
		if u == nil || !checkPassword(body["password"], u.passwordHash) {
			s.audit(true, "login_failure", "reason", "invalid_credentials", "identifier", body["username"], "ip", ip)
			httpapi.Detail(w, http.StatusUnauthorized, "잘못된 사용자명 또는 비밀번호입니다.")
			return
		}
		if err := s.st.touchLogin(ctx, u.id); err != nil {
			s.fail(w, err)
			return
		}
		info := localUser(u)
		info.provider = "local"
		if boolOr(u.otpEnabled, false) {
			// otp_secret 이 없거나 확인 전이면 설정 화면으로
			needsSetup := u.otpSecret.String == "" || !boolOr(u.otpVerified, false)
			httpapi.JSON(w, http.StatusOK, struct {
				OTPRequired      bool   `json:"otp_required"`
				OTPSetupRequired bool   `json:"otp_setup_required"`
				OTPToken         string `json:"otp_token"`
				User             struct {
					Username string `json:"username"`
					Name     string `json:"name"`
					Email    string `json:"email"`
				} `json:"user"`
			}{true, needsSetup, s.sign.otp(info), struct {
				Username string `json:"username"`
				Name     string `json:"name"`
				Email    string `json:"email"`
			}{u.username, u.name, u.email}})
			return
		}
		if info, err = s.withTeams(ctx, info, body["username"], u.email); err != nil {
			s.fail(w, err)
			return
		}
		pair := s.issue(ctx, info)
		s.audit(false, "login_success", "email", u.email, "provider", "local", "ip", ip, "user_agent", userAgent)
		s.setAuthCookies(w, pair.refresh)
		httpapi.JSON(w, http.StatusOK, struct {
			tokenBody
			MustChangePassword *bool    `json:"must_change_password"`
			User               userBody `json:"user"`
		}{tokenBody{pair.access, "bearer", pair.expiresIn}, nullable(u.mustChangePassword.Valid, u.mustChangePassword.Bool),
			userBody{u.username, u.name, u.email, u.role}})
	})

	mux.HandleFunc("POST /api/v1/auth/token/refresh", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		invalid := func() {
			httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않거나 만료된 리프레시 토큰입니다.")
		}
		cookie, err := r.Cookie(refreshCookie)
		if err != nil || cookie.Value == "" {
			invalid()
			return
		}
		// CSRF (double submit): 헤더와 쿠키가 모두 있고 같아야 한다
		header, csrf := r.Header.Get("X-CSRF-Token"), ""
		if c, err := r.Cookie(csrfCookie); err == nil {
			csrf = c.Value
		}
		if header == "" || csrf == "" || subtle.ConstantTimeCompare([]byte(header), []byte(csrf)) != 1 {
			httpapi.Detail(w, http.StatusForbidden, "CSRF 검증 실패")
			return
		}
		raw := s.sign.signedClaims(cookie.Value)
		if raw == nil {
			invalid()
			return
		}
		oldJTI, oldExp := claim(raw, "jti"), claimInt(raw, "exp")
		// 이미 막힌 토큰: 회전하는 중이면(이긴 요청이 아직 유예 캐시를 쓰기 전) 캐시를 잠깐 기다리고, 아니면 캐시만 본다.
		// 예전에는 기다리지 않아, 동시에 온 갱신 하나가 그 틈에 401 을 받아 그 탭이 로그아웃됐다
		if mark, err := s.rdb.Get(ctx, "token_blacklist:"+oldJTI).Result(); err == nil {
			s.replyGrace(w, ctx, oldJTI, mark == rotatingMark)
			return
		} else if !errors.Is(err, redis.Nil) {
			s.fail(w, err)
			return
		}
		payload := s.sign.verify(cookie.Value, "refresh")
		if payload == nil {
			invalid()
			return
		}
		email, username := claim(payload, "email"), claim(payload, "username")
		// 세션을 끊은 뒤(비밀번호 변경·비활성화·역할·팀 변경) 그 전에 받은 리프레시 토큰
		if current, err := s.tokenVersion(ctx, email); err != nil {
			s.fail(w, err)
			return
		} else if claimInt(payload, "tv") < current {
			invalid()
			return
		}
		var u *userRow
		if email != "" {
			if u, err = s.st.userByEmail(ctx, email); err != nil {
				s.fail(w, err)
				return
			}
		}
		if u == nil && username != "" {
			if u, err = s.st.userByUsername(ctx, username); err != nil {
				s.fail(w, err)
				return
			}
		}
		// 삭제된 사용자, 그리고 비활성 사용자도 다시 발급하지 않는다 (Python 은 is_active 를 보지 않아 비활성화가 리프레시 만료까지 안 먹었다)
		if u == nil || !boolOr(u.isActive, false) {
			httpapi.Detail(w, http.StatusUnauthorized, "사용자를 찾을 수 없습니다. 다시 로그인해 주세요.")
			return
		}
		info := userInfo{email: or(u.email, email), name: claim(payload, "name"), username: or(u.username, username),
			provider: or(claim(payload, "provider"), "unknown"), mustChangePassword: boolOr(u.mustChangePassword, false), roles: []string{u.role}}
		if info, err = s.withTeams(ctx, info, info.username, info.email); err != nil {
			s.fail(w, err)
			return
		}
		pair := s.issue(ctx, info)
		body, _ := json.Marshal(tokenBody{pair.access, "bearer", pair.expiresIn})
		// 회전을 조건부로 잡는다: 같은 토큰으로 동시에 온 요청 중 하나만 새 쌍을 내고, 나머지는 유예 캐시의 결과를 받는다
		ttl := time.Duration(max(oldExp-s.sign.now().Unix(), 1)) * time.Second
		won, err := s.rdb.SetNX(ctx, "token_blacklist:"+oldJTI, rotatingMark, ttl).Result()
		if err != nil {
			s.fail(w, err)
			return
		}
		if !won {
			s.replyGrace(w, ctx, oldJTI, true)
			return
		}
		if err := s.rdb.SetEx(ctx, "token_grace:"+oldJTI, body, gracePeriod).Err(); err != nil {
			s.fail(w, err)
			return
		}
		s.log.Info("Grace Period 캐시 저장: jti=" + oldJTI)
		// 회전 끝: 표시를 보통 블랙리스트 값으로 (유예가 끝난 뒤 오는 요청은 기다리지 않고 401). 실패해도 새 쌍은 준다 —
		// 표시가 남으면 그 토큰으로 온 요청이 유예 캐시를 2초까지 기다릴 뿐이다
		if err := s.rdb.SetArgs(ctx, "token_blacklist:"+oldJTI, "1", redis.SetArgs{KeepTTL: true}).Err(); err != nil {
			s.log.Warn("회전 표시 정리 실패: jti=" + oldJTI + ": " + err.Error())
		}
		s.setAuthCookies(w, pair.refresh)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(body)
	})

	mux.HandleFunc("POST /api/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		ctx, email := r.Context(), "unknown"
		if token, ok := bearer(r); ok {
			if c := s.sign.signedClaims(token); c == nil {
				s.log.Warn("로그아웃 시 Access Token 디코딩 실패")
			} else {
				email = or(claim(c, "email"), "unknown")
				if jti := claim(c, "jti"); jti != "" {
					if err := s.blacklist(ctx, jti, claimInt(c, "exp")); err != nil {
						s.fail(w, err)
						return
					}
				}
			}
		}
		if cookie, err := r.Cookie(refreshCookie); err == nil && cookie.Value != "" {
			if c := s.sign.signedClaims(cookie.Value); c == nil {
				s.log.Warn("로그아웃 시 Refresh Token 디코딩 실패")
			} else {
				if email == "unknown" {
					email = or(claim(c, "email"), "unknown")
				}
				if jti := claim(c, "jti"); jti != "" {
					if err := s.blacklist(ctx, jti, claimInt(c, "exp")); err != nil {
						s.fail(w, err)
						return
					}
				}
			}
		}
		s.audit(false, "logout", "email", email)
		s.deleteAuthCookies(w)
		httpapi.JSON(w, http.StatusOK, map[string]string{"message": "로그아웃되었습니다."})
	})

	mux.HandleFunc("POST /api/v1/auth/change-password", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var body map[string]string
		if errs == nil {
			body, errs = httpapi.Strings(obj, []any{"body"}, httpapi.Required("old_password"), httpapi.Required("new_password"))
			if v, ok := obj["new_password"].(string); ok && len([]rune(v)) < 8 {
				errs = append(errs, httpapi.ValidationError{Type: "string_too_short", Loc: []any{"body", "new_password"},
					Msg: "String should have at least 8 characters", Input: v, Ctx: map[string]any{"min_length": 8}})
			}
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		token, ok := bearer(r)
		if !ok {
			httpapi.Detail(w, http.StatusUnauthorized, "인증이 필요합니다.")
			return
		}
		payload := s.sign.verify(token, "access")
		if payload == nil {
			httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않은 토큰입니다.")
			return
		}
		sub := strings.Split(claim(payload, "sub"), ":")
		username := or(claim(payload, "username"), or(sub[len(sub)-1], claim(payload, "email")))
		ctx := r.Context()
		u, err := s.st.userByUsername(ctx, username)
		if err != nil {
			s.fail(w, err)
			return
		}
		if u == nil || !checkPassword(body["old_password"], u.passwordHash) {
			httpapi.Detail(w, http.StatusBadRequest, "현재 비밀번호가 올바르지 않습니다.")
			return
		}
		hash, err := bcrypt.GenerateFromPassword(bcryptInput(body["new_password"]), 12)
		if err != nil {
			s.fail(w, err)
			return
		}
		if err := s.st.setPassword(ctx, u.id, string(hash)); err != nil {
			s.fail(w, err)
			return
		}
		// 다른 기기의 세션(훔친 리프레시 토큰 포함)을 끊는다. 이 요청에는 아래에서 올린 버전으로 새 토큰을 준다
		s.revokeSessions(ctx, "password_changed", or(u.email, u.username))
		// 새 토큰을 준다: 임시 비밀번호였다면 지금 토큰에는 "비밀번호 변경 필요" 표시가 있어 다른 API 가 막혀 있다
		info := userInfo{email: u.email, name: u.name, username: u.username, provider: "local", roles: []string{u.role}}
		if info, err = s.withTeams(ctx, info, u.username, u.email); err != nil {
			s.fail(w, err)
			return
		}
		pair := s.issue(ctx, info)
		s.setAuthCookies(w, pair.refresh)
		httpapi.JSON(w, http.StatusOK, struct {
			Message string `json:"message"`
			tokenBody
		}{"비밀번호가 변경되었습니다.", tokenBody{pair.access, "bearer", pair.expiresIn}})
	})

	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearer(r)
		if !ok {
			httpapi.Detail(w, http.StatusUnauthorized, "인증이 필요합니다.")
			return
		}
		payload := s.sign.verify(token, "access")
		if payload == nil {
			httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않은 토큰입니다.")
			return
		}
		ctx := r.Context()
		teams, err := s.st.teams(ctx)
		if err != nil {
			s.fail(w, err)
			return
		}
		type meBody struct {
			Username           string     `json:"username"`
			Name               string     `json:"name"`
			Email              string     `json:"email"`
			Role               string     `json:"role"`
			MustChangePassword *bool      `json:"must_change_password"`
			Teams              []teamBody `json:"teams"`
		}
		toBodies := func(list []map[string]string) []teamBody {
			out := []teamBody{}
			for _, t := range list {
				out = append(out, teamBody{t["id"], t["name"], t["team_role"]})
			}
			return out
		}
		username := claim(payload, "username")
		if u, err := s.st.userByUsername(ctx, username); err != nil {
			s.fail(w, err)
			return
		} else if u != nil {
			httpapi.JSON(w, http.StatusOK, meBody{u.username, u.name, u.email, u.role,
				nullable(u.mustChangePassword.Valid, u.mustChangePassword.Bool), toBodies(userTeams(teams, u.username, u.email))})
			return
		}
		// OAuth/SAML 사용자: JWT 에 username 이 없어 email(또는 username)로 DB 사용자를 찾아 팀을 푼다
		email, canonical := claim(payload, "email"), username
		if email != "" || canonical != "" {
			var u *userRow
			switch {
			case canonical != "" && email != "":
				u, err = s.st.user(ctx, "username = ? OR email = ?", canonical, email)
			case canonical != "":
				u, err = s.st.userByUsername(ctx, canonical)
			default:
				u, err = s.st.userByEmail(ctx, email)
			}
			if err != nil {
				s.fail(w, err)
				return
			}
			if u != nil {
				canonical, email = u.username, or(u.email, email)
			}
		}
		role := "viewer"
		if roles, ok := payload["roles"].([]any); ok && len(roles) > 0 {
			role, _ = roles[0].(string)
		}
		f := false
		httpapi.JSON(w, http.StatusOK, meBody{or(email, "unknown"), claim(payload, "name"), email, role, &f,
			toBodies(userTeams(teams, canonical, email))})
	})

	otpUser := func(w http.ResponseWriter, r *http.Request, token string) (*userRow, bool) {
		payload := s.sign.verify(token, "")
		if payload == nil || claim(payload, "type") != "otp_pending" {
			httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않은 OTP 토큰입니다.")
			return nil, false
		}
		u, err := s.st.otpUser(r.Context(), claim(payload, "username"), claim(payload, "email"))
		if err != nil {
			s.fail(w, err)
			return nil, false
		}
		return u, true
	}

	mux.HandleFunc("POST /api/v1/auth/otp/setup", func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearer(r)
		if !ok {
			httpapi.Detail(w, http.StatusUnauthorized, "인증이 필요합니다.")
			return
		}
		u, ok := otpUser(w, r, token)
		if !ok {
			return
		}
		if u == nil {
			httpapi.Detail(w, http.StatusNotFound, "사용자를 찾을 수 없습니다.")
			return
		}
		raw := make([]byte, 20)
		rand.Read(raw)
		secret := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
		// 확인을 마친 OTP 는 바꿀 수 없다 (otp_pending 토큰은 비밀번호만으로 받는다). 바꾸려면 관리자가 재발급한다.
		started, err := s.st.startOTP(r.Context(), u.id, secret)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !started {
			httpapi.Detail(w, http.StatusConflict, "이미 OTP가 등록되어 있습니다. 바꾸려면 관리자에게 재발급을 요청하세요.")
			return
		}
		uri := "otpauth://totp/" + pyQuote(otpIssuer) + ":" + pyQuote(u.email) + "?secret=" + secret + "&issuer=" + pyQuote(otpIssuer)
		httpapi.JSON(w, http.StatusOK, struct {
			Secret          string `json:"secret"`
			ProvisioningURI string `json:"provisioning_uri"`
			QRData          string `json:"qr_data"`
		}{secret, uri, uri})
	})

	otpCheck := func(confirm bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			body, errs := httpapi.StringBody(r, httpapi.Required("otp_token"), httpapi.Required("code"))
			if errs != nil {
				httpapi.Validation(w, errs)
				return
			}
			u, ok := otpUser(w, r, body["otp_token"])
			if !ok {
				return
			}
			if u == nil || u.otpSecret.String == "" {
				httpapi.Detail(w, http.StatusBadRequest, "OTP가 설정되지 않았습니다.")
				return
			}
			ctx := r.Context()
			if !totpValid(body["code"], u.otpSecret.String, s.sign.now()) {
				if err := s.st.otpFailed(ctx, u.id); err != nil {
					s.fail(w, err)
					return
				}
				httpapi.Detail(w, http.StatusUnauthorized, "잘못된 OTP 코드입니다.")
				return
			}
			var err error
			if confirm {
				err = s.st.otpConfirmed(ctx, u.id)
			} else {
				err = s.st.otpUsed(ctx, u.id)
			}
			if err != nil {
				s.fail(w, err)
				return
			}
			info := localUser(u)
			if info, err = s.withTeams(ctx, info, u.username, u.email); err != nil {
				s.fail(w, err)
				return
			}
			pair := s.issue(ctx, info)
			s.setAuthCookies(w, pair.refresh)
			httpapi.JSON(w, http.StatusOK, struct {
				tokenBody
				MustChangePassword bool     `json:"must_change_password"`
				User               userBody `json:"user"`
			}{tokenBody{pair.access, "bearer", pair.expiresIn}, boolOr(u.mustChangePassword, false),
				userBody{u.username, u.name, u.email, u.role}})
		}
	}
	mux.HandleFunc("POST /api/v1/auth/otp/verify", otpCheck(true))
	mux.HandleFunc("POST /api/v1/auth/otp/validate", otpCheck(false))
}

// replyGrace 는 이미 회전한 리프레시 토큰으로 온 요청에 유예 캐시의 결과를 준다. 없으면 401.
// wait 이면(같은 순간에 회전을 놓친 요청) 이긴 쪽이 캐시를 쓸 때까지 잠깐 기다린다.
func (s service) replyGrace(w http.ResponseWriter, ctx context.Context, jti string, wait bool) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		cached, err := s.grace(ctx, jti)
		if err != nil {
			s.fail(w, err)
			return
		}
		if cached != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			w.Write(cached)
			return
		}
		if !wait || time.Now().After(deadline) {
			httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않거나 만료된 리프레시 토큰입니다.")
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (s service) internalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /internal/service-token", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "service", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "purpose", Kind: httpapi.String, Default: "aws-auth-test"},
				httpapi.Spec{Name: "issuer_url", Kind: httpapi.NullableString, Default: (*string)(nil)},
				httpapi.Spec{Name: "run_state_key", Kind: httpapi.NullableString, Default: (*string)(nil)})
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		// 관리 화면의 backend 연결 테스트는 Run 과 같은 세션 태그(osi-kind=run, osi-state-key)로 시험한다
		tags := map[string]string{"osi-kind": "service"}
		if key := v["run_state_key"].(*string); key != nil && *key != "" {
			tags = map[string]string{"osi-kind": "run", "osi-state-key": *key}
		}
		issuer := ""
		if u := v["issuer_url"].(*string); u != nil {
			issuer = *u
		}
		s.replyRunToken(w, r.Context(), runTokenRequest{organizationID: "system", projectID: "internal", workspaceID: v["service"].(string),
			runID: v["purpose"].(string), audience: "aws", issuer: issuer, tags: tags}, false, func(token string, _ int) any {
			return struct {
				Token string `json:"token"`
			}{token}
		})
	})

	mux.HandleFunc("POST /internal/users/batch", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "user_ids", Kind: httpapi.StringList, Required: true})
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		users, err := s.st.usersByIDs(r.Context(), v["user_ids"].([]string))
		if err != nil {
			s.fail(w, err)
			return
		}
		type userInfoBody struct {
			ID       string `json:"id"`
			Username string `json:"username"`
			Email    string `json:"email"`
			Name     string `json:"name"`
		}
		out := []userInfoBody{}
		for _, u := range users {
			out = append(out, userInfoBody{u["id"], u["username"], u["email"], u["name"]})
		}
		httpapi.JSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("POST /internal/token/verify", func(w http.ResponseWriter, r *http.Request) {
		body, errs := httpapi.StringBody(r, httpapi.Required("token_hash"))
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		ctx, hash := r.Context(), body["token_hash"]
		result, err := s.verifyAPIToken(ctx, hash)
		if err != nil {
			s.fail(w, err)
			return
		}
		if result == nil {
			s.audit(true, "token_auth_failed", "token_hash_prefix", head(hash, 8), "reason", "invalid_or_expired")
			httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않은 API 토큰입니다")
			return
		}
		httpapi.JSON(w, http.StatusOK, result)
	})
}

type tokenVerifyBody struct {
	UserID         string   `json:"user_id"`
	Username       string   `json:"username"`
	Email          string   `json:"email"`
	Name           string   `json:"name"`
	Roles          []string `json:"roles"`
	ScopeType      string   `json:"scope_type"`
	ScopeResources []string `json:"scope_resources"`
	Teams          []string `json:"teams"`
	AdminTeams     []string `json:"admin_teams"`
}

// verifyAPIToken 은 Python TokenService.verify_token 이다: 활성·만료 전·소유자 활성일 때만, last_used_at 을 갱신한다.
func (s service) verifyAPIToken(ctx context.Context, hash string) (*tokenVerifyBody, error) {
	t, err := s.st.activeToken(ctx, hash)
	if err != nil || t == nil {
		return nil, err
	}
	now := s.st.utcnow()
	if t.expiresAt.Before(now) {
		return nil, nil
	}
	u, err := s.st.user(ctx, "id = ?", t.userID)
	if err != nil || u == nil || !boolOr(u.isActive, false) {
		return nil, err
	}
	if err := s.st.tokenUsed(ctx, t.id); err != nil {
		return nil, err
	}
	teams, err := s.st.teams(ctx)
	if err != nil {
		return nil, err
	}
	ownerAll, ownerAdmin := ownerTeams(teams, u.username, u.email)
	body := tokenVerifyBody{UserID: u.id, Username: u.username, Email: u.email, Name: u.name, Roles: []string{u.role},
		ScopeType: t.scopeType, ScopeResources: t.scopeResources, Teams: ownerAll, AdminTeams: ownerAdmin}
	// team 스코프 토큰: 스코프가 곧 팀 목록이고, admin 승격은 소유자가 admin 인 팀 중 스코프 안의 것만
	if t.scopeType == "team" {
		scoped := map[string]bool{}
		for _, id := range t.scopeResources {
			scoped[id] = true
		}
		body.Teams = append([]string{}, t.scopeResources...)
		body.AdminTeams = []string{}
		for _, id := range ownerAdmin {
			if scoped[id] {
				body.AdminTeams = append(body.AdminTeams, id)
			}
		}
	}
	return &body, nil
}

func head(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
