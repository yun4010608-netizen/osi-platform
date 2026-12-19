package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// 조직 라우트 (Python routes/org.py, /api/v1/org). 이름 바꾸기(PUT /) 는 8e 에서 옮긴다.
func (s *service) orgRoutes(mux *http.ServeMux) {
	p := "/api/v1/org"
	mux.HandleFunc("GET "+p+"/{$}", s.getOrg)
	mux.HandleFunc("PUT "+p+"/{$}", s.updateOrg)
	mux.HandleFunc("GET "+p+"/members", s.listMembers)
	mux.HandleFunc("POST "+p+"/members/invite", s.inviteMember)
	mux.HandleFunc("PUT "+p+"/members/{user_id}/role", s.updateMemberRole)
	mux.HandleFunc("DELETE "+p+"/members/{user_id}", s.removeMember)
	mux.HandleFunc("GET "+p+"/runtime-settings", s.getRuntimeSettings)
	mux.HandleFunc("PUT "+p+"/runtime-settings", s.updateRuntimeSettings)
}

type organization struct {
	id, name, slug string
	pendingName    sql.NullString
	createdAt      sql.NullTime
}

// defaultOrg 는 단일(기본) 조직이다 (정렬 없는 LIMIT 1, Python 과 같다). 없으면 만든다: 두 인스턴스가 겹쳐도 slug 유일 키에
// 걸린 쪽은 무시하고 만든 쪽의 행을 읽는다 (Python 은 진 쪽이 500). migrate 면 만든 쪽이 다른 조직을 가리키는 프로젝트·워크스페이스를
// 옮긴다 (조직 라우트만, 정책은 옮기지 않는다).
func (s *service) defaultOrg(ctx context.Context, migrate bool) (organization, error) {
	o, err := s.readOrg(ctx)
	if err == nil || !errors.Is(err, sql.ErrNoRows) {
		return o, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT IGNORE INTO organizations (id, name, slug, default_terraform_version, cost_estimation_enabled,
		created_at, max_concurrent_runs, container_cpu_limit, container_memory_limit_mb, container_cpu_request, container_memory_request_mb,
		execution_timeout_seconds) VALUES (?, 'Default Organization', 'default', '1.6.0', 1, ?, 10, 2, 4096, 1, 512, 7200)`,
		"org-"+randomHex(12), utcnow())
	if err != nil {
		return o, err
	}
	if n, _ := res.RowsAffected(); n == 1 && migrate {
		if o, err = s.readOrg(ctx); err != nil {
			return o, err
		}
		for _, table := range []string{"projects", "workspaces"} {
			if _, err := s.db.ExecContext(ctx, "UPDATE "+table+` SET organization_id = ? WHERE organization_id IS NULL OR organization_id = ''
				OR organization_id NOT IN (SELECT id FROM organizations)`, o.id); err != nil {
				return o, err
			}
		}
		return o, nil
	}
	return s.readOrg(ctx)
}

func (s *service) readOrg(ctx context.Context) (organization, error) {
	var o organization
	err := s.db.QueryRowContext(ctx, "SELECT id, name, pending_name, slug, created_at FROM organizations LIMIT 1").
		Scan(&o.id, &o.name, &o.pendingName, &o.slug, &o.createdAt)
	return o, err
}

func (s *service) getOrg(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := s.defaultOrg(ctx, true)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	var members int64
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM org_memberships WHERE organization_id = ?", o.id).Scan(&members); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	// 프로젝트 수는 호출자가 팀 게이트로 닿는 프로젝트만 센다 (지운 프로젝트도 센다, Python 과 같다)
	ids, all, err := s.accessibleProjects(ctx, callerFrom(r))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	var projects int64
	if all || len(ids) > 0 {
		q, args := "SELECT COUNT(*) FROM projects WHERE organization_id = ?", []any{o.id}
		if !all {
			q += " AND id IN (?" + strings.Repeat(", ?", len(ids)-1) + ")"
			for _, id := range ids {
				args = append(args, id)
			}
		}
		if err := s.db.QueryRowContext(ctx, q, args...).Scan(&projects); err != nil {
			internalError(w, r, s.log, err)
			return
		}
	}
	created := "2026-01-01T00:00:00Z"
	if o.createdAt.Valid {
		created = naiveISO(o.createdAt.Time) + "Z"
	}
	var pending any
	if o.pendingName.Valid {
		pending = o.pendingName.String
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("id", o.id, "name", o.name, "pending_name", pending, "description", "", "slug", o.slug,
		"plan", "team", "member_count", members, "project_count", projects, "created_at", created, "updated_at", created))
}

func (s *service) listMembers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := s.defaultOrg(ctx, true)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	rows, err := s.db.QueryContext(ctx, "SELECT user_id, org_role FROM org_memberships WHERE organization_id = ?", o.id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	type member struct{ userID, role string }
	var members []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.userID, &m.role); err != nil {
			rows.Close()
			internalError(w, r, s.log, err)
			return
		}
		members = append(members, m)
	}
	rows.Close()
	out := []pyjson.Object{}
	if len(members) > 0 {
		ids := make([]string, len(members))
		for i, m := range members {
			ids[i] = m.userID
		}
		infos := s.userInfos(ctx, ids)
		for _, m := range members {
			info := infos[m.userID]
			out = append(out, pyjson.KV("username", or(info["username"], m.userID), "email", info["email"], "name", info["name"],
				"org_role", m.role, "user_id", m.userID))
		}
	}
	httpapi.JSON(w, http.StatusOK, out)
}

// userInfos 는 auth /internal/users/batch 로 사용자 정보를 id 로 찾는다 (5초). 실패하면 빈 표 (Python 과 같다).
func (s *service) userInfos(ctx context.Context, ids []string) map[string]map[string]string {
	out := map[string]map[string]string{}
	body, _ := json.Marshal(map[string]any{"user_ids": ids})
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.authURL+"/internal/users/batch", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	var users []map[string]any
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&users) != nil {
		return out
	}
	for _, u := range users {
		id, _ := u["id"].(string)
		info := map[string]string{}
		for _, k := range []string{"username", "email", "name"} {
			info[k], _ = u[k].(string)
		}
		out[id] = info
	}
	return out
}

func (s *service) inviteMember(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var email, role *string
	if errs == nil {
		var e1, e2 *httpapi.ValidationError
		email, e1 = str{name: "email", required: true}.read(obj, []any{"body"})
		role, e2 = str{name: "org_role", def: ptr("member")}.read(obj, []any{"body"})
		errs = collect(e1, e2)
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx := r.Context()
	o, err := s.defaultOrg(ctx, true)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	users, err := s.authUsers(ctx)
	if err != nil {
		httpError(w, r, http.StatusBadGateway, "Auth service 통신 실패")
		return
	}
	var username *string
	for _, u := range users {
		if e, _ := u["email"].(string); e == *email {
			name, _ := u["username"].(string)
			username = &name
			break
		}
	}
	if username == nil {
		httpError(w, r, http.StatusNotFound, "해당 이메일의 사용자를 찾을 수 없습니다.")
		return
	}
	// user_id 에 username 을 넣는다 (Python 과 같다, 설계 결함 9 — auth 의 사용자 목록에 id 가 없어 뒤로 미뤘다)
	_, err = s.db.ExecContext(ctx, "INSERT INTO org_memberships (id, organization_id, user_id, org_role, created_at) VALUES (?, ?, ?, ?, ?)",
		uuid4(), o.id, *username, *role, utcnow())
	if mysql.Duplicate(err) { // 확인 후 넣기 대신 유일 키(uq_org_user)로 — 동시에 와도 409 하나
		httpError(w, r, http.StatusConflict, "이미 조직에 소속된 멤버입니다.")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("message", "멤버가 추가되었습니다."))
}

// authUsers 는 auth GET /api/v1/admin/users 다 (5초). 연결 실패만 오류이고 200 이 아니면 빈 목록 (Python 과 같다).
func (s *service) authUsers(ctx context.Context) ([]map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.authURL+"/api/v1/admin/users", nil)
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var users []map[string]any
	if resp.StatusCode != http.StatusOK {
		return users, nil
	}
	if err := json.NewDecoder(resp.Body).Decode(&users); err != nil {
		return nil, err
	}
	return users, nil
}

func (s *service) updateMemberRole(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var role *string
	if errs == nil {
		var e *httpapi.ValidationError
		role, e = str{name: "org_role", required: true}.read(obj, []any{"body"})
		errs = collect(e)
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx := r.Context()
	o, err := s.defaultOrg(ctx, true)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	res, err := s.db.ExecContext(ctx, "UPDATE org_memberships SET org_role = ? WHERE organization_id = ? AND user_id = ?",
		*role, o.id, r.PathValue("user_id"))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 { // clientFoundRows: 값이 같아도 맞은 행 수
		httpError(w, r, http.StatusNotFound, "멤버를 찾을 수 없습니다.")
		return
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("message", "역할이 변경되었습니다."))
}

func (s *service) removeMember(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := s.defaultOrg(ctx, true)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	res, err := s.db.ExecContext(ctx, "DELETE FROM org_memberships WHERE organization_id = ? AND user_id = ?", o.id, r.PathValue("user_id"))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		httpError(w, r, http.StatusNotFound, "멤버를 찾을 수 없습니다.")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// runtimeFields 는 조직 실행 설정이다: 컬럼, 기본값(값이 0·NULL 이면 이것, Python 의 `x or 기본`), 실수인지.
var runtimeFields = []struct {
	name  string
	def   float64
	float bool
}{
	{"max_concurrent_runs", 10, false}, {"container_cpu_request", 1, true}, {"container_cpu_limit", 2, true},
	{"container_memory_request_mb", 512, false}, {"container_memory_limit_mb", 4096, false}, {"execution_timeout_seconds", 7200, false},
}

func (s *service) runtimeSettings(ctx context.Context) (pyjson.Object, bool, error) {
	vals := make([]sql.NullFloat64, len(runtimeFields))
	dest := make([]any, len(vals))
	cols := make([]string, len(vals))
	for i := range vals {
		dest[i], cols[i] = &vals[i], runtimeFields[i].name
	}
	err := s.db.QueryRowContext(ctx, "SELECT "+strings.Join(cols, ", ")+" FROM organizations LIMIT 1").Scan(dest...)
	found := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	out := pyjson.Object{}
	for i, f := range runtimeFields {
		v := f.def
		if vals[i].Valid && vals[i].Float64 != 0 {
			v = vals[i].Float64
		}
		if f.float {
			out = append(out, pyjson.KV(f.name, pyFloat(v))...)
		} else {
			out = append(out, pyjson.KV(f.name, int64(v))...)
		}
	}
	return out, found, nil
}

func (s *service) getRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	out, _, err := s.runtimeSettings(r.Context())
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, out)
}

func (s *service) updateRuntimeSettings(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	sets, args := []string{}, []any{}
	if errs == nil {
		for _, f := range runtimeFields {
			v, e := number(obj, []any{"body"}, f.name, f.float)
			if e != nil {
				errs = append(errs, *e)
			} else if v != nil {
				sets, args = append(sets, f.name+" = ?"), append(args, v)
			}
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx := r.Context()
	o, err := s.readOrg(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Organization not found")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	// 바꾸는 필드만 한 문장으로 (Python 은 읽고 고쳐 써서 동시에 바꾸면 한쪽 필드가 되돌아갈 수 있었다)
	if len(sets) > 0 {
		if _, err := s.db.ExecContext(ctx, "UPDATE organizations SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, o.id)...); err != nil {
			internalError(w, r, s.log, err)
			return
		}
	}
	out, _, err := s.runtimeSettings(ctx)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, out)
}

func collect(errs ...*httpapi.ValidationError) []httpapi.ValidationError {
	var out []httpapi.ValidationError
	for _, e := range errs {
		if e != nil {
			out = append(out, *e)
		}
	}
	return out
}
