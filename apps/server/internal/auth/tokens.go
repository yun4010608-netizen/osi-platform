package auth

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// passwordChangeClaim 은 임시 비밀번호를 아직 바꾸지 않은 사용자의 액세스 토큰 표시다 (gateway 가 몇 경로 외에는 403).
const passwordChangeClaim = "pwd_change_required"

// userInfo 는 Python auth/models.py UserInfo 다.
type userInfo struct {
	email              string
	name               string
	provider           string
	username           string // 로컬 사용자의 User.username. 토큰의 username 클레임이 된다 (OAuth/SAML 은 비운다)
	mustChangePassword bool
	tokenVersion       int64 // 발급 때 사용자 토큰 버전 (sessions.go). 0 이면 tv 클레임을 넣지 않는다
	roles              []string
	teams              []string
	adminTeams         []string
}

// tokenPair 는 create_token_pair 의 결과다.
type tokenPair struct {
	access, refresh string
	expiresIn       int
}

type signer struct {
	secret []byte
	now    func() time.Time
}

func uuid4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func orEmpty(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// claims 는 넣은 순서대로 직렬화하는 클레임이다 (PyJWT 는 dict 순서 그대로, MapClaims 는 알파벳순이라 모양을 맞춘다).
// 서명에만 쓴다: 검증은 MapClaims 로 읽는다.
type claims []claimField

type claimField struct {
	name  string
	value any
}

func (c claims) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range c {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(f.name)
		value, err := json.Marshal(f.value)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// jwt.Claims 를 채우는 메서드 (서명할 때는 쓰이지 않는다)
func (claims) GetExpirationTime() (*jwt.NumericDate, error) { return nil, nil }
func (claims) GetIssuedAt() (*jwt.NumericDate, error)       { return nil, nil }
func (claims) GetNotBefore() (*jwt.NumericDate, error)      { return nil, nil }
func (claims) GetIssuer() (string, error)                   { return "", nil }
func (claims) GetSubject() (string, error)                  { return "", nil }
func (claims) GetAudience() (jwt.ClaimStrings, error)       { return nil, nil }

func (s signer) sign(c claims) string {
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(s.secret)
	if err != nil {
		panic(err) // HS256 서명은 키가 []byte 면 실패하지 않는다
	}
	return token
}

// build 는 Python JWTHandler 의 payload 순서대로 클레임을 만든다: sub, email, [name, roles, ...], provider, type, jti, iat, exp,
// [username], [pwd_change_required].
func (s signer) build(u userInfo, kind string, ttl time.Duration, middle claims, extra claims) claims {
	now := s.now()
	c := claims{{"sub", u.email}, {"email", u.email}}
	c = append(c, middle...)
	c = append(c, claims{{"provider", u.provider}, {"type", kind}, {"jti", uuid4()}, {"iat", now.Unix()},
		{"exp", now.Add(ttl).Unix()}}...)
	// 이메일에서 유추하지 않는다 (Python _add_username_claim): 로컬 사용자이고 값이 있을 때만
	if u.provider == "local" && u.username != "" {
		c = append(c, claimField{"username", u.username})
	}
	c = append(c, extra...)
	if u.tokenVersion > 0 {
		c = append(c, claimField{"tv", u.tokenVersion})
	}
	return c
}

func (s signer) access(u userInfo, minutes int) string {
	var extra claims
	if u.mustChangePassword {
		extra = claims{{passwordChangeClaim, true}}
	}
	return s.sign(s.build(u, "access", time.Duration(minutes)*time.Minute, claims{{"name", u.name}, {"roles", orEmpty(u.roles)},
		{"teams", orEmpty(u.teams)}, {"admin_teams", orEmpty(u.adminTeams)}}, extra))
}

func (s signer) refresh(u userInfo, days int) string {
	return s.sign(s.build(u, "refresh", time.Duration(days)*24*time.Hour, nil, nil))
}

// otp 는 OTP 검증용 임시 토큰이다 (5분).
func (s signer) otp(u userInfo) string {
	return s.sign(s.build(u, "otp_pending", 5*time.Minute, claims{{"name", u.name}, {"roles", orEmpty(u.roles)}}, nil))
}

func (s signer) pair(u userInfo, minutes, days int) tokenPair {
	return tokenPair{access: s.access(u, minutes), refresh: s.refresh(u, days), expiresIn: minutes * 60}
}

// verify 는 Python common.auth.verify_token 이다: HS256 서명, exp·nbf, 미래의 iat 를 본다 (PyJWT 기본값). 틀리면 nil.
func (s signer) verify(token string, kind string) jwt.MapClaims {
	claims := jwt.MapClaims{}
	_, err := jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuedAt(), jwt.WithTimeFunc(s.now)).
		ParseWithClaims(token, claims, s.key)
	if err != nil {
		return nil
	}
	if kind != "" && claims["type"] != kind {
		return nil
	}
	return claims
}

// signedClaims 는 서명만 확인하고 만료는 보지 않는다 (Python options={"verify_exp": False}). 틀리면 nil.
func (s signer) signedClaims(token string) jwt.MapClaims {
	claims := jwt.MapClaims{}
	if _, err := jwt.NewParser(jwt.WithValidMethods([]string{"HS256"}), jwt.WithoutClaimsValidation()).
		ParseWithClaims(token, claims, s.key); err != nil {
		return nil
	}
	return claims
}

func (s signer) key(*jwt.Token) (any, error) { return s.secret, nil }

// claim 은 문자열 클레임이다 (없거나 문자열이 아니면 "").
func claim(c jwt.MapClaims, name string) string {
	v, _ := c[name].(string)
	return v
}

// claimInt 는 숫자 클레임이다 (exp 등, 없으면 0).
func claimInt(c jwt.MapClaims, name string) int64 {
	if v, ok := c[name].(float64); ok {
		return int64(v)
	}
	return 0
}
