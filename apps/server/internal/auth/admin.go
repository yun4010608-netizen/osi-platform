package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
	"osi/internal/pytime"
)

// 관리 API (Python auth/routes/admin.py, /api/v1/admin). 인가는 gateway 가 하고, 팀 경로만 여기서 호출자를 본다.

var validRoles = []string{"administrator", "operator", "viewer"}

const invalidRole = "유효하지 않은 역할입니다. 허용: administrator, operator, viewer"

// naiveISO 는 Python naive datetime.isoformat() 이다 (DB 의 시각은 시간대 없는 UTC).
func naiveISO(t time.Time) string {
	return strings.TrimSuffix(pytime.IsoFormat(t.UTC()), "+00:00")
}

func nullISO(t sql.NullTime) *string {
	if !t.Valid {
		return nil
	}
	s := naiveISO(t.Time)
	return &s
}

func userNotFound(w http.ResponseWriter, username string) {
	httpapi.Detail(w, http.StatusNotFound, fmt.Sprintf("사용자 '%s'을(를) 찾을 수 없습니다.", username))
}

// body 는 JSON 객체 본문을 specs 로 검증한다 (422 를 이미 썼으면 nil).
func body(w http.ResponseWriter, r *http.Request, specs ...httpapi.Spec) map[string]any {
	obj, errs := httpapi.Object(r)
	var v map[string]any
	if errs == nil {
		v, errs = httpapi.Validate(obj, []any{"body"}, specs...)
	}
	if errs != nil {
		httpapi.Validation(w, errs)
		return nil
	}
	return v
}

// minLength 는 pydantic min_length 오류다 (문자 수).
func minLength(name, value string, n int) *httpapi.ValidationError {
	if len([]rune(value)) >= n {
		return nil
	}
	return &httpapi.ValidationError{Type: "string_too_short", Loc: []any{"body", name},
		Msg: fmt.Sprintf("String should have at least %d character%s", n, plural(n)), Input: value, Ctx: map[string]any{"min_length": n}}
}

