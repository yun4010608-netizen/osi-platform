package gateway

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"strconv"
	"strings"
)

// settings 는 Python gateway/config.py 의 GATEWAY_ 환경 변수다.
type settings struct {
	redisURL        string
	jwtSecret       string
	corsOrigins     []string
	backends        map[backend]string
	gatewayBaseURL  string
	webhookSecret   string
	rateLimitOn     bool
	rateLimitUser   int
	rateLimitAdmin  int
	rateLimitWindow int
	teamEnforce     bool
	teamShadow      bool
	failClosed      bool
	trusted         forwarded // OSI_FORWARDED_ALLOW_IPS (uvicorn forwarded_allow_ips)
}

type backend int

const (
	state backend = iota
	lock
	execution
	secret
	workspace
	auth
	migration
)

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// pyBool 은 pydantic-settings 의 bool 이다.
func pyBool(name, raw string, def bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return def, nil
	case "1", "true", "t", "yes", "y", "on":
		return true, nil
	case "0", "false", "f", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("%s: bool 이 아닙니다: %q", name, raw)
}

func pyInt(name, raw string, def int) (int, error) {
	if strings.TrimSpace(raw) == "" {
		return def, nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return 0, fmt.Errorf("%s: 정수가 아닙니다: %q", name, raw)
	}
	return n, nil
}

