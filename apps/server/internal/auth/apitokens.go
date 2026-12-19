package auth

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
	"osi/internal/pytime"
)

// API 토큰 CRUD (Python auth/routes/token.py · services/token_service.py). 소유자는 JWT 의 사용자다.

const (
	tokenPrefix      = "osi-"
	maxTokensPerUser = 20
	defaultTokenDays = 90
)

var scopeTypes = []string{"organization", "project", "workspace"}

const scopeExpected = "'organization', 'project' or 'workspace'"

func literalError(name string, v any) httpapi.ValidationError {
	return httpapi.ValidationError{Type: "literal_error", Loc: []any{"body", name}, Msg: "Input should be " + scopeExpected, Input: v,
		Ctx: map[string]any{"expected": scopeExpected}}
}

// modelError 는 pydantic model_validator 의 ValueError 다 (loc 은 본문 전체, ctx.error 는 {}).
func modelError(obj map[string]any, msg string) httpapi.ValidationError {
	return httpapi.ValidationError{Type: "value_error", Loc: []any{"body"}, Msg: "Value error, " + msg, Input: obj,
		Ctx: map[string]any{"error": map[string]any{}}}
}

// parseDatetime 은 pydantic datetime 이다: ISO 8601(날짜만이면 자정), 시간대 없으면 naive, 숫자는 유닉스 초(2e10 넘으면 밀리초).
// shortcut: 형식이 틀렸을 때의 메시지는 pydantic(speedate) 의 자세한 이유 대신 두 가지만 낸다. 422 인 것은 같다.
func parseDatetime(v any, at []any) (time.Time, *httpapi.ValidationError) {
	switch x := v.(type) {
	case json.Number:
		f, err := x.Float64()
		if err == nil {
			if math.Abs(f) > 2e10 {
				f /= 1000
			}
			sec, frac := math.Modf(f)
			return time.Unix(int64(sec), int64(math.Round(frac*1e6))*1000).UTC(), nil
		}
	case string:
		s := x
		if len(s) > 10 && s[10] == ' ' {
			s = s[:10] + "T" + s[11:]
		}
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999999", "2006-01-02T15:04", "2006-01-02"} {
			if t, err := time.Parse(layout, s); err == nil {
				return t, nil
			}
		}
		if t, err := time.Parse("2006-01-02T15:04Z07:00", s); err == nil {
			return t, nil
		}
		reason := "invalid character in year"
		if len(x) < 10 {
			reason = "input is too short"
		}
		return time.Time{}, &httpapi.ValidationError{Type: "datetime_from_date_parsing", Loc: at,
			Msg: "Input should be a valid datetime or date, " + reason, Input: v, Ctx: map[string]any{"error": reason}}
	}
	return time.Time{}, &httpapi.ValidationError{Type: "datetime_type", Loc: at, Msg: "Input should be a valid datetime", Input: v}
}

// currentUserID 는 Python _get_current_user_id 다: 액세스 토큰의 email(없으면 username)로 사용자를 찾는다.
func (s service) currentUserID(w http.ResponseWriter, r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if !strings.HasPrefix(h, "Bearer ") {
		httpapi.Detail(w, http.StatusUnauthorized, "인증이 필요합니다.")
		return "", false
	}
	payload := s.sign.verify(strings.SplitN(h, " ", 2)[1], "access")
	if payload == nil {
		httpapi.Detail(w, http.StatusUnauthorized, "유효하지 않은 토큰입니다.")
		return "", false
	}
	if id := claim(payload, "user_id"); id != "" {
		return id, true
	}
	email, username := claim(payload, "email"), claim(payload, "username")
	var u *userRow
	var err error
	switch {
	case email != "":
		u, err = s.st.userByEmail(r.Context(), email)
	case username != "":
		u, err = s.st.userByUsername(r.Context(), username)
	default:
		httpapi.Detail(w, http.StatusUnauthorized, "사용자를 식별할 수 없습니다.")
		return "", false
	}
	if err != nil {
		s.fail(w, err)
		return "", false
	}
	if u == nil {
		httpapi.Detail(w, http.StatusUnauthorized, "사용자를 찾을 수 없습니다.")
		return "", false
	}
	return u.id, true
}

