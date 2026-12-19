package auth

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"osi/internal/pyjson"
)

type vectors struct {
	Secret    string `json:"secret"`
	PublicPEM string `json:"public_pem"`
	PEMSHA256 string `json:"pem_sha256"`
	V1, V2    struct {
		IV, CT, Tag string
	}
	Bcrypt, BcryptLong struct {
		Password, Hash string
	} `json:"-"`
	TOTP struct {
		Secret string   `json:"secret"`
		T      int64    `json:"t"`
		Codes  []string `json:"codes"`
	} `json:"totp"`
	JWT struct {
		Secret, Token string
	} `json:"jwt"`
	URI string `json:"uri"`
}

func load(t *testing.T) (vectors, map[string]map[string]string) {
	t.Helper()
	raw, err := os.ReadFile("testdata/python_vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	var loose map[string]json.RawMessage
	json.Unmarshal(raw, &loose)
	pw := map[string]map[string]string{}
	for _, k := range []string{"bcrypt", "bcrypt_long"} {
		m := map[string]string{}
		json.Unmarshal(loose[k], &m)
		pw[k] = m
	}
	return v, pw
}

func unhex(t *testing.T, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestDecryptsPythonKeysBothVersions(t *testing.T) {
	v, _ := load(t)
	km := newKeyManager(store{now: time.Now}, v.Secret, 2, 120, quiet)
	for name, c := range map[string]struct{ IV, CT, Tag string }{"v2": v.V2, "v1": v.V1} {
		plain, version, err := km.decrypt(unhex(t, c.IV), unhex(t, c.CT), unhex(t, c.Tag))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if want := int(name[1] - '0'); version != want {
			t.Errorf("%s: version %d", name, version)
		}
		if sum := sha256.Sum256(plain); hex.EncodeToString(sum[:]) != v.PEMSHA256 {
			t.Errorf("%s: 다른 평문", name)
		}
		if _, err := jwt.ParseRSAPrivateKeyFromPEM(plain); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 다른 비밀값이면 풀지 못한다 (방식이 섞이지 않는다)
	other := newKeyManager(store{now: time.Now}, v.Secret+"!", 2, 120, quiet)
	if _, _, err := other.decrypt(unhex(t, v.V2.IV), unhex(t, v.V2.CT), unhex(t, v.V2.Tag)); err == nil {
		t.Error("다른 비밀값으로 풀렸다")
	}
	// Go 가 방식 2 로 암호화한 것을 다시 푼다 (Python 은 같은 HKDF·AES-GCM 이라 같은 결과를 읽는다 — 비교 테스트)
	iv, ct, tag := encryptWith(km.hkdfKey, []byte("hello"))
	if plain, version, err := km.decrypt(iv, ct, tag); err != nil || version != 2 || string(plain) != "hello" {
		t.Errorf("%q %d %v", plain, version, err)
	}
}

func TestBcryptMatchesPython(t *testing.T) {
	_, pw := load(t)
	for _, k := range []string{"bcrypt", "bcrypt_long"} {
		if !checkPassword(pw[k]["password"], pw[k]["hash"]) {
			t.Errorf("%s: Python 해시가 맞지 않는다", k)
		}
		if checkPassword(pw[k]["password"]+"x", pw[k]["hash"]) && k == "bcrypt" {
			t.Errorf("%s: 틀린 비밀번호가 맞았다", k)
		}
	}
	// 72바이트를 넘으면 앞 72바이트만 본다 (Python·passlib 와 같다): 뒤가 달라도 맞는다
	long := pw["bcrypt_long"]["password"]
	if !checkPassword(long+"tail", pw["bcrypt_long"]["hash"]) {
		t.Error("72바이트 뒤는 무시해야 한다")
	}
	if checkPassword("x", "") || checkPassword("x", "not-a-hash") {
		t.Error("빈 해시·형식이 틀린 해시는 거짓")
	}
}

func TestTOTPMatchesPyotpWindow(t *testing.T) {
	v, _ := load(t)
	at := time.Unix(v.TOTP.T, 0)
	for i, code := range v.TOTP.Codes {
		want := i >= 1 && i <= 3 // valid_window=1: 앞뒤 한 칸
		if got := totpValid(code, v.TOTP.Secret, at); got != want {
			t.Errorf("칸 %d (%s): %v", i-2, code, got)
		}
	}
	if totpValid(" "+v.TOTP.Codes[2], v.TOTP.Secret, at) {
		t.Error("pyotp 는 공백을 지우지 않는다")
	}
}

func TestVerifiesPyJWTAndChecksType(t *testing.T) {
	v, _ := load(t)
	s := signer{secret: []byte(v.JWT.Secret), now: func() time.Time { return time.Unix(1794000100, 0) }}
	c := s.verify(v.JWT.Token, "access")
	if c == nil || claim(c, "sub") != "a@example.com" || claimInt(c, "exp") != 4102444800 {
		t.Fatalf("%v", c)
	}
	if s.verify(v.JWT.Token, "refresh") != nil {
		t.Error("type 이 다르면 거절")
	}
	if (signer{secret: []byte("y" + v.JWT.Secret[1:]), now: s.now}).verify(v.JWT.Token, "") != nil {
		t.Error("다른 비밀값")
	}
	// PyJWT 처럼 미래의 iat 는 거절한다
	early := signer{secret: s.secret, now: func() time.Time { return time.Unix(1793999000, 0) }}
	if early.verify(v.JWT.Token, "") != nil {
		t.Error("미래 iat")
	}
}

func TestTokenClaimsMatchPython(t *testing.T) {
	now := time.Unix(1794000000, 0)
	s := signer{secret: []byte(strings.Repeat("s", 40)), now: func() time.Time { return now }}
	local := userInfo{email: "y@example.com", name: "Y", provider: "local", username: "yun", mustChangePassword: true,
		roles: []string{"viewer"}, teams: []string{"t1"}, adminTeams: nil}
	keys := func(token string) []string {
		c := s.verify(token, "")
		var out []string
		for k := range c {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	access := s.verify(s.access(local, 30), "access")
	if got := keys(s.access(local, 30)); !slices.Equal(got, []string{"admin_teams", "email", "exp", "iat", "jti", "name", "provider",
		passwordChangeClaim, "roles", "sub", "teams", "type", "username"}) {
		t.Errorf("access: %v", got)
	}
	if claimInt(access, "exp")-claimInt(access, "iat") != 30*60 || access["admin_teams"] == nil {
		t.Errorf("%v", access)
	}
	if got := keys(s.refresh(local, 7)); !slices.Equal(got, []string{"email", "exp", "iat", "jti", "provider", "sub", "type", "username"}) {
		t.Errorf("refresh: %v", got)
	}
	otpClaims := s.verify(s.otp(local), "otp_pending")
	if claimInt(otpClaims, "exp")-claimInt(otpClaims, "iat") != 300 {
		t.Errorf("otp: %v", otpClaims)
	}
	// OAuth 사용자에는 username 클레임이 없다 (이메일에서 유추하지 않는다)
	oauth := userInfo{email: "g@example.com", provider: "google", username: "g"}
	if c := s.verify(s.access(oauth, 30), "access"); c["username"] != nil || c[passwordChangeClaim] != nil {
		t.Errorf("%v", c)
	}
	if a, b := s.verify(s.access(local, 30), ""), s.verify(s.access(local, 30), ""); claim(a, "jti") == claim(b, "jti") {
		t.Error("jti 는 매번 다르다")
	}
}

func TestProvisioningURIMatchesPyotp(t *testing.T) {
	v, _ := load(t)
	uri := "otpauth://totp/" + pyQuote(otpIssuer) + ":" + pyQuote("a b+c@example.com") + "?secret=" + v.TOTP.Secret + "&issuer=" + pyQuote(otpIssuer)
	if uri != v.URI {
		t.Errorf("%s\n%s", uri, v.URI)
	}
}

func TestNormalizeMembersAndTeams(t *testing.T) {
	m := normalizeMembers([]byte(`["alice", " ", {"username": "bob", "team_role": "admin"}, {"username": "alice"}, {"team_role": "admin"},
		{"username": "carol", "team_role": "owner"}, 3]`))
	want := []member{{"alice", "member"}, {"bob", "admin"}, {"carol", "member"}}
	if !slices.Equal(m, want) {
		t.Errorf("%v", m)
	}
	if !membersNeedMigration([]byte(`["alice"]`)) || !membersNeedMigration([]byte(`[{"username": "a"}]`)) ||
		membersNeedMigration([]byte(`[{"username": "a", "team_role": "member"}]`)) || membersNeedMigration(nil) {
		t.Error("백필 판단")
	}
	teams := []team{
		{id: "t1", name: "one", members: []member{{"yun", "member"}, {"y@example.com", "admin"}}},
		{id: "t2", name: "two", members: []member{{"y@example.com", "admin"}}},
		{id: "t3", name: "three", members: []member{{"other", "admin"}}},
	}
	// JWT 경로: 처음 맞은 항목의 역할 (t1 은 member)
	got := userTeams(teams, "yun", "y@example.com")
	if len(got) != 2 || got[0]["team_role"] != "member" || !slices.Equal(teamIDs(got, true), []string{"t2"}) {
		t.Errorf("%v", got)
	}
	// API 토큰 경로: 맞은 항목 중 하나라도 admin 이면 admin (t1 도 admin)
	all, admin := ownerTeams(teams, "yun", "y@example.com")
	if !slices.Equal(all, []string{"t1", "t2"}) || !slices.Equal(admin, []string{"t1", "t2"}) {
		t.Errorf("%v %v", all, admin)
	}
	if len(userTeams(teams, "", "")) != 0 {
		t.Error("이름이 없으면 팀 없음")
	}
}

func TestParseAuthSettingsFallsBackLikePydantic(t *testing.T) {
	a := parseAuthSettings(`{"google_oauth": {"enabled": true, "client_id": "x"}, "local_auth_enabled": false, "session_timeout_minutes": 60, "extra": 1}`)
	if !a.googleEnabled() || a.Google.ClientID != "x" || a.LocalAuthEnabled || a.SessionTimeoutMinutes != 60 || a.RefreshTokenExpireDays != 7 || a.SAML != nil {
		t.Errorf("%+v", a)
	}
	// pydantic lax: "60" → 60, 1 → True
	if b := parseAuthSettings(`{"session_timeout_minutes": "60", "local_auth_enabled": 1}`); b.SessionTimeoutMinutes != 60 || !b.LocalAuthEnabled {
		t.Errorf("%+v", b)
	}
	for _, bad := range []string{`{"session_timeout_minutes": 4}`, `{"refresh_token_expire_days": 91}`, `not json`, `{"local_auth_enabled": "maybe"}`,
		`{"google_oauth": {"client_id": 5}}`, `{"saml": "x"}`, `[]`} {
		d := parseAuthSettings(bad)
		if !d.LocalAuthEnabled || d.SessionTimeoutMinutes != 30 || d.Google != nil || d.SAML != nil {
			t.Errorf("%s: %+v", bad, d)
		}
	}
}

func TestSettingsDumpAndMask(t *testing.T) {
	slo := "https://idp/slo"
	a := defaultAuthSettings()
	a.Google = &googleConfig{Enabled: true, ClientID: "cid", ClientSecret: "비밀값-abcd", AllowedDomains: nil}
	a.SAML = &samlConfig{EntityID: "e", SLOURL: &slo, NameIDFormat: defaultNameIDFormat}
	got := pyjson.Dumps(a.dump())
	want := `{"google_oauth": {"enabled": true, "client_id": "cid", "client_secret": "` + pyjson.String("비밀값-abcd")[1:len(pyjson.String("비밀값-abcd"))-1] +
		`", "allowed_domains": []}, "saml": {"enabled": false, "entity_id": "e", "sso_url": "", "slo_url": "https://idp/slo", "certificate": "", ` +
		`"name_id_format": "` + defaultNameIDFormat + `"}, "local_auth_enabled": true, "email_whitelist": [], "session_timeout_minutes": 30, ` +
		`"refresh_token_expire_days": 7}`
	if got != want {
		t.Errorf("\n%s\n%s", got, want)
	}
	if back := parseAuthSettings(got); back.Google.ClientSecret != "비밀값-abcd" || *back.SAML.SLOURL != slo {
		t.Errorf("%+v", back)
	}
	if m := a.masked(); m[0].Value.(pyjson.Object)[2].Value != "****abcd" {
		t.Errorf("%v", m)
	}
	short := defaultAuthSettings()
	short.Google = &googleConfig{ClientSecret: "abcd"}
	if m := short.masked(); m[0].Value.(pyjson.Object)[2].Value != "abcd" {
		t.Error("4자 이하는 그대로 (Python 과 같다)")
	}
}

func TestSecurityCheck(t *testing.T) {
	env := func(kv map[string]string) func(string) string { return func(k string) string { return kv[k] } }
	good := map[string]string{"AUTH_JWT_SECRET": strings.Repeat("j", 40), "AUTH_OIDC_KEY_ENCRYPTION_SECRET": strings.Repeat("o", 40),
		"AUTH_MYSQL_PASSWORD": "strong"}
	check := func(kv map[string]string, production bool) error {
		s, err := loadSettings(env(kv))
		if err != nil {
			return err
		}
		return securityCheck(env(kv), s, production, quiet)
	}
	if err := check(good, false); err != nil {
		t.Fatal(err)
	}
	cases := map[string]map[string]string{
		"AUTH_JWT_SECRET":                  {"AUTH_JWT_SECRET": "change-me-please-change-me-please-xx"},
		"AUTH_OIDC_KEY_ENCRYPTION_SECRET":  {"AUTH_OIDC_KEY_ENCRYPTION_SECRET": "short"},
		"GATEWAY_JWT_SECRET":               {"GATEWAY_JWT_SECRET": strings.Repeat("g", 40)},
		"AUTH_JWT_ALGORITHM":               {"AUTH_JWT_ALGORITHM": "HS512"},
		"AUTH_OIDC_KEY_ENCRYPTION_VERSION": {"AUTH_OIDC_KEY_ENCRYPTION_VERSION": "3"},
	}
	for name, override := range cases {
		kv := map[string]string{}
		for k, v := range good {
			kv[k] = v
		}
		for k, v := range override {
			kv[k] = v
		}
		if err := check(kv, false); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// 운영: rediss·https issuer, 기본 DB 비밀번호
	err := check(good, true)
	for _, name := range []string{"AUTH_REDIS_URL", "AUTH_OIDC_ISSUER_URL"} {
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("운영 %s: %v", name, err)
		}
	}
	prod := map[string]string{"AUTH_REDIS_URL": "rediss://r:6379", "AUTH_OIDC_ISSUER_URL": "https://issuer.example.com"}
	for k, v := range good {
		prod[k] = v
	}
	if err := check(prod, true); err != nil {
		t.Errorf("운영 정상: %v", err)
	}
	delete(prod, "AUTH_MYSQL_PASSWORD")
	if err := check(prod, true); err == nil || !strings.Contains(err.Error(), "AUTH_MYSQL_PASSWORD") {
		t.Errorf("운영 기본 비밀번호: %v", err)
	}
}

func TestSessionTagRuleMatchesPython(t *testing.T) {
	ok := []string{"", "ws-1:run/a=b+c@d_e.f", "가나다 123", "tab\tvt\vfs\x1c", strings.Repeat("a", 256), "nbsp "}
	bad := []string{"semi;colon", "quote'", strings.Repeat("a", 257), "star*"}
	for _, v := range ok {
		if !tagValue.MatchString(v) {
			t.Errorf("받아야 한다: %q", v)
		}
	}
	for _, v := range bad {
		if tagValue.MatchString(v) {
			t.Errorf("거절해야 한다: %q", v)
		}
	}
	if got := (sessionTagError{"osi-state-key", "a'b"}).Error(); !strings.HasSuffix(got, `"a'b"`) {
		t.Error(got)
	}
	if got := pyRepr("x\ny\\"); got != `'x\ny\\'` {
		t.Error(got)
	}
}

func TestValidateIssuer(t *testing.T) {
	if u, err := validateIssuer(" https://issuer.example.com/ "); err != nil || u != "https://issuer.example.com" {
		t.Errorf("%q %v", u, err)
	}
	for raw, msg := range map[string]string{"": "must not be empty", "ftp://x": "got 'ftp'", "https://": "valid hostname"} {
		if _, err := validateIssuer(raw); err == nil || !strings.Contains(err.Error(), msg) {
			t.Errorf("%q: %v", raw, err)
		}
	}
}
