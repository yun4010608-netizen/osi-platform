package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/pytime"
)

// oidcConfig 는 관리자가 바꾼 OIDC 설정이다. Python 은 프로세스 메모리에만 두어 인스턴스마다 달랐고 재시작하면 사라졌다.
// Go 는 auth_settings 의 id='oidc' 행에 둔다 (Python 이 읽는 'global' 행과 따로라 섞여 돌아도 서로 지우지 않는다).
type oidcConfig struct {
	IssuerURL                *string `json:"issuer_url,omitempty"`
	TokenExpirationMinutes   *int    `json:"token_expiration_minutes,omitempty"`
	KeyRotationIntervalHours *int    `json:"key_rotation_interval_hours,omitempty"`
}

func (s service) loadOIDCConfig(ctx context.Context) (oidcConfig, error) {
	var raw string
	err := s.st.db.QueryRowContext(ctx, "SELECT settings_json FROM auth_settings WHERE id = 'oidc'").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return oidcConfig{}, nil
	}
	if err != nil {
		return oidcConfig{}, err
	}
	var c oidcConfig
	if json.Unmarshal([]byte(raw), &c) != nil {
		return oidcConfig{}, nil
	}
	return c, nil
}

// effective 는 저장된 값이 있으면 그것, 없으면 환경 변수 값이다.
func (s service) effective(c oidcConfig) (issuer string, minutes, rotationHours int) {
	issuer, minutes, rotationHours = strings.TrimRight(s.cfg.oidcIssuer, "/"), s.cfg.oidcMinutes, 24
	if c.IssuerURL != nil {
		issuer = *c.IssuerURL
	}
	if c.TokenExpirationMinutes != nil {
		minutes = *c.TokenExpirationMinutes
	}
	if c.KeyRotationIntervalHours != nil {
		rotationHours = *c.KeyRotationIntervalHours
	}
	return
}

// replyRunToken 은 Run 토큰을 만들어 답한다. 세션 태그 문자 오류는 400. runtimeDetail 이면 키가 없을 때 500 에
// 이유를 적는다 (/api/v1/oidc/token 은 RuntimeError 를 잡아 적고, /internal/service-token 은 전역 처리기로 간다).
func (s service) replyRunToken(w http.ResponseWriter, ctx context.Context, req runTokenRequest, runtimeDetail bool,
	body func(token string, minutes int) any) {
	cfg, err := s.loadOIDCConfig(ctx)
	if err != nil {
		s.fail(w, err)
		return
	}
	issuer, minutes, _ := s.effective(cfg)
	token, err := s.km.runToken(ctx, req, issuer, minutes)
	var tagErr sessionTagError
	switch {
	case errors.As(err, &tagErr):
		httpapi.Detail(w, http.StatusBadRequest, err.Error())
	case err != nil && runtimeDetail:
		s.log.Error("Run_Token generation failed: " + err.Error())
		httpapi.Detail(w, http.StatusInternalServerError, err.Error())
	case err != nil:
		s.fail(w, err)
	default:
		httpapi.JSON(w, http.StatusOK, body(token, minutes))
	}
}