type tokenRow struct {
	id, description, scopeType string
	resources                  []string
	createdAt, expiresAt       time.Time
	lastUsed                   sql.NullTime
	active                     bool
}

const tokenColumns = "id, description, scope_type, scope_resources, created_at, expires_at, last_used_at, is_active"

func scanToken(row interface{ Scan(...any) error }) (*tokenRow, error) {
	var t tokenRow
	var resources sql.NullString
	var active sql.NullBool
	err := row.Scan(&t.id, &t.description, &t.scopeType, &resources, &t.createdAt, &t.expiresAt, &t.lastUsed, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.active, t.resources = active.Bool, []string{}
	if resources.Valid {
		json.Unmarshal([]byte(resources.String), &t.resources)
		if t.resources == nil {
			t.resources = []string{}
		}
	}
	return &t, nil
}

func naiveTime(t time.Time) pytime.Time { return pytime.Time{Time: t.UTC(), Naive: true} }

func nullTime(t sql.NullTime) *pytime.Time {
	if !t.Valid {
		return nil
	}
	v := naiveTime(t.Time)
	return &v
}

// listItem 은 Python TokenListItem 이다.
func (t tokenRow) listItem(active bool) pyjson.Object {
	return pyjson.KV("id", t.id, "description", t.description, "scope_type", t.scopeType, "scope_resources", t.resources,
		"created_at", naiveTime(t.createdAt), "expires_at", naiveTime(t.expiresAt), "last_used_at", nullTime(t.lastUsed), "is_active", active)
}

func tokenNotFound(w http.ResponseWriter) {
	httpapi.Detail(w, http.StatusNotFound, "토큰을 찾을 수 없습니다")
}

func (s service) apiTokenRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/tokens", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		var expires *time.Time
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "description", Kind: httpapi.String, Required: true})
			if d, ok := v["description"].(string); ok {
				for _, e := range []*httpapi.ValidationError{minLength("description", d, 1), maxLength("description", d, 255)} {
					if e != nil {
						errs = append(errs, *e)
					}
				}
			}
			if raw, ok := obj["expires_at"]; ok && raw != nil {
				if t, e := parseDatetime(raw, []any{"body", "expires_at"}); e != nil {
					errs = append(errs, *e)
				} else {
					expires = &t
				}
			}
			scope, present := obj["scope_type"]
			if str, ok := scope.(string); !present {
				errs = append(errs, httpapi.ValidationError{Type: "missing", Loc: []any{"body", "scope_type"}, Msg: "Field required", Input: obj})
			} else if !ok || !contains(scopeTypes, str) {
				errs = append(errs, literalError("scope_type", scope))
			} else {
				v["scope_type"] = str
			}
			rv, rerrs := httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "scope_resources", Kind: httpapi.StringList, Default: []string{}})
			errs = append(errs, rerrs...)
			v["scope_resources"] = rv["scope_resources"]
			sortByField(errs, "description", "expires_at", "scope_type", "scope_resources")
			if len(errs) == 0 && v["scope_type"] == "workspace" && len(v["scope_resources"].([]string)) == 0 {
				errs = append(errs, modelError(obj, "Workspace 스코프는 하나 이상의 Workspace ID가 필요합니다"))
			}
		}
		if len(errs) > 0 {
			httpapi.Validation(w, errs)
			return
		}
		userID, ok := s.currentUserID(w, r)
		if !ok {
			return
		}
		now := s.st.utcnow()
		if expires != nil && expires.UTC().After(now.Add(defaultTokenDays*24*time.Hour)) {
			httpapi.Detail(w, http.StatusBadRequest, "허용 기간 초과: 최대 90일까지 설정 가능합니다")
			return
		}
		exp := now.Add(defaultTokenDays * 24 * time.Hour)
		if expires != nil {
			exp = expires.UTC() // 시간대가 있으면 UTC 로 (Python 은 시간대를 버리고 벽시계 시각을 저장했다)
		}
		id, plain, err := s.createToken(r.Context(), userID, v["description"].(string), v["scope_type"].(string), v["scope_resources"].([]string), exp)
		if errors.Is(err, errTooManyTokens) {
			httpapi.Detail(w, http.StatusBadRequest, "활성 토큰 수가 최대 한도(20개)에 도달했습니다")
			return
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		t, err := scanToken(s.st.db.QueryRowContext(r.Context(), "SELECT "+tokenColumns+" FROM api_tokens WHERE id = ?", id))
		if err != nil || t == nil {
			s.fail(w, errors.Join(err, errors.New("토큰을 다시 읽지 못했다")))
			return
		}
		s.audit(false, "token_created", "user_id", userID, "token_id", id, "scope_type", t.scopeType, "description", t.description)
		httpapi.JSON(w, http.StatusCreated, pyjson.KV("id", t.id, "token", plain, "description", t.description, "scope_type", t.scopeType,
			"scope_resources", t.resources, "created_at", naiveTime(t.createdAt), "expires_at", naiveTime(t.expiresAt)))
	})

	mux.HandleFunc("GET /api/v1/tokens", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := s.currentUserID(w, r)
		if !ok {
			return
		}
		rows, err := s.st.db.QueryContext(r.Context(), "SELECT "+tokenColumns+" FROM api_tokens WHERE user_id = ? ORDER BY id", userID)
		if err != nil {
			s.fail(w, err)
			return
		}
		defer rows.Close()
		now := s.st.utcnow()
		out := []pyjson.Object{}
		for rows.Next() {
			t, err := scanToken(rows)
			if err != nil {
				s.fail(w, err)
				return
			}
			out = append(out, t.listItem(t.active && t.expiresAt.After(now)))
		}
		if err := rows.Err(); err != nil {
			s.fail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("DELETE /api/v1/tokens/expired", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := s.currentUserID(w, r)
		if !ok {
			return
		}
		n, err := s.st.exec(r.Context(), "DELETE FROM api_tokens WHERE user_id = ? AND expires_at < ?", userID, s.st.utcnow())
		if err != nil {
			s.fail(w, err)
			return
		}
		s.log.Info("만료 토큰 일괄 폐기", "user", userID, "count", n)
		httpapi.JSON(w, http.StatusOK, pyjson.KV("revoked_count", n))
	})

	mux.HandleFunc("DELETE /api/v1/tokens/{token_id}", func(w http.ResponseWriter, r *http.Request) {
		userID, ok := s.currentUserID(w, r)
		if !ok {
			return
		}
		id, ctx := r.PathValue("token_id"), r.Context()
		// 활성 토큰은 비활성으로, 이미 비활성이면 지운다 (Python 과 같다: 두 번 부르면 지워진다)
		n, err := s.st.exec(ctx, "UPDATE api_tokens SET is_active = 0, revoked_at = ? WHERE id = ? AND user_id = ? AND is_active = 1",
			s.st.utcnow(), id, userID)
		if err == nil && n == 0 {
			n, err = s.st.exec(ctx, "DELETE FROM api_tokens WHERE id = ? AND user_id = ?", id, userID)
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		if n == 0 {
			tokenNotFound(w)
			return
		}
		s.audit(false, "token_revoked", "user_id", userID, "token_id", id)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("PATCH /api/v1/tokens/{token_id}", s.updateToken)
}

var errTooManyTokens = errors.New("활성 토큰 한도")

// createToken 은 사용자 행을 잠그고 활성 토큰 수를 센 뒤 넣는다. Python 은 세고 따로 넣어 동시에 만들면 20개를 넘었다.
func (s service) createToken(ctx context.Context, userID, description, scope string, resources []string, expires time.Time) (string, string, error) {
	tx, err := s.st.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()
	var one int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM auth_users WHERE id = ? FOR UPDATE", userID).Scan(&one); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", "", err
	}
	var active int
	if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM api_tokens WHERE user_id = ? AND is_active = 1", userID).Scan(&active); err != nil {
		return "", "", err
	}
	if active >= maxTokensPerUser {
		return "", "", errTooManyTokens
	}
	plain := tokenPrefix + randomURLSafe(40)
	sum := sha256.Sum256([]byte(plain))
	raw, _ := json.Marshal(resources)
	id := uuid4()
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_tokens (id, user_id, description, token_hash, scope_type, scope_resources, created_at,
		expires_at, is_active) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 1)`, id, userID, description, hex.EncodeToString(sum[:]), scope, raw,
		s.st.utcnow().Truncate(time.Microsecond), expires.Truncate(time.Microsecond)); err != nil {
		return "", "", err
	}
	return id, plain, tx.Commit()
}

func (s service) updateToken(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var description, scope *string
	var resources []string
	resourcesSet := false
	if errs == nil {
		v, verrs := httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "description", Kind: httpapi.NullableString, Default: (*string)(nil)})
		errs = append(errs, verrs...)
		if d, ok := v["description"].(*string); ok && d != nil {
			description = d
			for _, e := range []*httpapi.ValidationError{minLength("description", *d, 1), maxLength("description", *d, 255)} {
				if e != nil {
					errs = append(errs, *e)
				}
			}
		}
		if raw, present := obj["scope_type"]; present && raw != nil {
			if str, ok := raw.(string); ok && contains(scopeTypes, str) {
				scope = &str
			} else {
				errs = append(errs, literalError("scope_type", raw))
			}
		}
		if raw, present := obj["scope_resources"]; present && raw != nil {
			rv, rerrs := httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "scope_resources", Kind: httpapi.StringList, Required: true})
			errs = append(errs, rerrs...)
			if list, ok := rv["scope_resources"].([]string); ok {
				resources, resourcesSet = list, true
			}
		}
		sortByField(errs, "description", "scope_type", "scope_resources")
		if len(errs) == 0 {
			switch {
			case description == nil && scope == nil && !resourcesSet:
				errs = append(errs, modelError(obj, "수정할 항목이 하나 이상 필요합니다"))
			case scope != nil && *scope == "organization" && len(resources) > 0:
				errs = append(errs, modelError(obj, "Organization 스코프는 리소스를 지정할 수 없습니다"))
			case scope != nil && *scope == "workspace" && len(resources) == 0:
				errs = append(errs, modelError(obj, "Workspace 스코프는 하나 이상의 Workspace ID가 필요합니다"))
			case scope != nil && *scope == "project" && len(resources) == 0:
				errs = append(errs, modelError(obj, "Project 스코프는 하나 이상의 Project가 필요합니다"))
			}
		}
	}
	if len(errs) > 0 {
		httpapi.Validation(w, errs)
		return
	}
	userID, ok := s.currentUserID(w, r)
	if !ok {
		return
	}
	ctx, id := r.Context(), r.PathValue("token_id")
	tx, err := s.st.db.BeginTx(ctx, nil)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback()
	t, err := scanToken(tx.QueryRowContext(ctx, "SELECT "+tokenColumns+" FROM api_tokens WHERE id = ? AND user_id = ? FOR UPDATE", id, userID))
	if err != nil {
		s.fail(w, err)
		return
	}
	if t == nil {
		tokenNotFound(w)
		return
	}
	oldScope, oldResources := t.scopeType, t.resources
	scopeChange := scope != nil || resourcesSet
	newScope, newResources := oldScope, oldResources
	if scope != nil {
		newScope = *scope
	}
	if resourcesSet {
		newResources = resources
	}
	if scopeChange {
		if newScope == "organization" {
			if len(resources) > 0 {
				httpapi.Detail(w, http.StatusBadRequest, "Organization 스코프는 리소스를 지정할 수 없습니다")
				return
			}
			newResources = []string{} // 전체 접근이라 리소스 목록을 두지 않는다
		} else if len(newResources) == 0 {
			label := "Project"
			if newScope == "workspace" {
				label = "Workspace"
			}
			httpapi.Detail(w, http.StatusBadRequest, newScope+" 스코프는 하나 이상의 "+label+"가 필요합니다")
			return
		}
	}
	if description != nil {
		t.description = *description
	}
	if scopeChange {
		t.scopeType, t.resources = newScope, newResources
	}
	raw, _ := json.Marshal(t.resources)
	if _, err := tx.ExecContext(ctx, "UPDATE api_tokens SET description = ?, scope_type = ?, scope_resources = ? WHERE id = ?",
		t.description, t.scopeType, raw, id); err != nil {
		s.fail(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		s.fail(w, err)
		return
	}
	if scopeChange && (newScope != oldScope || strings.Join(newResources, "\x00") != strings.Join(oldResources, "\x00")) {
		s.audit(false, "token_scope_updated", "user_id", userID, "token_id", id, "old_scope_type", oldScope,
			"old_scope_resources", oldResources, "new_scope_type", newScope, "new_scope_resources", newResources)
	}
	httpapi.JSON(w, http.StatusOK, t.listItem(t.active))
}
