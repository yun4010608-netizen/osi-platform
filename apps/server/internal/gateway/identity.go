package gateway

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/redis/go-redis/v9"
)

// user 는 Python request.state.user 다 (JWT 또는 API 토큰으로 인증한 주체).
type user struct {
	Username       string
	Email          string
	Name           string
	Roles          []string
	Teams          []string
	AdminTeams     []string
	Provider       string
	APIToken       bool // auth_type == "api_token"
	ScopeType      string
	ScopeResources []string
}

type userKey struct{}

func userFrom(r *http.Request) *user {
	u, _ := r.Context().Value(userKey{}).(*user)
	return u
}

// identity 는 subject 헤더·인가 판정의 주체 이름이다: username, 없으면 email.
func (u *user) identity() string {
	if u.Username != "" {
		return u.Username
	}
	return u.Email
}

var roleLevel = map[string]int{"administrator": 3, "operator": 2, "viewer": 1}

// highestLevel 은 Python _get_highest_role 의 수준이다: 역할이 없거나 모르는 역할뿐이면 viewer.
func highestLevel(roles []string) int {
	best := roleLevel["viewer"]
	priority := 0
	for _, r := range roles {
		if p := roleLevel[r]; p > priority {
			best, priority = p, p
		}
	}
	return best
}

func strings_(v any) []string {
	list, _ := v.([]any)
	out := []string{}
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		} else {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// verifyAccess 는 Python verify_access_token 이다: HS256 서명, exp·nbf·iat (PyJWT 와 같다), type == "access".
func (g *gateway) verifyAccess(token string) jwt.MapClaims {
	claims := jwt.MapClaims{}
	_, err := jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuedAt()).
		ParseWithClaims(token, claims, func(*jwt.Token) (any, error) { return []byte(g.cfg.jwtSecret), nil })
	if err != nil || claims["type"] != "access" {
		return nil
	}
	return claims
}

func jwtUser(c jwt.MapClaims) *user {
	return &user{Username: str(c["username"]), Email: str(c["email"]), Name: str(c["name"]), Roles: strings_(c["roles"]),
		Teams: strings_(c["teams"]), AdminTeams: strings_(c["admin_teams"]), Provider: str(c["provider"])}
}

// revoked 는 로그아웃(jti 블랙리스트)과 사용자 토큰 버전을 본다: 토큰의 tv(없으면 0)가 user_token_version:{email} 보다
// 작으면 그 뒤 세션을 끊은 것이다 (auth sessions.go). Redis 가 안 되면 막지 않는다 (가용성 우선, Python 과 같다).
func (g *gateway) revoked(ctx context.Context, c jwt.MapClaims) bool {
	if jti := str(c["jti"]); jti != "" {
		n, err := g.rdb.Exists(ctx, "token_blacklist:"+jti).Result()
		if err != nil {
			g.log.Warn("토큰 블랙리스트 조회 실패: " + err.Error())
			return false
		}
		if n > 0 {
			return true
		}
	}
	if email := str(c["email"]); email != "" {
		current, err := g.rdb.Get(ctx, "user_token_version:"+email).Int64()
		if errors.Is(err, redis.Nil) {
			return false
		}
		if err != nil {
			g.log.Warn("토큰 버전 조회 실패: " + err.Error())
			return false
		}
		tv, _ := c["tv"].(float64)
		return int64(tv) < current
	}
	return false
}

// errInvalidAPIToken 은 auth 가 거절했거나 답하지 못한 API 토큰이다. msg 가 있으면 auth 가 준 이유다.
type errInvalidAPIToken struct{ msg string }

func (e errInvalidAPIToken) Error() string {
	return or(e.msg, "유효하지 않은 API 토큰입니다")
}

// verifyAPIToken 은 auth 의 /internal/token/verify 로 API 토큰(osi-…)을 확인한다 (10초).
func (g *gateway) verifyAPIToken(ctx context.Context, token string) (*user, error) {
	sum := sha256.Sum256([]byte(token))
	body, _ := json.Marshal(map[string]string{"token_hash": hex.EncodeToString(sum[:])})
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, g.cfg.backends[auth]+"/internal/token/verify", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.client.Do(req)
	if err != nil {
		g.log.Error("Auth Service 연결 실패: API Token 검증")
		return nil, errInvalidAPIToken{}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var v map[string]any
	switch {
	case resp.StatusCode == http.StatusOK && json.Unmarshal(raw, &v) == nil:
		return &user{Username: str(v["username"]), Email: str(v["email"]), Name: str(v["name"]), Roles: strings_(v["roles"]),
			Teams: strings_(v["teams"]), AdminTeams: strings_(v["admin_teams"]), APIToken: true, ScopeType: str(v["scope_type"]),
			ScopeResources: strings_(v["scope_resources"])}, nil
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusNotFound:
		if json.Unmarshal(raw, &v) == nil {
			return nil, errInvalidAPIToken{msg: or(str(v["detail"]), "유효하지 않은 API 토큰입니다")}
		}
	}
	return nil, errInvalidAPIToken{}
}

// 서명 URL (Bearer 토큰 없이 OpenTofu CLI 가 부르는 상태 다운로드·설정 업로드·plan 로그): HMAC-SHA256(키 "osi-signed-url\n"+JWT
// 비밀값, "용도\n리소스\n만료 시각")의 앞 32자. Python signed_url.py 와 같아 섞여 도는 동안 서로의 서명을 받는다.
func (g *gateway) sign(purpose, resource string, expires int64) string {
	mac := hmac.New(sha256.New, []byte("osi-signed-url\n"+g.cfg.jwtSecret))
	fmt.Fprintf(mac, "%s\n%s\n%d", purpose, resource, expires)
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func (g *gateway) verifySigned(purpose, resource, expires, signature string) bool {
	exp, err := strconv.ParseInt(expires, 10, 64)
	if err != nil || signature == "" || exp <= time.Now().Unix() {
		return false
	}
	return hmac.Equal([]byte(g.sign(purpose, resource, exp)), []byte(signature))
}

var errNoUser = errors.New("인증이 필요합니다.")