func maxLength(name, value string, n int) *httpapi.ValidationError {
	if len([]rune(value)) <= n {
		return nil
	}
	return &httpapi.ValidationError{Type: "string_too_long", Loc: []any{"body", name},
		Msg: fmt.Sprintf("String should have at most %d character%s", n, plural(n)), Input: value, Ctx: map[string]any{"max_length": n}}
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func (s service) settingsReply(w http.ResponseWriter, message string, a authSettings, err error) {
	switch {
	case errors.Is(err, errAuthInvariant):
		httpapi.Detail(w, http.StatusBadRequest, err.Error())
	case err != nil:
		s.log.Error("인증 설정 저장 실패: " + err.Error())
		httpapi.Detail(w, http.StatusInternalServerError, "인증 설정 저장에 실패했습니다.")
	default:
		httpapi.JSON(w, http.StatusOK, pyjson.KV("message", message, "settings", a.masked()))
	}
}

func (s service) adminRoutes(mux *http.ServeMux) {
	const p = "/api/v1/admin"

	mux.HandleFunc("GET "+p+"/auth/settings", func(w http.ResponseWriter, r *http.Request) {
		httpapi.JSON(w, http.StatusOK, s.settingsOrDefault(r.Context()).masked())
	})

	mux.HandleFunc("PUT "+p+"/auth/google", func(w http.ResponseWriter, r *http.Request) {
		v := body(w, r, googleSpecs...)
		if v == nil {
			return
		}
		cfg := googleFrom(v)
		ctx := r.Context()
		// 가린 client_secret 이 오면 저장된 값을 유지한다
		if strings.HasPrefix(cfg.ClientSecret, "****") {
			if cur := s.settingsOrDefault(ctx); cur.Google != nil && cur.Google.ClientSecret != "" {
				cfg.ClientSecret = cur.Google.ClientSecret
			}
		}
		if cfg.Enabled && (cfg.ClientID == "" || cfg.ClientSecret == "") {
			httpapi.Detail(w, http.StatusBadRequest, "Google OAuth 활성화에는 client_id와 client_secret이 필요합니다.")
			return
		}
		a, err := s.st.updateAuthSettings(ctx, func(a *authSettings) error {
			a.Google = &cfg
			return a.checkInvariant()
		})
		s.settingsReply(w, "Google OAuth 설정이 업데이트되었습니다.", a, err)
	})

	mux.HandleFunc("PUT "+p+"/auth/saml", func(w http.ResponseWriter, r *http.Request) {
		v := body(w, r, samlSpecs...)
		if v == nil {
			return
		}
		cfg := samlFrom(v)
		if cfg.Enabled && (cfg.EntityID == "" || cfg.SSOURL == "" || cfg.Certificate == "") {
			httpapi.Detail(w, http.StatusBadRequest, "SAML 활성화에는 entity_id, sso_url, certificate가 필요합니다.")
			return
		}
		// Python 은 아무 값이나 저장해 로그인할 때에야 실패했다
		if cfg.Enabled && !validSSOURL(cfg.SSOURL) {
			httpapi.Detail(w, http.StatusBadRequest, "sso_url은 http(s) 주소여야 합니다.")
			return
		}
		if _, err := parseCertificate(cfg.Certificate); cfg.Enabled && err != nil {
			httpapi.Detail(w, http.StatusBadRequest, "certificate: IdP 서명 인증서(PEM 또는 base64 DER)를 읽을 수 없습니다.")
			return
		}
		a, err := s.st.updateAuthSettings(r.Context(), func(a *authSettings) error {
			a.SAML = &cfg
			return nil
		})
		s.settingsReply(w, "SAML 설정이 업데이트되었습니다.", a, err)
	})

	mux.HandleFunc("DELETE "+p+"/auth/google", func(w http.ResponseWriter, r *http.Request) {
		a, err := s.st.updateAuthSettings(r.Context(), func(a *authSettings) error {
			if a.Google != nil {
				c := *a.Google
				c.Enabled = false
				a.Google = &c
			}
			return a.checkInvariant()
		})
		s.settingsReply(w, "Google OAuth가 비활성화되었습니다.", a, err)
	})

	mux.HandleFunc("DELETE "+p+"/auth/saml", func(w http.ResponseWriter, r *http.Request) {
		a, err := s.st.updateAuthSettings(r.Context(), func(a *authSettings) error {
			if a.SAML != nil {
				c := *a.SAML
				c.Enabled = false
				a.SAML = &c
			}
			return nil
		})
		s.settingsReply(w, "SAML이 비활성화되었습니다.", a, err)
	})

	mux.HandleFunc("POST "+p+"/auth/saml/test", func(w http.ResponseWriter, r *http.Request) {
		cur := s.settingsOrDefault(r.Context())
		if !cur.samlEnabled() {
			httpapi.Detail(w, http.StatusBadRequest, "SAML이 설정되지 않았거나 비활성화 상태입니다.")
			return
		}
		reachable := false
		client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		if resp, err := client.Get(cur.SAML.SSOURL); err != nil {
			s.log.Warn("SAML IdP 연결 테스트 실패: " + err.Error())
		} else {
			resp.Body.Close()
			reachable = resp.StatusCode < 500
		}
		message := "IdP에 연결할 수 없습니다."
		if reachable {
			message = "IdP에 연결 가능합니다."
		}
		httpapi.JSON(w, http.StatusOK, pyjson.KV("reachable", reachable, "entity_id", cur.SAML.EntityID, "sso_url", cur.SAML.SSOURL, "message", message))
	})

	mux.HandleFunc("PUT "+p+"/auth/local", func(w http.ResponseWriter, r *http.Request) {
		v := body(w, r, httpapi.Spec{Name: "enabled", Kind: httpapi.Bool, Required: true})
		if v == nil {
			return
		}
		a, err := s.st.updateAuthSettings(r.Context(), func(a *authSettings) error {
			a.LocalAuthEnabled = v["enabled"].(bool)
			return a.checkInvariant()
		})
		s.settingsReply(w, "로컬 인증 설정이 업데이트되었습니다.", a, err)
	})

	mux.HandleFunc("PUT "+p+"/auth/email-whitelist", func(w http.ResponseWriter, r *http.Request) {
		v := body(w, r, httpapi.Spec{Name: "email_whitelist", Kind: httpapi.StringList, Required: true})
		if v == nil {
			return
		}
		a, err := s.st.updateAuthSettings(r.Context(), func(a *authSettings) error {
			a.EmailWhitelist = v["email_whitelist"].([]string)
			return nil
		})
		s.settingsReply(w, "이메일 화이트리스트가 업데이트되었습니다.", a, err)
	})

	mux.HandleFunc("PUT "+p+"/auth/session-timeout", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"},
				httpapi.Spec{Name: "session_timeout_minutes", Kind: httpapi.Int, Required: true},
				httpapi.Spec{Name: "refresh_token_expire_days", Kind: httpapi.Int, Required: true})
			for _, f := range []struct {
				name   string
				lo, hi int64
			}{{"session_timeout_minutes", 5, 1440}, {"refresh_token_expire_days", 1, 90}} {
				if n, ok := v[f.name].(int64); ok {
					if e := rangeError(f.name, n, f.lo, f.hi); e != nil {
						errs = append(errs, *e)
					}
				}
			}
			sortByField(errs, "session_timeout_minutes", "refresh_token_expire_days")
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		a, err := s.st.updateAuthSettings(r.Context(), func(a *authSettings) error {
			a.SessionTimeoutMinutes, a.RefreshTokenExpireDays = int(v["session_timeout_minutes"].(int64)), int(v["refresh_token_expire_days"].(int64))
			return nil
		})
		s.settingsReply(w, "세션 타임아웃 설정이 업데이트되었습니다.", a, err)
	})

	s.userRoutes(mux, p)
}

