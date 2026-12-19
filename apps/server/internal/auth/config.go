package auth

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
)

// settings 는 Python auth/config.py 의 AUTH_ 환경 변수다.
type settings struct {
	jwtSecret      string
	accessMinutes  int
	refreshDays    int
	cookieDomain   string
	redisURL       string
	oidcIssuer     string
	oidcMinutes    int
	oidcSecret     string
	oidcVersion    int
	workspaceURL   string
	frontendURL    string
	gatewayBaseURL string
	cleanupURL     string   // 사용자·팀 삭제 뒤 workspace 정리 (Python 은 접두사 없는 WORKSPACE_SERVICE_URL)
	corsOrigins    []string // 외부 로그인 뒤 돌아갈 웹 주소를 고른다 (Go 는 CORS 헤더를 내지 않는다)
}

func loadSettings(getenv func(string) string) (settings, error) {
	ints := map[string]int{}
	var errs []error
	for name, def := range map[string]int{"AUTH_JWT_ACCESS_TOKEN_EXPIRE_MINUTES": 30, "AUTH_JWT_REFRESH_TOKEN_EXPIRE_DAYS": 7,
		"AUTH_OIDC_TOKEN_EXPIRATION_MINUTES": 120, "AUTH_OIDC_KEY_ENCRYPTION_VERSION": 2} {
		ints[name] = def
		if v := strings.TrimSpace(getenv(name)); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: 정수가 아닙니다: %q", name, v))
			}
			ints[name] = n
		}
	}
	if alg := or(getenv("AUTH_JWT_ALGORITHM"), "HS256"); alg != "HS256" {
		// shortcut: HS256 만 옮겼다 (모든 배포의 기본값). 다른 HMAC 이 필요해지면 jwt.GetSigningMethod 로 넓힌다
		errs = append(errs, fmt.Errorf("AUTH_JWT_ALGORITHM: HS256 만 지원합니다 (현재 %s)", alg))
	}
	if v := ints["AUTH_OIDC_KEY_ENCRYPTION_VERSION"]; v != 1 && v != 2 {
		errs = append(errs, errors.New("AUTH_OIDC_KEY_ENCRYPTION_VERSION 은 1 또는 2"))
	}
	s := settings{
		jwtSecret:      or(getenv("AUTH_JWT_SECRET"), "change-me"),
		accessMinutes:  ints["AUTH_JWT_ACCESS_TOKEN_EXPIRE_MINUTES"],
		refreshDays:    ints["AUTH_JWT_REFRESH_TOKEN_EXPIRE_DAYS"],
		cookieDomain:   getenv("AUTH_COOKIE_DOMAIN"),
		redisURL:       or(getenv("AUTH_REDIS_URL"), "redis://localhost:6379"),
		oidcIssuer:     or(getenv("AUTH_OIDC_ISSUER_URL"), "http://localhost:8000"),
		oidcMinutes:    ints["AUTH_OIDC_TOKEN_EXPIRATION_MINUTES"],
		oidcSecret:     or(getenv("AUTH_OIDC_KEY_ENCRYPTION_SECRET"), "change-me-oidc-aes-key-32bytes!"),
		oidcVersion:    ints["AUTH_OIDC_KEY_ENCRYPTION_VERSION"],
		workspaceURL:   or(getenv("AUTH_WORKSPACE_SERVICE_URL"), "http://localhost:8005"),
		frontendURL:    or(getenv("AUTH_FRONTEND_URL"), "http://localhost:3000"),
		gatewayBaseURL: or(getenv("AUTH_GATEWAY_BASE_URL"), "http://localhost:8000"),
		cleanupURL:     getenv("WORKSPACE_SERVICE_URL"),
		corsOrigins:    corsOrigins(or(getenv("AUTH_CORS_ORIGINS"), "http://localhost:3000")),
	}
	return s, errors.Join(errs...)
}

var placeholderMarkers = []string{"change-me", "changeme", "replace-with", "replace_me", "your-secret"}
var weakValues = map[string]bool{"": true, "secret": true, "password": true, "test": true, "default": true}

