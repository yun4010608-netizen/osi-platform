package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// googleConfig 는 Python GoogleOAuthConfig 다.
type googleConfig struct {
	Enabled        bool
	ClientID       string
	ClientSecret   string
	AllowedDomains []string
}

// samlConfig 는 Python SAMLConfig 다.
type samlConfig struct {
	Enabled      bool
	EntityID     string
	SSOURL       string
	SLOURL       *string
	Certificate  string
	NameIDFormat string
}

// authSettings 는 Python AuthSettings 다 (auth_settings 의 id='global' 행 JSON).
type authSettings struct {
	Google                 *googleConfig
	SAML                   *samlConfig
	LocalAuthEnabled       bool
	EmailWhitelist         []string
	SessionTimeoutMinutes  int
	RefreshTokenExpireDays int
}

const defaultNameIDFormat = "urn:oasis:names:tc:SAML:1.1:nameid-format:emailAddress"

func defaultAuthSettings() authSettings {
	return authSettings{LocalAuthEnabled: true, EmailWhitelist: []string{}, SessionTimeoutMinutes: 30, RefreshTokenExpireDays: 7}
}

var googleSpecs = []httpapi.Spec{
	{Name: "enabled", Kind: httpapi.Bool, Default: false},
	{Name: "client_id", Kind: httpapi.String, Default: ""},
	{Name: "client_secret", Kind: httpapi.String, Default: ""},
	{Name: "allowed_domains", Kind: httpapi.StringList, Default: []string{}},
}

var samlSpecs = []httpapi.Spec{
	{Name: "enabled", Kind: httpapi.Bool, Default: false},
	{Name: "entity_id", Kind: httpapi.String, Default: ""},
	{Name: "sso_url", Kind: httpapi.String, Default: ""},
	{Name: "slo_url", Kind: httpapi.NullableString, Default: (*string)(nil)},
	{Name: "certificate", Kind: httpapi.String, Default: ""},
	{Name: "name_id_format", Kind: httpapi.String, Default: defaultNameIDFormat},
}

func googleFrom(v map[string]any) googleConfig {
	return googleConfig{Enabled: v["enabled"].(bool), ClientID: v["client_id"].(string), ClientSecret: v["client_secret"].(string),
		AllowedDomains: v["allowed_domains"].([]string)}
}

func samlFrom(v map[string]any) samlConfig {
	return samlConfig{Enabled: v["enabled"].(bool), EntityID: v["entity_id"].(string), SSOURL: v["sso_url"].(string),
		SLOURL: v["slo_url"].(*string), Certificate: v["certificate"].(string), NameIDFormat: v["name_id_format"].(string)}
}

// nested 는 선택 하위 모델(google_oauth·saml)이다: null 이면 nil, 객체가 아니면 오류.
func nested(v any, present bool, loc []any, specs []httpapi.Spec) (map[string]any, []httpapi.ValidationError) {
	if !present || v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, []httpapi.ValidationError{httpapi.NotObject(loc, v)}
	}
	return httpapi.Validate(obj, loc, specs...)
}

// parseAuthSettings 는 pydantic 검증처럼 하나라도 틀리면 통째로 기본값이다 (Python deserialize_settings).
func parseAuthSettings(raw string) authSettings {
	def := defaultAuthSettings()
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.UseNumber()
	var obj map[string]any
	if dec.Decode(&obj) != nil || obj == nil {
		return def
	}
	g, gerr := nested(obj["google_oauth"], obj["google_oauth"] != nil, []any{"google_oauth"}, googleSpecs)
	sm, serr := nested(obj["saml"], obj["saml"] != nil, []any{"saml"}, samlSpecs)
	top, terr := httpapi.Validate(obj, nil,
		httpapi.Spec{Name: "local_auth_enabled", Kind: httpapi.Bool, Default: true},
		httpapi.Spec{Name: "email_whitelist", Kind: httpapi.StringList, Default: []string{}},
		httpapi.Spec{Name: "session_timeout_minutes", Kind: httpapi.Int, Default: int64(30)},
		httpapi.Spec{Name: "refresh_token_expire_days", Kind: httpapi.Int, Default: int64(7)})
	if gerr != nil || serr != nil || terr != nil {
		return def
	}
	minutes, days := top["session_timeout_minutes"].(int64), top["refresh_token_expire_days"].(int64)
	if minutes < 5 || minutes > 1440 || days < 1 || days > 90 {
		return def
	}
	a := authSettings{LocalAuthEnabled: top["local_auth_enabled"].(bool), EmailWhitelist: top["email_whitelist"].([]string),
		SessionTimeoutMinutes: int(minutes), RefreshTokenExpireDays: int(days)}
	if g != nil {
		c := googleFrom(g)
		a.Google = &c
	}
	if sm != nil {
		c := samlFrom(sm)
		a.SAML = &c
	}
	return a
}