// sortByField 는 오류를 pydantic 처럼 필드 순서로 둔다 (형식 오류와 범위 오류를 따로 모았을 때).
func sortByField(errs []httpapi.ValidationError, order ...string) {
	rank := func(e httpapi.ValidationError) int {
		if len(e.Loc) > 1 {
			for i, name := range order {
				if e.Loc[1] == name {
					return i
				}
			}
		}
		return len(order)
	}
	sort.SliceStable(errs, func(i, j int) bool { return rank(errs[i]) < rank(errs[j]) })
}

func (s service) userRoutes(mux *http.ServeMux, p string) {
	mux.HandleFunc("GET "+p+"/users", func(w http.ResponseWriter, r *http.Request) {
		rows, err := s.st.db.QueryContext(r.Context(), `SELECT username, email, name, role, is_active, created_at, last_login_at,
			otp_enabled, otp_verified FROM auth_users ORDER BY id`)
		if err != nil {
			s.fail(w, err)
			return
		}
		defer rows.Close()
		out := []pyjson.Object{}
		for rows.Next() {
			var username, email, name, role string
			var active, otpOn, otpOK sql.NullBool
			var created, lastLogin sql.NullTime
			if err := rows.Scan(&username, &email, &name, &role, &active, &created, &lastLogin, &otpOn, &otpOK); err != nil {
				s.fail(w, err)
				return
			}
			out = append(out, pyjson.KV("username", username, "email", email, "name", name, "role", role, "is_active", active.Bool,
				"created_at", nullISO(created), "last_login_at", nullISO(lastLogin), "otp_enabled", otpOn.Bool, "otp_verified", otpOK.Bool))
		}
		if err := rows.Err(); err != nil {
			s.fail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("POST "+p+"/users/invite", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "email", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "name", Kind: httpapi.String, Required: true}, httpapi.Spec{Name: "role", Kind: httpapi.String, Default: "viewer"})
			if name, ok := v["name"].(string); ok {
				if e := minLength("name", name, 1); e != nil {
					errs = append(errs, *e)
					sortByField(errs, "email", "name", "role")
				}
			}
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		email, name, role := v["email"].(string), v["name"].(string), v["role"].(string)
		if !contains(validRoles, role) {
			httpapi.Detail(w, http.StatusUnprocessableEntity, invalidRole)
			return
		}
		ctx := r.Context()
		if u, err := s.st.userByEmail(ctx, email); err != nil {
			s.fail(w, err)
			return
		} else if u != nil {
			httpapi.Detail(w, http.StatusConflict, "이미 등록된 이메일입니다.")
			return
		}
		temp := randomURLSafe(12)
		hash, err := bcrypt.GenerateFromPassword(bcryptInput(temp), 12)
		if err != nil {
			s.fail(w, err)
			return
		}
		username, err := s.st.insertUser(ctx, email, name, role, string(hash), "local", true)
		if errors.Is(err, errEmailTaken) {
			httpapi.Detail(w, http.StatusConflict, "이미 등록된 이메일입니다.")
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusCreated, pyjson.KV("username", username, "email", email, "name", name, "role", role, "temp_password", temp))
	})

	mux.HandleFunc("PUT "+p+"/users/{username}/role", func(w http.ResponseWriter, r *http.Request) {
		v := body(w, r, httpapi.Spec{Name: "role", Kind: httpapi.String, Required: true})
		if v == nil {
			return
		}
		role, username := v["role"].(string), r.PathValue("username")
		if !contains(validRoles, role) {
			httpapi.Detail(w, http.StatusUnprocessableEntity, invalidRole)
			return
		}
		s.updateUser(w, r, username, "UPDATE auth_users SET role = ? WHERE username = ?", []any{role, username},
			pyjson.KV("username", username, "role", role), "role_changed")
	})

	for _, active := range []bool{false, true} {
		action := map[bool]string{false: "deactivate", true: "activate"}[active]
		mux.HandleFunc("POST "+p+"/users/{username}/"+action, func(w http.ResponseWriter, r *http.Request) {
			username := r.PathValue("username")
			revoke := ""
			if !active {
				revoke = "deactivated"
			}
			s.updateUser(w, r, username, "UPDATE auth_users SET is_active = ? WHERE username = ?", []any{active, username},
				pyjson.KV("username", username, "is_active", active), revoke)
		})
	}

	mux.HandleFunc("DELETE "+p+"/users/{username}", s.deleteUser)

	// 관리자 OTP
	mux.HandleFunc("GET "+p+"/users/{username}/otp", func(w http.ResponseWriter, r *http.Request) {
		username := r.PathValue("username")
		var on, ok sql.NullBool
		var created, used sql.NullTime
		var failed sql.NullInt64
		err := s.st.db.QueryRowContext(r.Context(), `SELECT otp_enabled, otp_verified, otp_created_at, otp_last_used_at, otp_failed_attempts
			FROM auth_users WHERE username = ?`, username).Scan(&on, &ok, &created, &used, &failed)
		if errors.Is(err, sql.ErrNoRows) {
			userNotFound(w, username)
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, pyjson.KV("otp_enabled", on.Bool, "otp_verified", ok.Bool, "otp_created_at", nullISO(created),
			"otp_last_used_at", nullISO(used), "otp_failed_attempts", failed.Int64))
	})

	mux.HandleFunc("POST "+p+"/users/{username}/otp", func(w http.ResponseWriter, r *http.Request) {
		// 이름과 달리 임시 비밀번호를 만든다 (Python generate_user_otp)
		username := r.PathValue("username")
		temp := randomURLSafe(12)
		hash, err := bcrypt.GenerateFromPassword(bcryptInput(temp), 12)
		if err != nil {
			s.fail(w, err)
			return
		}
		s.updateUser(w, r, username, "UPDATE auth_users SET password_hash = ?, must_change_password = 1 WHERE username = ?",
			[]any{string(hash), username}, pyjson.KV("username", username, "otp", temp, "must_change_password", true), "password_reset")
	})

	mux.HandleFunc("POST "+p+"/users/{username}/otp/enable", func(w http.ResponseWriter, r *http.Request) {
		username := r.PathValue("username")
		// 비밀값이 없으면 아직 설정 전이라 미확인으로 (첫 로그인 때 QR 설정 화면)
		s.updateUser(w, r, username, `UPDATE auth_users SET otp_enabled = 1,
			otp_verified = CASE WHEN COALESCE(otp_secret, '') = '' THEN 0 ELSE otp_verified END,
			otp_created_at = COALESCE(otp_created_at, ?) WHERE username = ?`, []any{s.st.utcnow(), username},
			pyjson.KV("username", username, "otp_enabled", true), "")
	})

	mux.HandleFunc("POST "+p+"/users/{username}/otp/disable", func(w http.ResponseWriter, r *http.Request) {
		username := r.PathValue("username")
		s.updateUser(w, r, username, "UPDATE auth_users SET otp_enabled = 0, otp_verified = 0, otp_secret = NULL WHERE username = ?",
			[]any{username}, pyjson.KV("username", username, "otp_enabled", false), "")
	})

	mux.HandleFunc("POST "+p+"/users/{username}/otp/reset", func(w http.ResponseWriter, r *http.Request) {
		// 기존 비밀값을 버리고 다음 로그인 때 새로 설정한다 (#76)
		username := r.PathValue("username")
		s.updateUser(w, r, username, `UPDATE auth_users SET otp_enabled = 1, otp_verified = 0, otp_secret = NULL, otp_created_at = NULL,
			otp_last_used_at = NULL, otp_failed_attempts = 0 WHERE username = ?`, []any{username},
			pyjson.KV("username", username, "otp_enabled", true), "")
	})

	mux.HandleFunc("DELETE "+p+"/users/{username}/otp", func(w http.ResponseWriter, r *http.Request) {
		username := r.PathValue("username")
		s.updateUser(w, r, username, `UPDATE auth_users SET otp_enabled = 0, otp_verified = 0, otp_secret = NULL, otp_created_at = NULL,
			otp_last_used_at = NULL, otp_failed_attempts = 0 WHERE username = ?`, []any{username},
			pyjson.KV("username", username, "otp_enabled", false), "")
	})
}

