package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// 정책 카탈로그 (Python routes/policies.py·services/policy.py, /api/v1/admin/policies). 프로젝트 쪽 부착·해제·유효 정책은 8b.
func (s *service) policyRoutes(mux *http.ServeMux) {
	p := "/api/v1/admin/policies"
	mux.HandleFunc("GET "+p, s.listPolicies)
	mux.HandleFunc("POST "+p, s.createPolicy)
	mux.HandleFunc("GET "+p+"/{policy_id}", s.getPolicy)
	mux.HandleFunc("PUT "+p+"/{policy_id}", s.updatePolicy)
	mux.HandleFunc("DELETE "+p+"/{policy_id}", s.deletePolicy)
	mux.HandleFunc("GET "+p+"/{policy_id}/projects", s.listPolicyProjects)
	mux.HandleFunc("PUT "+p+"/{policy_id}/projects", s.setPolicyProjects)
}

const policyColumns = "id, organization_id, name, description, rego, enforcement_level, scope, enabled, created_by, created_at, updated_at"

const policyNotFound = "정책을 찾을 수 없습니다."

func scanPolicy(row interface{ Scan(...any) error }) (pyjson.Object, error) {
	var id, org, name, desc, rego, level, scope string
	var enabled bool
	var createdBy sql.NullString
	var created, updated sql.NullTime
	if err := row.Scan(&id, &org, &name, &desc, &rego, &level, &scope, &enabled, &createdBy, &created, &updated); err != nil {
		return nil, err
	}
	return pyjson.KV("id", id, "organization_id", org, "name", name, "description", desc, "rego", rego, "enforcement_level", level,
		"scope", scope, "enabled", enabled, "created_by", nullString(createdBy), "created_at", nullTime(created),
		"updated_at", nullTime(updated)), nil
}

func nullString(v sql.NullString) any {
	if v.Valid {
		return v.String
	}
	return nil
}

func nullTime(v sql.NullTime) any {
	if v.Valid {
		return naiveISO(v.Time)
	}
	return nil
}

func (s *service) listPolicies(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT "+policyColumns+" FROM policies ORDER BY created_at DESC")
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	defer rows.Close()
	out := []pyjson.Object{}
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, out)
}

// policyFields 는 PolicyCreate·PolicyUpdate 의 필드다 (같은 제약, Update 는 모두 선택이고 None 을 받는다).
func policyFields(create bool) []str {
	f := []str{
		{name: "name", min: 1, max: 255},
		{name: "description", max: 1000, def: ptr("")},
		{name: "rego", min: 1},
		{name: "enforcement_level", pattern: "^(mandatory|advisory)$", def: ptr("mandatory")},
		{name: "scope", pattern: "^(organization|project)$", def: ptr("project")},
	}
	for i := range f {
		if create {
			f[i].required = f[i].def == nil
		} else {
			f[i].def, f[i].nullable = nil, true
		}
	}
	return f
}

// readPolicy 는 본문을 검증해 컬럼 → 값으로 돌려준다 (Update 는 준 필드만, None 은 빼고).
func readPolicy(r *http.Request, create bool) (map[string]any, []httpapi.ValidationError) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		return nil, errs
	}
	out := map[string]any{}
	for _, f := range policyFields(create) {
		v, e := f.read(obj, []any{"body"})
		if e != nil {
			errs = append(errs, *e)
		} else if v != nil {
			out[f.name] = *v
		}
	}
	if raw, ok := obj["enabled"]; ok && raw != nil {
		v, e := httpapi.Convert(raw, []any{"body", "enabled"}, httpapi.Spec{Name: "enabled", Kind: httpapi.Bool})
		if e != nil {
			errs = append(errs, *e)
		} else {
			out["enabled"] = v
		}
	} else if create {
		out["enabled"] = true
	}
	return out, errs
}

// validateRego 는 execution 의 내부 엔드포인트로 Rego 를 검증한다 (opa 는 실행 엔진 이미지에만 있다). 문제면 상태·문구를 돌려준다.
func (s *service) validateRego(ctx context.Context, rego string) (int, string) {
	body, _ := json.Marshal(map[string]string{"rego": rego})
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.execURL+"/internal/policy/validate", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return http.StatusBadGateway, "정책 검증 서비스 연결 실패: " + err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return http.StatusBadGateway, "정책 검증 서비스 오류"
	}
	var out struct {
		Valid bool    `json:"valid"`
		Error *string `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return http.StatusBadGateway, "정책 검증 서비스 오류"
	}
	if !out.Valid {
		if out.Error != nil && *out.Error != "" {
			return http.StatusBadRequest, *out.Error
		}
		return http.StatusBadRequest, "Rego 정책이 유효하지 않습니다."
	}
	return 0, ""
}

func (s *service) createPolicy(w http.ResponseWriter, r *http.Request) {
	v, errs := readPolicy(r, true)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx := r.Context()
	if status, msg := s.validateRego(ctx, v["rego"].(string)); status != 0 {
		httpError(w, r, status, msg)
		return
	}
	o, err := s.defaultOrg(ctx, false)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	id, now := "pol_"+randomHex(12), utcnow()
	_, err = s.db.ExecContext(ctx, `INSERT INTO policies (id, organization_id, name, description, rego, enforcement_level, scope, enabled,
		created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, id, o.id, v["name"], v["description"], v["rego"],
		v["enforcement_level"], v["scope"], v["enabled"], callerFrom(r).actor(), now, now)
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, "이미 사용 중인 이름입니다.")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.replyPolicy(w, r, id, http.StatusCreated)
}

