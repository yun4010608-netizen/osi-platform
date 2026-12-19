package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// caller 는 Python CallerContext 다: gateway 가 넘기는 신뢰된 내부 헤더. X-Subject-Roles 가 없으면
// gateway 를 거치지 않은 내부 호출로 보고 조직 관리자로 본다 (Python 과 같다).
type caller struct {
	username   string
	orgAdmin   bool
	adminTeams []string
}

func splitList(raw string) []string {
	var out []string
	for _, p := range strings.Split(raw, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func callerFrom(r *http.Request) caller {
	c := caller{username: strings.TrimSpace(r.Header.Get("X-Subject-User")), adminTeams: splitList(r.Header.Get("X-Subject-Admin-Teams"))}
	if _, present := r.Header["X-Subject-Roles"]; !present {
		c.orgAdmin = true
		return c
	}
	c.orgAdmin = contains(splitList(r.Header.Get("X-Subject-Roles")), "administrator")
	return c
}

// canManage 는 조직 관리자이거나 그 팀의 팀 관리자다. gateway 의 admin_teams(팀 id)를 먼저 보고,
// 없을 때만 username 멤버십으로 본다 (OAuth 사용자의 X-Subject-User 는 email 이라).
func (c caller) canManage(t team) bool {
	if c.orgAdmin || contains(c.adminTeams, t.id) {
		return true
	}
	if c.username == "" {
		return false
	}
	for _, m := range t.members {
		if m.Username == c.username && m.TeamRole == "admin" {
			return true
		}
	}
	return false
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

type teamRow struct {
	team
	description sql.NullString
	createdAt   sql.NullTime
}

const teamColumns = "id, name, description, members, created_at"

func scanTeam(row interface{ Scan(...any) error }) (*teamRow, error) {
	var t teamRow
	var raw sql.NullString
	err := row.Scan(&t.id, &t.name, &t.description, &raw, &t.createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.raw = []byte(raw.String)
	t.members = normalizeMembers(t.raw)
	return &t, nil
}

// enrich 는 Python _enrich_members 다: 멤버마다 사용자 정보(없으면 빈 값과 viewer)와 team_role.
func (s service) enrich(ctx context.Context, members []member) ([]pyjson.Object, error) {
	out := []pyjson.Object{}
	if len(members) == 0 {
		return out, nil
	}
	args := make([]any, len(members))
	for i, m := range members {
		args[i] = m.Username
	}
	rows, err := s.st.db.QueryContext(ctx, "SELECT username, name, email, role FROM auth_users WHERE username IN (?"+
		strings.Repeat(", ?", len(members)-1)+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := map[string][3]string{}
	for rows.Next() {
		var username, name, email, role sql.NullString
		if err := rows.Scan(&username, &name, &email, &role); err != nil {
			return nil, err
		}
		users[username.String] = [3]string{name.String, email.String, or(role.String, "viewer")}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, m := range members {
		if u, ok := users[m.Username]; ok {
			out = append(out, pyjson.KV("username", m.Username, "name", u[0], "email", u[1], "role", u[2], "team_role", m.TeamRole))
		} else {
			out = append(out, pyjson.KV("username", m.Username, "name", "", "email", "", "role", "viewer", "team_role", m.TeamRole))
		}
	}
	return out, nil
}

func (s service) teamBody(ctx context.Context, t *teamRow, full bool) (pyjson.Object, error) {
	members, err := s.enrich(ctx, t.members)
	if err != nil {
		return nil, err
	}
	if !full {
		return pyjson.KV("id", t.id, "name", t.name, "members", members), nil
	}
	return pyjson.KV("id", t.id, "name", t.name, "description", t.description.String, "members", members,
		"created_at", nullISO(t.createdAt)), nil
}

func teamNotFound(w http.ResponseWriter, id string) {
	httpapi.Detail(w, http.StatusNotFound, fmt.Sprintf("팀 '%s'을(를) 찾을 수 없습니다.", id))
}

func forbidTeam(w http.ResponseWriter) {
	httpapi.Detail(w, http.StatusForbidden, "해당 팀을 관리할 권한이 없습니다.")
}

const invalidTeamRole = "유효하지 않은 팀 역할입니다. 허용: admin, member"

// canonicalUsername 은 입력(username 또는 email)을 실제 사용자의 username 으로 바꾼다. 없으면 그대로 (미등록 사용자 초대).
func (s service) canonicalUsername(ctx context.Context, ident string) (string, error) {
	ident = strings.TrimSpace(ident)
	if ident == "" {
		return ident, nil
	}
	var username string
	err := s.st.db.QueryRowContext(ctx, "SELECT username FROM auth_users WHERE username = ? OR email = ? ORDER BY id LIMIT 1", ident, ident).
		Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return ident, nil
	}
	return username, err
}

// changeMembers 는 팀 행을 잠그고 members 를 바꾼다. Python 은 잠금 없이 읽고 고쳐 써서 동시에 바꾸면 한쪽이 사라졌다.
// check 는 잠근 팀을 보고 HTTP 오류를 쓸지 정한다 (썼으면 false). change 가 nil 을 내면 쓰지 않는다.
func (s service) changeMembers(w http.ResponseWriter, r *http.Request, id string, check func(*teamRow) bool,
	change func([]member) []member) {
	ctx := r.Context()
	tx, err := s.st.db.BeginTx(ctx, nil)
	if err != nil {
		s.fail(w, err)
		return
	}
	defer tx.Rollback()
	t, err := scanTeam(tx.QueryRowContext(ctx, "SELECT "+teamColumns+" FROM auth_teams WHERE id = ? FOR UPDATE", id))
	if err != nil {
		s.fail(w, err)
		return
	}
	if t == nil {
		teamNotFound(w, id)
		return
	}
	if !check(t) {
		return
	}
	before := t.members
	if next := change(append([]member{}, t.members...)); next != nil {
		raw, _ := json.Marshal(next)
		if _, err := tx.ExecContext(ctx, "UPDATE auth_teams SET members = ? WHERE id = ?", raw, id); err != nil {
			s.fail(w, err)
			return
		}
		t.members = next
	}
	if err := tx.Commit(); err != nil {
		s.fail(w, err)
		return
	}
	// 팀이나 팀 역할이 바뀐 멤버는 토큰의 teams·admin_teams 가 낡았다: 세션을 끊는다
	s.revokeSessions(ctx, "team_changed", changedMembers(before, t.members)...)
	out, err := s.teamBody(ctx, t, false)
	if err != nil {
		s.fail(w, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, out)
}

// changedMembers 는 들어오거나 나갔거나 팀 역할이 바뀐 멤버다.
func changedMembers(before, after []member) []string {
	role := func(ms []member) map[string]string {
		m := map[string]string{}
		for _, x := range ms {
			m[x.Username] = x.TeamRole
		}
		return m
	}
	b, a := role(before), role(after)
	var out []string
	for name, r := range a {
		if old, ok := b[name]; !ok || old != r {
			out = append(out, name)
		}
	}
	for name := range b {
		if _, ok := a[name]; !ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// removeFromTeams 는 사용자(username·email)를 모든 팀에서 뺀다 (사용자 삭제 트랜잭션 안에서, 팀 행을 잠근다).
func removeFromTeams(ctx context.Context, tx *sql.Tx, username, email string) (int, error) {
	rows, err := tx.QueryContext(ctx, "SELECT id, members FROM auth_teams ORDER BY id FOR UPDATE")
	if err != nil {
		return 0, err
	}
	type change struct {
		id  string
		raw []byte
	}
	var changes []change
	for rows.Next() {
		var id string
		var raw sql.NullString
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return 0, err
		}
		members := normalizeMembers([]byte(raw.String))
		kept := []member{}
		for _, m := range members {
			if m.Username != username && m.Username != email {
				kept = append(kept, m)
			}
		}
		if len(kept) != len(members) {
			b, _ := json.Marshal(kept)
			changes = append(changes, change{id, b})
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, c := range changes {
		if _, err := tx.ExecContext(ctx, "UPDATE auth_teams SET members = ? WHERE id = ?", c.raw, c.id); err != nil {
			return 0, err
		}
	}
	return len(changes), nil
}

func (s service) teamRoutes(mux *http.ServeMux) {
	const p = "/api/v1/admin/teams"

	mux.HandleFunc("GET "+p, func(w http.ResponseWriter, r *http.Request) {
		c, ctx := callerFrom(r), r.Context()
		rows, err := s.st.db.QueryContext(ctx, "SELECT "+teamColumns+" FROM auth_teams ORDER BY id")
		if err != nil {
			s.fail(w, err)
			return
		}
		var teams []*teamRow
		for rows.Next() {
			t, err := scanTeam(rows)
			if err != nil {
				rows.Close()
				s.fail(w, err)
				return
			}
			teams = append(teams, t)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			s.fail(w, err)
			return
		}
		out := []pyjson.Object{}
		for _, t := range teams {
			if !c.canManage(t.team) {
				continue
			}
			b, err := s.teamBody(ctx, t, true)
			if err != nil {
				s.fail(w, err)
				return
			}
			out = append(out, b)
		}
		httpapi.JSON(w, http.StatusOK, out)
	})

	mux.HandleFunc("GET "+p+"/{team_id}", func(w http.ResponseWriter, r *http.Request) {
		id, ctx := r.PathValue("team_id"), r.Context()
		t, err := scanTeam(s.st.db.QueryRowContext(ctx, "SELECT "+teamColumns+" FROM auth_teams WHERE id = ?", id))
		switch {
		case err != nil:
			s.fail(w, err)
		case t == nil:
			teamNotFound(w, id)
		case !callerFrom(r).canManage(t.team):
			forbidTeam(w)
		default:
			b, err := s.teamBody(ctx, t, true)
			if err != nil {
				s.fail(w, err)
				return
			}
			httpapi.JSON(w, http.StatusOK, b)
		}
	})

	mux.HandleFunc("POST "+p, func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "name", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "description", Kind: httpapi.String, Default: ""},
				httpapi.Spec{Name: "admins", Kind: httpapi.StringList, Default: []string{}})
			if name, ok := v["name"].(string); ok {
				if e := minLength("name", name, 1); e != nil {
					errs = append(errs, *e)
					sortByField(errs, "name", "description", "admins")
				}
			}
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		if !callerFrom(r).orgAdmin {
			httpapi.Detail(w, http.StatusForbidden, "팀 생성은 조직 관리자만 수행할 수 있습니다.")
			return
		}
		admins := []any{}
		for _, u := range v["admins"].([]string) {
			admins = append(admins, map[string]any{"username": u, "team_role": "admin"})
		}
		raw, _ := json.Marshal(admins)
		members, _ := json.Marshal(normalizeMembers(raw))
		ctx, id := r.Context(), uuid4()
		if _, err := s.st.exec(ctx, "INSERT INTO auth_teams (id, name, description, members, created_at) VALUES (?, ?, ?, ?, ?)",
			id, v["name"], v["description"], members, s.st.now().UTC().Truncate(time.Microsecond)); err != nil {
			s.fail(w, err)
			return
		}
		s.revokeSessions(ctx, "team_changed", v["admins"].([]string)...) // 관리자로 들어간 사용자
		s.replyTeam(w, ctx, id, http.StatusCreated)
	})

	mux.HandleFunc("PUT "+p+"/{team_id}", func(w http.ResponseWriter, r *http.Request) {
		v := body(w, r, httpapi.Spec{Name: "name", Kind: httpapi.NullableString, Default: (*string)(nil)},
			httpapi.Spec{Name: "description", Kind: httpapi.NullableString, Default: (*string)(nil)})
		if v == nil {
			return
		}
		id, ctx := r.PathValue("team_id"), r.Context()
		t, err := scanTeam(s.st.db.QueryRowContext(ctx, "SELECT "+teamColumns+" FROM auth_teams WHERE id = ?", id))
		switch {
		case err != nil:
			s.fail(w, err)
			return
		case t == nil:
			teamNotFound(w, id)
			return
		case !callerFrom(r).canManage(t.team): // #78: 예전에는 누구나 바꿀 수 있었다
			forbidTeam(w)
			return
		}
		sets, args := []string{}, []any{}
		if n := v["name"].(*string); n != nil {
			sets, args = append(sets, "name = ?"), append(args, *n)
		}
		if d := v["description"].(*string); d != nil {
			sets, args = append(sets, "description = ?"), append(args, *d)
		}
		if len(sets) > 0 {
			if _, err := s.st.exec(ctx, "UPDATE auth_teams SET "+strings.Join(sets, ", ")+" WHERE id = ?", append(args, id)...); err != nil {
				s.fail(w, err)
				return
			}
		}
		s.replyTeam(w, ctx, id, http.StatusOK)
	})

	mux.HandleFunc("DELETE "+p+"/{team_id}", func(w http.ResponseWriter, r *http.Request) {
		id, ctx := r.PathValue("team_id"), r.Context()
		// 지우기 전 멤버 (지운 뒤 세션을 끊는다). 읽고 지우는 사이에 바뀐 멤버는 그 변경이 끊는다
		t, err := scanTeam(s.st.db.QueryRowContext(ctx, "SELECT "+teamColumns+" FROM auth_teams WHERE id = ?", id))
		if err != nil {
			s.fail(w, err)
			return
		}
		n, err := s.st.exec(ctx, "DELETE FROM auth_teams WHERE id = ?", id)
		if err != nil {
			s.fail(w, err)
			return
		}
		if n == 0 {
			teamNotFound(w, id)
			return
		}
		if t != nil {
			s.revokeSessions(ctx, "team_changed", changedMembers(t.members, nil)...)
		}
		s.cleanup(ctx, fmt.Sprintf("팀 '%s'", id), "/internal/team-cleanup/"+url.PathEscape(id), "접근 권한")
		w.Header().Set("Content-Type", "application/json") // FastAPI 는 204 에도 붙인다 (본문 없음)
		w.WriteHeader(http.StatusNoContent)
	})

	mux.HandleFunc("POST "+p+"/{team_id}/members", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "username", Kind: httpapi.String, Required: true},
				httpapi.Spec{Name: "team_role", Kind: httpapi.String, Default: "member"})
			if name, ok := v["username"].(string); ok {
				if e := minLength("username", name, 1); e != nil {
					errs = append(errs, *e)
					sortByField(errs, "username", "team_role")
				}
			}
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		role := v["team_role"].(string)
		if role != "admin" && role != "member" {
			httpapi.Detail(w, http.StatusUnprocessableEntity, invalidTeamRole)
			return
		}
		c := callerFrom(r)
		var canonical string
		s.changeMembers(w, r, r.PathValue("team_id"), func(t *teamRow) bool {
			if !c.canManage(t.team) {
				forbidTeam(w)
				return false
			}
			// 식별자를 실제 username 으로 (팀 매칭이 깨지지 않게). 예: "owen" 입력 → 그 사용자의 username
			var err error
			if canonical, err = s.canonicalUsername(r.Context(), v["username"].(string)); err != nil {
				s.fail(w, err)
				return false
			}
			return true
		}, func(members []member) []member {
			for _, m := range members {
				if m.Username == canonical {
					return nil // 이미 멤버면 그대로
				}
			}
			return append(members, member{Username: canonical, TeamRole: role})
		})
	})

	mux.HandleFunc("DELETE "+p+"/{team_id}/members/{username}", func(w http.ResponseWriter, r *http.Request) {
		c, username := callerFrom(r), r.PathValue("username")
		s.changeMembers(w, r, r.PathValue("team_id"), func(t *teamRow) bool {
			if !c.canManage(t.team) {
				forbidTeam(w)
				return false
			}
			for _, m := range t.members {
				if m.Username == username {
					return true
				}
			}
			httpapi.Detail(w, http.StatusNotFound, fmt.Sprintf("사용자 '%s'은(는) 팀 멤버가 아닙니다.", username))
			return false
		}, func(members []member) []member {
			kept := []member{}
			for _, m := range members {
				if m.Username != username {
					kept = append(kept, m)
				}
			}
			return kept
		})
	})

	mux.HandleFunc("PUT "+p+"/{team_id}/members/{username}/role", func(w http.ResponseWriter, r *http.Request) {
		v := body(w, r, httpapi.Spec{Name: "team_role", Kind: httpapi.String, Required: true})
		if v == nil {
			return
		}
		role := v["team_role"].(string)
		if role != "admin" && role != "member" {
			httpapi.Detail(w, http.StatusUnprocessableEntity, invalidTeamRole)
			return
		}
		c, username := callerFrom(r), r.PathValue("username")
		s.changeMembers(w, r, r.PathValue("team_id"), func(t *teamRow) bool {
			if !c.canManage(t.team) {
				forbidTeam(w)
				return false
			}
			for _, m := range t.members {
				if m.Username == username {
					return true
				}
			}
			httpapi.Detail(w, http.StatusNotFound, fmt.Sprintf("사용자 '%s'은(는) 팀 멤버가 아닙니다.", username))
			return false
		}, func(members []member) []member {
			for i := range members {
				if members[i].Username == username {
					members[i].TeamRole = role
				}
			}
			return members
		})
	})
}

// replyTeam 은 DB 에서 다시 읽은 팀을 낸다 (Python db.refresh 처럼 저장된 created_at 을 쓴다).
func (s service) replyTeam(w http.ResponseWriter, ctx context.Context, id string, status int) {
	t, err := scanTeam(s.st.db.QueryRowContext(ctx, "SELECT "+teamColumns+" FROM auth_teams WHERE id = ?", id))
	if err != nil || t == nil {
		s.fail(w, errors.Join(err, errors.New("팀을 다시 읽지 못했다: "+id)))
		return
	}
	b, err := s.teamBody(ctx, t, true)
	if err != nil {
		s.fail(w, err)
		return
	}
	httpapi.JSON(w, status, b)
}