// dump 는 Python model_dump() 순서의 객체다. 저장(pyjson.Dumps)과 응답에 같이 쓴다.
func (a authSettings) dump() pyjson.Object {
	var google, saml any
	if a.Google != nil {
		google = pyjson.KV("enabled", a.Google.Enabled, "client_id", a.Google.ClientID, "client_secret", a.Google.ClientSecret,
			"allowed_domains", orEmpty(a.Google.AllowedDomains))
	}
	if a.SAML != nil {
		saml = pyjson.KV("enabled", a.SAML.Enabled, "entity_id", a.SAML.EntityID, "sso_url", a.SAML.SSOURL, "slo_url", a.SAML.SLOURL,
			"certificate", a.SAML.Certificate, "name_id_format", a.SAML.NameIDFormat)
	}
	return pyjson.KV("google_oauth", google, "saml", saml, "local_auth_enabled", a.LocalAuthEnabled,
		"email_whitelist", orEmpty(a.EmailWhitelist), "session_timeout_minutes", a.SessionTimeoutMinutes,
		"refresh_token_expire_days", a.RefreshTokenExpireDays)
}

// masked 는 응답용이다: Google client_secret 은 뒤 4자만 (#78. 예전에는 조회만 가렸다).
func (a authSettings) masked() pyjson.Object {
	if a.Google != nil {
		if secret := []rune(a.Google.ClientSecret); len(secret) > 4 {
			c := *a.Google
			c.ClientSecret = "****" + string(secret[len(secret)-4:])
			a.Google = &c
		}
	}
	return a.dump()
}

func (a authSettings) googleEnabled() bool { return a.Google != nil && a.Google.Enabled }
func (a authSettings) samlEnabled() bool   { return a.SAML != nil && a.SAML.Enabled }

// loadAuthSettings 는 Python get_auth_settings 다: 행이 없으면 기본값, 읽지 못하면 오류와 기본값.
func (s store) loadAuthSettings(ctx context.Context) (authSettings, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, "SELECT settings_json FROM auth_settings WHERE id = 'global'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return defaultAuthSettings(), nil
	}
	if err != nil {
		return defaultAuthSettings(), err
	}
	return parseAuthSettings(raw), nil
}

// errAuthInvariant 는 로그인 수단이 하나도 남지 않는 변경이다 (Python _check_auth_invariant, 400).
var errAuthInvariant = errors.New("최소 하나의 인증 방식이 활성화되어야 합니다")

func (a authSettings) checkInvariant() error {
	if !a.LocalAuthEnabled && !a.googleEnabled() {
		return errAuthInvariant
	}
	return nil
}

// updateAuthSettings 는 설정을 잠그고 읽어 바꾼 뒤 쓴다. Python 은 잠금 없이 읽고 써서 동시에 바꾸면 한쪽이 사라졌다.
// change 가 오류를 내면 쓰지 않는다. 저장 형식은 Python json.dumps(model_dump()) 와 바이트까지 같다.
func (s store) updateAuthSettings(ctx context.Context, change func(*authSettings) error) (authSettings, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return authSettings{}, err
	}
	defer tx.Rollback()
	current := defaultAuthSettings()
	var raw string
	switch err := tx.QueryRowContext(ctx, "SELECT settings_json FROM auth_settings WHERE id = 'global' FOR UPDATE").Scan(&raw); {
	case err == nil:
		current = parseAuthSettings(raw)
	case !errors.Is(err, sql.ErrNoRows):
		return authSettings{}, err
	}
	if err := change(&current); err != nil {
		return authSettings{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO auth_settings (id, settings_json, updated_at) VALUES ('global', ?, ?)
		ON DUPLICATE KEY UPDATE settings_json = VALUES(settings_json), updated_at = VALUES(updated_at)`,
		pyjson.Dumps(current.dump()), s.utcnow()); err != nil {
		return authSettings{}, err
	}
	return current, tx.Commit()
}
