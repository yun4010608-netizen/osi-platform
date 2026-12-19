package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// CLI 로그인 (Python routes/token.py cli_authorize·cli_authorize_approve·cli_token_exchange): 웹에서 승인하면
// 루프백 주소로 code 를 주고, CLI 가 PKCE 검증자로 organization 스코프 API 토큰으로 바꾼다.

const (
	cliCodePrefix      = "cli_auth_code:"
	cliCodeTTL         = 5 * time.Minute
	cliDescription     = "CLI login으로 생성됨"
	cliDefaultDays     = "0.04"
	expiryTooLong      = "허용 기간 초과: 최대 90일까지 설정 가능합니다"
	maxTokenExpiryDays = 90
)

var loopbackHosts = []string{"127.0.0.1", "localhost", "::1"}

// loopbackRedirect 는 RFC 8252 7.3 이다: http, 루프백 호스트, 사용자 정보 없음 (#80).
func loopbackRedirect(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || !contains(loopbackHosts, strings.ToLower(u.Hostname())) {
		return false
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n > 65535 {
			return false
		}
	}
	return true
}

// cliCode 는 Redis 에 두는 code 의 내용이다. Python json.dumps 와 같은 순서·형식으로 쓴다 (섞여 도는 동안 서로 읽는다).
type cliCode struct {
	UserID        string   `json:"user_id"`
	CodeChallenge string   `json:"code_challenge"`
	Description   *string  `json:"description"`
	ExpiryDays    *float64 `json:"expiry_days"`
}

func pkceChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s service) cliRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/cli/authorize", func(w http.ResponseWriter, r *http.Request) {
		redirect(w, s.cfg.frontendForCLI()+"/settings?tab=tokens")
	})

	mux.HandleFunc("POST /api/v1/auth/cli/authorize", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(refreshCookie)
		if err != nil || cookie.Value == "" {
			httpapi.Detail(w, http.StatusUnauthorized, "인증이 필요합니다.")
			return
		}
		// CSRF double submit (#80): 다른 사이트의 폼 자동 제출도 SameSite=None 쿠키를 싣는다
		header, csrf := r.Header.Get("X-CSRF-Token"), ""
		if c, err := r.Cookie(csrfCookie); err == nil {
			csrf = c.Value
		}
		if header == "" || csrf == "" || subtle.ConstantTimeCompare([]byte(header), []byte(csrf)) != 1 {
			httpapi.Detail(w, http.StatusForbidden, "CSRF 검증 실패")
			return
		}
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			s.fail(w, err)
			return
		}
		// Python parse_qs 는 빈 값을 버린다: 빈 값은 없는 것으로 본다. 형식이 틀린 쌍은 건너뛴다 (오류는 무시)
		form, _ := url.ParseQuery(string(raw))
		field := func(name, def string) string { return or(form.Get(name), def) }
		challenge, redirectURI := form.Get("code_challenge"), form.Get("redirect_uri")
		// shortcut: Python float() 이 받는 "1_0" 같은 밑줄 숫자는 받지 않는다 (400). 쓰는 곳이 생기면 밑줄을 지우고 읽는다
		days, err := strconv.ParseFloat(strings.TrimSpace(field("expiry_days", cliDefaultDays)), 64)
		if err != nil {
			days = math.NaN()
		}
		switch {
		case challenge == "" || redirectURI == "":
			httpapi.Detail(w, http.StatusBadRequest, "code_challenge와 redirect_uri는 필수입니다.")
			return
		case !loopbackRedirect(redirectURI):
			httpapi.Detail(w, http.StatusBadRequest, "redirect_uri는 루프백 주소(http://127.0.0.1, http://localhost, http://[::1])여야 합니다.")
			return
		case math.IsNaN(days) || math.IsInf(days, 0) || days <= 0:
			httpapi.Detail(w, http.StatusBadRequest, "expiry_days는 0보다 큰 숫자여야 합니다.")
			return
		case days > maxTokenExpiryDays:
			httpapi.Detail(w, http.StatusBadRequest, expiryTooLong)
			return
		}
		ctx := r.Context()
		payload := s.sign.verify(cookie.Value, "refresh")
		if payload == nil {
			httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않은 세션입니다.")
			return
		}
		if jti := claim(payload, "jti"); jti != "" {
			if out, err := s.blacklisted(ctx, jti); err != nil {
				s.fail(w, err)
				return
			} else if out {
				httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않은 세션입니다.")
				return
			}
		}
		u, err := s.st.userByEmail(ctx, claim(payload, "email"))
		if err != nil {
			s.fail(w, err)
			return
		}
		if u == nil || u.isActive.Valid && !u.isActive.Bool {
			httpapi.Detail(w, http.StatusUnauthorized, "사용자를 찾을 수 없습니다.")
			return
		}
		code := randomURLSafe(32)
		value := pyjson.Dumps(pyjson.KV("user_id", u.id, "code_challenge", challenge, "redirect_uri", redirectURI,
			"scope", "organization", "description", field("description", cliDescription), "expiry_days", days))
		if err := s.rdb.SetEx(ctx, cliCodePrefix+code, value, cliCodeTTL).Err(); err != nil {
			s.fail(w, err)
			return
		}
		sep := "?"
		if strings.Contains(redirectURI, "?") {
			sep = "&"
		}
		redirect(w, redirectURI+sep+"code="+code)
	})

	mux.HandleFunc("POST /api/v1/auth/cli/token", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "code", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "code_verifier", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "grant_type", Kind: httpapi.String, Default: "authorization_code"},
				httpapi.Spec{Name: "redirect_uri", Kind: httpapi.String, Default: ""},
				httpapi.Spec{Name: "client_id", Kind: httpapi.String, Default: "opentofu-cli"})
			for _, name := range []string{"code", "code_verifier"} {
				if str, ok := v[name].(string); ok {
					if e := minLength(name, str, 1); e != nil {
						errs = append(errs, *e)
					}
				}
			}
			sortByField(errs, "code", "code_verifier", "grant_type", "redirect_uri", "client_id")
		}
		if len(errs) > 0 {
			httpapi.Validation(w, errs)
			return
		}
		ctx := r.Context()
		// 한 번만 쓴다: 읽고 지우기를 한 명령으로 (Python 은 GET 뒤 DELETE 라 동시에 오면 둘 다 토큰을 받았다)
		stored, err := s.rdb.GetDel(ctx, cliCodePrefix+v["code"].(string)).Result()
		if errors.Is(err, redis.Nil) {
			httpapi.Detail(w, http.StatusBadRequest, "유효하지 않은 인증 코드입니다")
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		var data cliCode
		if err := json.Unmarshal([]byte(stored), &data); err != nil {
			s.fail(w, err)
			return
		}
		// Python 은 ASCII 가 아닌 검증자에 500 이었다 (encode("ascii")). 여기서는 그냥 맞지 않는다
		if pkceChallenge(v["code_verifier"].(string)) != data.CodeChallenge {
			httpapi.Detail(w, http.StatusBadRequest, "코드 검증에 실패했습니다")
			return
		}
		days := 0.04
		if data.ExpiryDays != nil {
			days = *data.ExpiryDays
		}
		if days > maxTokenExpiryDays {
			httpapi.Detail(w, http.StatusBadRequest, expiryTooLong)
			return
		}
		description := cliDescription
		if data.Description != nil {
			description = *data.Description
		}
		expires := s.st.utcnow().Add(time.Duration(days * float64(24*time.Hour)))
		id, plain, err := s.createToken(ctx, data.UserID, description, "organization", []string{}, expires)
		if errors.Is(err, errTooManyTokens) {
			httpapi.Detail(w, http.StatusBadRequest, "활성 토큰 수가 최대 한도(20개)에 도달했습니다")
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		s.audit(false, "token_created", "user_id", data.UserID, "token_id", id, "scope_type", "organization", "description", description)
		httpapi.JSON(w, http.StatusOK, pyjson.KV("token", plain))
	})
}