// corsList 는 Python cors_origin_list 다: JSON 배열이거나 쉼표로 나눈 목록.
func corsList(raw string) []string {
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

func loadSettings(getenv func(string) string) (settings, error) {
	var errs []error
	b := func(name string, def bool) bool {
		v, err := pyBool(name, getenv(name), def)
		errs = append(errs, err)
		return v
	}
	n := func(name string, def int) int {
		v, err := pyInt(name, getenv(name), def)
		errs = append(errs, err)
		return v
	}
	if alg := or(getenv("GATEWAY_JWT_ALGORITHM"), "HS256"); alg != "HS256" {
		// shortcut: auth 와 같이 HS256 만 (모든 배포의 기본값). 다른 HMAC 이 필요해지면 둘을 함께 넓힌다
		errs = append(errs, fmt.Errorf("GATEWAY_JWT_ALGORITHM: HS256 만 지원합니다 (현재 %s)", alg))
	}
	mode := or(getenv("GATEWAY_TEAM_ENFORCEMENT_FAILURE_MODE"), "fail_open")
	if mode != "fail_open" && mode != "fail_closed" {
		errs = append(errs, fmt.Errorf("GATEWAY_TEAM_ENFORCEMENT_FAILURE_MODE: fail_open 또는 fail_closed 여야 합니다 (현재 %q)", mode))
	}
	trusted, err := parseForwarded(or(getenv("OSI_FORWARDED_ALLOW_IPS"), "127.0.0.1"))
	errs = append(errs, err)
	s := settings{
		redisURL:    or(getenv("GATEWAY_REDIS_URL"), "redis://localhost:6379"),
		jwtSecret:   or(getenv("GATEWAY_JWT_SECRET"), "change-me"),
		corsOrigins: corsList(or(getenv("GATEWAY_CORS_ORIGINS"), "http://localhost:3000")),
		backends: map[backend]string{
			state:     or(getenv("GATEWAY_STATE_MANAGER_URL"), "http://localhost:8001"),
			lock:      or(getenv("GATEWAY_LOCK_MANAGER_URL"), "http://localhost:8002"),
			execution: or(getenv("GATEWAY_EXECUTION_ENGINE_URL"), "http://localhost:8003"),
			secret:    or(getenv("GATEWAY_SECRET_MANAGER_URL"), "http://localhost:8004"),
			workspace: or(getenv("GATEWAY_WORKSPACE_SERVICE_URL"), "http://localhost:8005"),
			auth:      or(getenv("GATEWAY_AUTH_SERVICE_URL"), "http://localhost:8006"),
			migration: or(getenv("GATEWAY_MIGRATION_SERVICE_URL"), "http://migration-service:8000"),
		},
		gatewayBaseURL:  or(getenv("GATEWAY_GATEWAY_BASE_URL"), "http://localhost:8000"),
		webhookSecret:   getenv("GATEWAY_GITHUB_WEBHOOK_SECRET"),
		rateLimitOn:     b("GATEWAY_RATE_LIMIT_ENABLED", true),
		rateLimitUser:   n("GATEWAY_RATE_LIMIT_DEFAULT", 1000),
		rateLimitAdmin:  n("GATEWAY_RATE_LIMIT_ADMIN", 5000),
		rateLimitWindow: n("GATEWAY_RATE_LIMIT_WINDOW_SECONDS", 60),
		teamEnforce:     b("GATEWAY_TEAM_ENFORCEMENT_ENABLED", false),
		teamShadow:      b("GATEWAY_TEAM_ENFORCEMENT_SHADOW_MODE", false),
		failClosed:      mode == "fail_closed",
		trusted:         trusted,
	}
	for k, v := range s.backends {
		s.backends[k] = strings.TrimRight(v, "/")
	}
	return s, errors.Join(errs...)
}

var placeholderMarkers = []string{"change-me", "changeme", "replace-with", "replace_me", "your-secret"}
var weakValues = map[string]bool{"": true, "secret": true, "password": true, "test": true, "default": true}

// secretFinding 은 Python security_check._secret 이다 (auth 와 같은 규칙).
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

// securityCheck 는 Python security_check 의 gateway 점검이다 (JWT 비밀값이 AUTH_JWT_SECRET 과 같은지는 auth 가 본다).
func securityCheck(getenv func(string) string, s settings, production bool, log *slog.Logger) error {
	errs := []error{secretFinding("GATEWAY_JWT_SECRET", s.jwtSecret, 32)}
	if a := getenv("AUTH_JWT_SECRET"); a != "" && a != s.jwtSecret {
		errs = append(errs, errors.New("GATEWAY_JWT_SECRET: AUTH_JWT_SECRET 과 같아야 합니다. 다르면 로그인이 모두 실패합니다."))
	}
	if production {
		if !strings.HasPrefix(s.redisURL, "rediss://") {
			errs = append(errs, errors.New("GATEWAY_REDIS_URL: 운영에서는 rediss:// (ElastiCache 전송 중 암호화) 여야 합니다."))
		}
		for _, o := range s.corsOrigins {
			if o == "*" || strings.Contains(o, "localhost") || strings.Contains(o, "127.0.0.1") {
				log.Warn("GATEWAY_CORS_ORIGINS: 운영에서 localhost 나 * 가 허용되어 있습니다.")
				break
			}
		}
		if s.trusted.all {
			log.Warn("OSI_FORWARDED_ALLOW_IPS: 모든 IP 의 X-Forwarded-* 를 믿습니다. 로드밸런서만 파드에 닿게 NetworkPolicy 로 막으세요.")
		}
	}
	return errors.Join(errs...)
}

// forwarded 는 X-Forwarded-For 를 믿을 바로 앞 주소다 (uvicorn forwarded_allow_ips). IP 와 CIDR, "*" 를 받는다.
type forwarded struct {
	all      bool
	prefixes []netip.Prefix
}

func parseForwarded(raw string) (forwarded, error) {
	var f forwarded
	for _, p := range strings.Split(raw, ",") {
		p = strings.TrimSpace(p)
		switch {
		case p == "":
		case p == "*":
			f.all = true
		case strings.Contains(p, "/"):
			pfx, err := netip.ParsePrefix(p)
			if err != nil {
				return f, fmt.Errorf("OSI_FORWARDED_ALLOW_IPS: %q", p)
			}
			f.prefixes = append(f.prefixes, pfx.Masked())
		default:
			addr, err := netip.ParseAddr(p)
			if err != nil {
				return f, fmt.Errorf("OSI_FORWARDED_ALLOW_IPS: %q", p)
			}
			f.prefixes = append(f.prefixes, netip.PrefixFrom(addr, addr.BitLen()))
		}
	}
	return f, nil
}

func (f forwarded) trusts(host string) bool {
	if f.all {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	for _, p := range f.prefixes {
		if p.Contains(addr.Unmap()) {
			return true
		}
	}
	return false
}

// clientIP 는 요청 제한·감사 로그의 클라이언트 주소다. 바로 앞이 믿는 주소면 X-Forwarded-For 를 오른쪽부터 보고 믿지 않는
// 첫 주소를 쓴다. uvicorn 은 "*" 일 때 맨 앞 값을 써서 클라이언트가 보낸 값을 그대로 믿었다 (요청 제한 우회).
// 여기서는 "*" 이면 바로 앞 프록시만 믿는다: 맨 오른쪽 값(그 프록시가 덧붙인 것).
func (f forwarded) clientIP(remoteAddr string, xff string) string {
	peer, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		peer = remoteAddr
	}
	if xff == "" || !f.trusts(peer) {
		return peer
	}
	var hosts []string
	for _, h := range strings.Split(xff, ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	if len(hosts) == 0 {
		return peer
	}
	if f.all {
		return hosts[len(hosts)-1]
	}
	for i := len(hosts) - 1; i >= 0; i-- {
		if !f.trusts(hosts[i]) {
			return hosts[i]
		}
	}
	return hosts[0]
}