type oidcConfigBody struct {
	IssuerURL                string       `json:"issuer_url"`
	SigningAlgorithm         string       `json:"signing_algorithm"`
	TokenExpirationMinutes   int          `json:"token_expiration_minutes"`
	KeyRotationIntervalHours int          `json:"key_rotation_interval_hours"`
	CurrentKeyID             *string      `json:"current_key_id"`
	PreviousKeyID            *string      `json:"previous_key_id"`
	PreviousKeyExpiresAt     *pytime.Time `json:"previous_key_expires_at"`
	UpdatedAt                pytime.Time  `json:"updated_at"`
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (s service) configBody(ctx context.Context, c oidcConfig) (oidcConfigBody, error) {
	issuer, minutes, hours := s.effective(c)
	current, err := s.km.currentKeyID(ctx)
	if err != nil {
		return oidcConfigBody{}, err
	}
	previous, expires, err := s.km.previous(ctx)
	if err != nil {
		return oidcConfigBody{}, err
	}
	body := oidcConfigBody{IssuerURL: issuer, SigningAlgorithm: "RS256", TokenExpirationMinutes: minutes, KeyRotationIntervalHours: hours,
		CurrentKeyID: strPtr(current), PreviousKeyID: strPtr(previous), UpdatedAt: pytime.Time{Time: time.Now().UTC()}}
	if expires != nil {
		body.PreviousKeyExpiresAt = &pytime.Time{Time: *expires, Naive: true}
	}
	return body, nil
}

// validateIssuer 는 Python _validate_issuer_url 이다.
func validateIssuer(raw string) (string, error) {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return "", errors.New("Issuer URL must not be empty")
	}
	parsed, err := url.Parse(u)
	scheme := ""
	if err == nil {
		scheme = parsed.Scheme
	}
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("Issuer URL must use http or https scheme, got '%s'", scheme)
	}
	if parsed.Hostname() == "" {
		return "", errors.New("Issuer URL must contain a valid hostname")
	}
	return u, nil
}

// rangeError 는 pydantic ge·le 오류다.
func rangeError(name string, value int64, lo, hi int64) *httpapi.ValidationError {
	at := []any{"body", name}
	if value < lo {
		return &httpapi.ValidationError{Type: "greater_than_equal", Loc: at, Msg: fmt.Sprintf("Input should be greater than or equal to %d", lo),
			Input: value, Ctx: map[string]any{"ge": lo}}
	}
	if value > hi {
		return &httpapi.ValidationError{Type: "less_than_equal", Loc: at, Msg: fmt.Sprintf("Input should be less than or equal to %d", hi),
			Input: value, Ctx: map[string]any{"le": hi}}
	}
	return nil
}