// secretFinding 은 Python security_check._secret 이다.
func secretFinding(name, value string, minLength int) error {
	lowered := strings.ToLower(strings.TrimSpace(value))
	if weakValues[lowered] {
		return fmt.Errorf("%s: 기본값이거나 자리표시값입니다. 무작위 값을 넣으세요.", name)
	}
	for _, m := range placeholderMarkers {
		if strings.Contains(lowered, m) {
			return fmt.Errorf("%s: 기본값이거나 자리표시값입니다. 무작위 값을 넣으세요.", name)
		}
	}
	if n := len([]rune(value)); n < minLength {
		return fmt.Errorf("%s: %d자 이상이어야 합니다 (현재 %d자).", name, minLength, n)
	}
	return nil
}

// securityCheck 는 Python security_check 의 auth 점검이다 (Go 가 맡은 서비스는 Python 점검에서 빠진다).
// gateway 가 Python 인 동안 GATEWAY_JWT_SECRET 과 같은지도 여기서 본다 — 다르면 gateway 가 토큰을 모두 거절한다.
func securityCheck(getenv func(string) string, s settings, production bool, log *slog.Logger) error {
	errs := []error{
		secretFinding("AUTH_JWT_SECRET", s.jwtSecret, 32),
		secretFinding("AUTH_OIDC_KEY_ENCRYPTION_SECRET", s.oidcSecret, 32),
	}
	if g := getenv("GATEWAY_JWT_SECRET"); g != "" && g != s.jwtSecret {
		errs = append(errs, errors.New("GATEWAY_JWT_SECRET: AUTH_JWT_SECRET 과 같아야 합니다. 다르면 로그인이 모두 실패합니다."))
	}
	if or(getenv("AUTH_MYSQL_PASSWORD"), "password") == "password" {
		if production {
			errs = append(errs, errors.New("AUTH_MYSQL_PASSWORD: 기본 비밀번호입니다."))
		} else {
			log.Warn("AUTH_MYSQL_PASSWORD: 기본 비밀번호입니다.")
		}
	}
	if production {
		if !strings.HasPrefix(s.redisURL, "rediss://") {
			errs = append(errs, errors.New("AUTH_REDIS_URL: 운영에서는 rediss:// (ElastiCache 전송 중 암호화) 여야 합니다."))
		}
		if !strings.HasPrefix(s.oidcIssuer, "https://") {
			errs = append(errs, errors.New("AUTH_OIDC_ISSUER_URL: 운영에서는 https 여야 합니다. AWS STS 가 이 주소에서 JWKS 를 받아 실행 토큰을 검증한다."))
		}
	}
	return errors.Join(errs...)
}

// corsOrigins 는 Python cors_origin_list 다: JSON 배열이거나 쉼표로 나눈 목록.
func corsOrigins(raw string) []string {
	raw = strings.TrimSpace(raw)
	var list []string
	if strings.HasPrefix(raw, "[") && json.Unmarshal([]byte(raw), &list) == nil {
		return list
	}
	for _, o := range strings.Split(raw, ",") {
		if o = strings.TrimSpace(o); o != "" {
			list = append(list, o)
		}
	}
	return list
}

// frontendFromCORS 는 Google 로그인 뒤 돌아갈 웹 주소다 (첫 CORS origin).
func (s settings) frontendFromCORS() string {
	if len(s.corsOrigins) > 0 {
		return s.corsOrigins[0]
	}
	return "http://localhost:3000"
}

// frontendForCLI 는 CLI 가 여는 토큰 페이지의 웹 주소다: AUTH_FRONTEND_URL 이 localhost 면 localhost 가 아닌 첫 CORS origin.
func (s settings) frontendForCLI() string {
	url := strings.TrimRight(s.frontendURL, "/")
	if strings.Contains(url, "localhost") {
		for _, o := range s.corsOrigins {
			if !strings.Contains(o, "localhost") {
				return strings.TrimRight(o, "/")
			}
		}
	}
	return url
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