// updateUser 는 사용자 한 명의 갱신이다. 없으면 404, 있으면 reply.
// clientFoundRows 라 값이 그대로여도 맞은 행 수가 1 이다.
// revoke 가 있으면 그 이유로 사용자의 세션을 끊는다 (역할·비활성화·임시 비밀번호가 바로 먹게, sessions.go).
func (s service) updateUser(w http.ResponseWriter, r *http.Request, username, query string, args []any, reply pyjson.Object,
	revoke string) {
	n, err := s.st.exec(r.Context(), query, args...)
	if err != nil {
		s.fail(w, err)
		return
	}
	if n == 0 {
		userNotFound(w, username)
		return
	}
	if revoke != "" {
		s.revokeSessions(r.Context(), revoke, username)
	}
	httpapi.JSON(w, http.StatusOK, reply)
}

var errEmailTaken = errors.New("이미 등록된 이메일")

// insertUser 는 초대한 사용자·처음 Google 로 들어온 사용자를 넣는다. 사용자 이름은 이메일 앞부분이고, 겹치면 번호를
// 붙인다 (john, john1, ...). 같은 이름을 동시에 넣으면 유일 키에 걸린 쪽이 다음 번호로 다시 넣는다 (Python 은 500 이었다).
func (s store) insertUser(ctx context.Context, email, name, role, hash, provider string, mustChange bool) (string, error) {
	base := strings.SplitN(email, "@", 2)[0]
	for suffix := 0; ; suffix++ {
		username := base
		if suffix > 0 {
			username = fmt.Sprintf("%s%d", base, suffix)
		}
		if u, err := s.userByUsername(ctx, username); err != nil {
			return "", err
		} else if u != nil {
			continue
		}
		_, err := s.exec(ctx, `INSERT INTO auth_users (id, username, email, name, password_hash, role, must_change_password, auth_provider,
			is_active, created_at, otp_enabled, otp_verified, otp_failed_attempts) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1, ?, 1, 0, 0)`,
			uuid4(), username, email, name, hash, role, mustChange, provider, s.utcnow())
		if mysql.Duplicate(err) {
			if strings.Contains(err.Error(), "email") {
				return "", errEmailTaken
			}
			continue
		}
		return username, err
	}
}