func (s service) oidcRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		cfg, err := s.loadOIDCConfig(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		issuer, _, _ := s.effective(cfg)
		httpapi.JSON(w, http.StatusOK, struct {
			Issuer                           string   `json:"issuer"`
			JWKSURI                          string   `json:"jwks_uri"`
			ResponseTypesSupported           []string `json:"response_types_supported"`
			SubjectTypesSupported            []string `json:"subject_types_supported"`
			IDTokenSigningAlgValuesSupported []string `json:"id_token_signing_alg_values_supported"`
			ClaimsSupported                  []string `json:"claims_supported"`
		}{issuer, issuer + "/.well-known/jwks.json", []string{"id_token"}, []string{"public"}, []string{"RS256"},
			[]string{"sub", "aud", "iss", "iat", "exp", "organization_id", "project_id", "workspace_id", "run_id"}})
	})

	mux.HandleFunc("GET /.well-known/jwks.json", func(w http.ResponseWriter, r *http.Request) {
		keys, err := s.km.jwks(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		type jwk struct {
			Kty string `json:"kty"`
			Use string `json:"use"`
			Alg string `json:"alg"`
			Kid string `json:"kid"`
			N   string `json:"n"`
			E   string `json:"e"`
		}
		out := []jwk{}
		for _, k := range keys {
			out = append(out, jwk{k["kty"], k["use"], k["alg"], k["kid"], k["n"], k["e"]})
		}
		httpapi.JSON(w, http.StatusOK, map[string]any{"keys": out})
	})

	mux.HandleFunc("POST /api/v1/oidc/token", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"},
				httpapi.Spec{Name: "organization_id", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "project_id", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "workspace_id", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "run_id", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "audience", Kind: httpapi.String, Default: "aws"},
				httpapi.Spec{Name: "state_key", Kind: httpapi.NullableString, Default: (*string)(nil)})
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		tags := map[string]string{"osi-kind": "run"}
		if key := v["state_key"].(*string); key != nil && *key != "" {
			tags["osi-state-key"] = *key
		}
		s.replyRunToken(w, r.Context(), runTokenRequest{organizationID: v["organization_id"].(string), projectID: v["project_id"].(string),
			workspaceID: v["workspace_id"].(string), runID: v["run_id"].(string), audience: v["audience"].(string), tags: tags}, true,
			func(token string, minutes int) any {
				return struct {
					Token     string `json:"token"`
					ExpiresIn int    `json:"expires_in"`
					TokenType string `json:"token_type"`
				}{token, minutes * 60, "Bearer"}
			})
	})

	mux.HandleFunc("GET /api/v1/oidc/config", func(w http.ResponseWriter, r *http.Request) {
		cfg, err := s.loadOIDCConfig(r.Context())
		if err != nil {
			s.fail(w, err)
			return
		}
		body, err := s.configBody(r.Context(), cfg)
		if err != nil {
			s.fail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, body)
	})

	mux.HandleFunc("PATCH /api/v1/oidc/config", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"},
				httpapi.Spec{Name: "issuer_url", Kind: httpapi.NullableString, Default: (*string)(nil)},
				httpapi.Spec{Name: "token_expiration_minutes", Kind: httpapi.NullableInt, Default: (*int64)(nil)},
				httpapi.Spec{Name: "key_rotation_interval_hours", Kind: httpapi.NullableInt, Default: (*int64)(nil)})
			for _, f := range []struct {
				name   string
				lo, hi int64
			}{{"token_expiration_minutes", 1, 1440}, {"key_rotation_interval_hours", 1, 8760}} {
				if n, ok := v[f.name].(*int64); ok && n != nil {
					if e := rangeError(f.name, *n, f.lo, f.hi); e != nil {
						errs = append(errs, *e)
					}
				}
			}
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		ctx := r.Context()
		cfg, err := s.loadOIDCConfig(ctx)
		if err != nil {
			s.fail(w, err)
			return
		}
		if u := v["issuer_url"].(*string); u != nil {
			valid, err := validateIssuer(*u)
			if err != nil {
				httpapi.Detail(w, http.StatusUnprocessableEntity, err.Error())
				return
			}
			cfg.IssuerURL = &valid
			s.log.Info("OIDC issuer URL updated to: " + valid)
		}
		if n := v["token_expiration_minutes"].(*int64); n != nil {
			m := int(*n)
			cfg.TokenExpirationMinutes = &m
		}
		if n := v["key_rotation_interval_hours"].(*int64); n != nil {
			h := int(*n)
			cfg.KeyRotationIntervalHours = &h
		}
		raw, _ := json.Marshal(cfg)
		if _, err := s.st.exec(ctx, `INSERT INTO auth_settings (id, settings_json, updated_at) VALUES ('oidc', ?, ?)
			ON DUPLICATE KEY UPDATE settings_json = VALUES(settings_json), updated_at = VALUES(updated_at)`, string(raw), s.st.utcnow()); err != nil {
			s.fail(w, err)
			return
		}
		body, err := s.configBody(ctx, cfg)
		if err != nil {
			s.fail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, body)
	})

	mux.HandleFunc("POST /api/v1/oidc/rotate-keys", func(w http.ResponseWriter, r *http.Request) {
		result, err := s.km.rotate(r.Context())
		if err != nil {
			s.log.Error("Key rotation failed: " + err.Error())
			httpapi.Detail(w, http.StatusInternalServerError, "Key rotation failed: "+err.Error())
			return
		}
		s.log.Info(fmt.Sprintf("Key rotation triggered: new_key=%s, previous_key=%s", result.newKeyID, result.previousKeyID))
		var expires *string
		if result.previousExpiresAt != nil {
			e := pytime.IsoFormat(*result.previousExpiresAt)
			expires = &e
		}
		httpapi.JSON(w, http.StatusOK, struct {
			NewKeyID             string  `json:"new_key_id"`
			PreviousKeyID        *string `json:"previous_key_id"`
			PreviousKeyExpiresAt *string `json:"previous_key_expires_at"`
			RotatedAt            string  `json:"rotated_at"`
		}{result.newKeyID, strPtr(result.previousKeyID), expires, pytime.IsoFormat(result.rotatedAt)})
	})
}