func (s *service) replyPolicy(w http.ResponseWriter, r *http.Request, id string, status int) {
	p, err := scanPolicy(s.db.QueryRowContext(r.Context(), "SELECT "+policyColumns+" FROM policies WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, policyNotFound)
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, status, p)
}

func (s *service) getPolicy(w http.ResponseWriter, r *http.Request) {
	s.replyPolicy(w, r, r.PathValue("policy_id"), http.StatusOK)
}

func (s *service) updatePolicy(w http.ResponseWriter, r *http.Request) {
	v, errs := readPolicy(r, false)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx, id := r.Context(), r.PathValue("policy_id")
	var exists string
	if err := s.db.QueryRowContext(ctx, "SELECT id FROM policies WHERE id = ?", id).Scan(&exists); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpError(w, r, http.StatusNotFound, policyNotFound) // 없으면 rego 검증보다 먼저 404 (Python 과 같다)
			return
		}
		internalError(w, r, s.log, err)
		return
	}
	if rego, ok := v["rego"].(string); ok {
		if status, msg := s.validateRego(ctx, rego); status != 0 {
			httpError(w, r, status, msg)
			return
		}
	}
	sets, args := []string{"updated_at = ?"}, []any{utcnow()}
	for _, col := range []string{"name", "description", "rego", "enforcement_level", "scope", "enabled"} {
		if val, ok := v[col]; ok {
			sets, args = append(sets, col+" = ?"), append(args, val)
		}
	}
	_, err := s.db.ExecContext(ctx, "UPDATE policies SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, id)...)
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, "이미 사용 중인 이름입니다.")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.replyPolicy(w, r, id, http.StatusOK)
}

func (s *service) deletePolicy(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("policy_id")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM project_policy WHERE policy_id = ?", id); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM policies WHERE id = ?", id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpError(w, r, http.StatusNotFound, policyNotFound)
		return
	}
	if err := tx.Commit(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// policyProjects 는 정책이 붙은 (지우지 않은) 프로젝트다, 이름순.
func policyProjects(ctx context.Context, q interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, id string) (pyjson.Object, error) {
	rows, err := q.QueryContext(ctx, `SELECT p.id, p.name FROM projects p JOIN project_policy pp ON pp.project_id = p.id
		WHERE pp.policy_id = ? AND p.deleted_at IS NULL ORDER BY p.name`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []pyjson.Object{}
	for rows.Next() {
		var pid, name string
		if err := rows.Scan(&pid, &name); err != nil {
			return nil, err
		}
		items = append(items, pyjson.KV("project_id", pid, "project_name", name))
	}
	return pyjson.KV("items", items, "total", len(items)), rows.Err()
}

func (s *service) listPolicyProjects(w http.ResponseWriter, r *http.Request) {
	out, err := policyProjects(r.Context(), s.db, r.PathValue("policy_id"))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, out)
}

// setPolicyProjects 는 정책의 부착 집합을 바꾼다. 정책 행을 잠가 동시에 바꿔도 한쪽 결과가 섞이지 않는다
// (Python 은 잠금 없이 읽고 고쳐 썼다). 없는·지운 프로젝트 id 는 무시한다.
func (s *service) setPolicyProjects(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var want []string
	if errs == nil {
		v, e := httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "project_ids", Kind: httpapi.StringList, Default: []string{}})
		errs = e
		if e == nil {
			want = v["project_ids"].([]string)
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx, id := r.Context(), r.PathValue("policy_id")
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	defer tx.Rollback()
	var locked string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM policies WHERE id = ? FOR UPDATE", id).Scan(&locked); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			httpError(w, r, http.StatusNotFound, policyNotFound)
			return
		}
		internalError(w, r, s.log, err)
		return
	}
	keep := map[string]bool{}
	for _, pid := range want {
		keep[pid] = true
	}
	args := []any{id}
	for pid := range keep {
		args = append(args, pid)
	}
	del := "DELETE FROM project_policy WHERE policy_id = ?"
	if len(keep) > 0 {
		del += " AND project_id NOT IN (?" + strings.Repeat(", ?", len(keep)-1) + ")"
	}
	if _, err := tx.ExecContext(ctx, del, args...); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	now := utcnow()
	for pid := range keep {
		// 지우지 않은 프로젝트에만, 이미 붙어 있으면 그대로
		if _, err := tx.ExecContext(ctx, `INSERT INTO project_policy (id, project_id, policy_id, created_at)
			SELECT ?, p.id, ?, ? FROM projects p WHERE p.id = ? AND p.deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM project_policy pp WHERE pp.project_id = p.id AND pp.policy_id = ?)`,
			"pp_"+randomHex(12), id, now, pid, id); err != nil {
			internalError(w, r, s.log, fmt.Errorf("정책 부착: %w", err))
			return
		}
	}
	out, err := policyProjects(ctx, tx, id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if err := tx.Commit(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, out)
}