// deleteUser 는 퇴사자 등을 영구 삭제한다: API 토큰, 팀 멤버십(username·email), 사용자 행, workspace 의 사용자별 권한.
// 본인 삭제·마지막 administrator 삭제는 막는다. Python 은 관리자 수를 잠금 없이 세어 두 관리자를 동시에 지우면
// 0명이 될 수 있었다. 여기서는 한 트랜잭션에서 administrator 행을 잠그고 세고 지운다.
func (s service) deleteUser(w http.ResponseWriter, r *http.Request) {
	username, caller := r.PathValue("username"), callerFrom(r)
	ctx := r.Context()
	tx, err := s.st.db.BeginTx(ctx, nil)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback()
	// 관리자를 지울 때는 administrator 행 전체를 id 순서로 먼저 잠근다: 대상 행부터 잠그면 두 관리자를 동시에 지울 때
	// 서로 상대 행을 기다리는 교착이 난다. 잠근 뒤 대상을 다시 읽는다 (그사이 바뀌었을 수 있다).
	var role string
	if err := s.st.db.QueryRowContext(ctx, "SELECT role FROM auth_users WHERE username = ?", username).Scan(&role); err == nil && role == "administrator" {
		rows, err := tx.QueryContext(ctx, "SELECT id FROM auth_users WHERE role = 'administrator' ORDER BY id FOR UPDATE")
		if err != nil {
			s.fail(w, err)
			return
		}
		rows.Close()
	}
	var id, email string
	err = tx.QueryRowContext(ctx, "SELECT id, email, role FROM auth_users WHERE username = ? FOR UPDATE", username).Scan(&id, &email, &role)
	if errors.Is(err, sql.ErrNoRows) {
		userNotFound(w, username)
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	if caller.username != "" && (caller.username == username || caller.username == email) {
		httpapi.Detail(w, http.StatusBadRequest, "본인 계정은 삭제할 수 없습니다.")
		return
	}
	if role == "administrator" {
		var admins int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM (SELECT id FROM auth_users WHERE role = 'administrator' ORDER BY id FOR UPDATE) a").
			Scan(&admins); err != nil {
			s.fail(w, err)
			return
		}
		if admins <= 1 {
			httpapi.Detail(w, http.StatusConflict, "마지막 administrator는 삭제할 수 없습니다.")
			return
		}
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM api_tokens WHERE user_id = ?", id)
	if err != nil {
		s.fail(w, err)
		return
	}
	tokens, _ := res.RowsAffected()
	teams, err := removeFromTeams(ctx, tx, username, email)
	if err != nil {
		s.fail(w, err)
		return
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM auth_users WHERE id = ?", id); err != nil {
		s.fail(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.fail(w, err)
		return
	}
	s.audit(false, "user_deleted", "admin", or(caller.username, "unknown"), "username", username, "email", email, "user_id", id,
		"role", role, "tokens_deleted", tokens, "teams_updated", teams)
	s.revokeSessions(ctx, "deleted", email) // 사용자 행이 없으니 username 이 아니라 email 로
	s.cleanup(ctx, fmt.Sprintf("사용자 '%s'", username), "/internal/user-cleanup/"+url.PathEscape(username)+"?email="+url.QueryEscape(email),
		"per-user 권한")
	httpapi.JSON(w, http.StatusOK, pyjson.KV("username", username, "teams_updated", teams, "tokens_deleted", tokens))
}

// cleanup 은 workspace 서비스의 정리 API 를 세 번까지 부른다 (Python 과 같다: 실패해도 응답은 성공).
func (s service) cleanup(ctx context.Context, what, path, kind string) {
	base := or(s.cfg.cleanupURL, "http://workspace-service:8000")
	client := &http.Client{Timeout: 5 * time.Second}
	for attempt := 1; attempt <= 3; attempt++ {
		req, _ := http.NewRequestWithContext(context.WithoutCancel(ctx), http.MethodPost, base+path, nil)
		resp, err := client.Do(req)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				s.log.Info(fmt.Sprintf("%s workspace-service %s 정리 완료", what, kind))
				return
			}
			s.log.Warn(fmt.Sprintf("%s %s 정리 실패 (시도 %d/3): status=%d", what, kind, attempt, resp.StatusCode))
			continue
		}
		s.log.Warn(fmt.Sprintf("%s %s 정리 실패 (시도 %d/3): %s", what, kind, attempt, err))
	}
	s.log.Warn(fmt.Sprintf("%s workspace-service %s 정리 3회 시도 모두 실패. 고아 데이터가 남아있을 수 있습니다.", what, kind))
}
