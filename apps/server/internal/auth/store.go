package auth

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// userRow 는 auth_users 한 행이다. NULL 을 그대로 둔다: Python 은 경로마다 None 을 그대로 내거나(must_change_password)
// False 로 바꾼다(otp_enabled or False).
type userRow struct {
	id, username, email, name, passwordHash, role, provider string
	mustChangePassword, isActive, otpEnabled, otpVerified   sql.NullBool
	otpSecret                                               sql.NullString
}

const userColumns = `id, username, email, name, password_hash, role, auth_provider, must_change_password, is_active,
	otp_enabled, otp_verified, otp_secret`

type store struct {
	db  *sql.DB
	now func() time.Time // naive UTC 로 저장한다 (Python osi.common.clock.utcnow)
}

func (s store) utcnow() time.Time { return s.now().UTC() }

func scanUser(row interface{ Scan(...any) error }) (*userRow, error) {
	var u userRow
	err := row.Scan(&u.id, &u.username, &u.email, &u.name, &u.passwordHash, &u.role, &u.provider, &u.mustChangePassword,
		&u.isActive, &u.otpEnabled, &u.otpVerified, &u.otpSecret)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// user 는 where 조건 하나로 사용자 한 명을 찾는다 (없으면 nil).
func (s store) user(ctx context.Context, where string, args ...any) (*userRow, error) {
	return scanUser(s.db.QueryRowContext(ctx, "SELECT "+userColumns+" FROM auth_users WHERE "+where+" LIMIT 1", args...))
}

func (s store) userByUsername(ctx context.Context, username string) (*userRow, error) {
	return s.user(ctx, "username = ?", username)
}

func (s store) userByEmail(ctx context.Context, email string) (*userRow, error) {
	return s.user(ctx, "email = ?", email)
}

// otpUser 는 OTP 토큰의 사용자다: username 클레임이 있으면 그것으로, 없으면(OAuth) email 로 찾는다.
func (s store) otpUser(ctx context.Context, username, email string) (*userRow, error) {
	if username != "" {
		return s.userByUsername(ctx, username)
	}
	return s.userByEmail(ctx, email)
}

func (s store) exec(ctx context.Context, query string, args ...any) (int64, error) {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s store) touchLogin(ctx context.Context, id string) error {
	_, err := s.exec(ctx, "UPDATE auth_users SET last_login_at = ? WHERE id = ?", s.utcnow(), id)
	return err
}

func (s store) setPassword(ctx context.Context, id, hash string) error {
	_, err := s.exec(ctx, "UPDATE auth_users SET password_hash = ?, must_change_password = 0 WHERE id = ?", hash, id)
	return err
}

// startOTP 는 새 OTP 비밀값을 둔다. 확인을 마친 OTP 가 있으면 바꾸지 않고 false 다 (조건부 쓰기라 동시에 와도 덮어쓰지 않는다).
func (s store) startOTP(ctx context.Context, id, secret string) (bool, error) {
	n, err := s.exec(ctx, `UPDATE auth_users SET otp_secret = ?, otp_created_at = ? WHERE id = ?
		AND NOT (COALESCE(otp_verified, 0) = 1 AND COALESCE(otp_secret, '') <> '')`, secret, s.utcnow(), id)
	return n == 1, err
}

func (s store) otpFailed(ctx context.Context, id string) error {
	_, err := s.exec(ctx, "UPDATE auth_users SET otp_failed_attempts = COALESCE(otp_failed_attempts, 0) + 1 WHERE id = ?", id)
	return err
}

func (s store) otpConfirmed(ctx context.Context, id string) error {
	_, err := s.exec(ctx, "UPDATE auth_users SET otp_verified = 1, otp_enabled = 1, otp_failed_attempts = 0 WHERE id = ?", id)
	return err
}

func (s store) otpUsed(ctx context.Context, id string) error {
	_, err := s.exec(ctx, "UPDATE auth_users SET otp_failed_attempts = 0, otp_last_used_at = ? WHERE id = ?", s.utcnow(), id)
	return err
}

func (s store) activeAdminExists(ctx context.Context) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, "SELECT 1 FROM auth_users WHERE role = 'administrator' AND is_active = 1 LIMIT 1").Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// usersByIDs 는 internal/users/batch 다 (기본 키 순서).
func (s store) usersByIDs(ctx context.Context, ids []string) ([]map[string]string, error) {
	out := []map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id, username, email, name FROM auth_users WHERE id IN (?"+
		strings.Repeat(", ?", len(ids)-1)+") ORDER BY id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, username, email, name string
		if err := rows.Scan(&id, &username, &email, &name); err != nil {
			return nil, err
		}
		out = append(out, map[string]string{"id": id, "username": username, "email": email, "name": name})
	}
	return out, rows.Err()
}

// team 은 auth_teams 한 행이다. members 는 정규화한 {username, team_role} 목록이다.
type team struct {
	id, name string
	members  []member
	raw      []byte
}

type member struct {
	Username string `json:"username"`
	TeamRole string `json:"team_role"`
}

// teams 는 모든 팀이다 (기본 키 순서: Python select(Team) 의 InnoDB 순서와 같다).
func (s store) teams(ctx context.Context) ([]team, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, members FROM auth_teams ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []team
	for rows.Next() {
		var t team
		var raw sql.NullString
		if err := rows.Scan(&t.id, &t.name, &raw); err != nil {
			return nil, err
		}
		t.raw = []byte(raw.String)
		t.members = normalizeMembers(t.raw)
		out = append(out, t)
	}
	return out, rows.Err()
}

// normalizeMembers 는 Python normalize_members 다: 옛 문자열 목록과 {username, team_role} 목록을 모두 받는다.
func normalizeMembers(raw []byte) []member {
	var entries []any
	if len(raw) == 0 || json.Unmarshal(raw, &entries) != nil {
		return []member{}
	}
	out := []member{}
	seen := map[string]bool{}
	for _, e := range entries {
		var m member
		switch v := e.(type) {
		case string:
			if strings.TrimSpace(v) == "" {
				continue
			}
			m = member{Username: strings.TrimSpace(v), TeamRole: "member"}
		case map[string]any:
			name, ok := v["username"].(string)
			if !ok || name == "" {
				continue
			}
			role, _ := v["team_role"].(string)
			if _, set := v["team_role"]; !set {
				role = "member"
			}
			if role != "admin" && role != "member" {
				role = "member"
			}
			m = member{Username: name, TeamRole: role}
		default:
			continue
		}
		if seen[m.Username] {
			continue
		}
		seen[m.Username] = true
		out = append(out, m)
	}
	return out
}

// membersNeedMigration 은 Python members_need_migration 이다.
func membersNeedMigration(raw []byte) bool {
	var entries []any
	if len(raw) == 0 || json.Unmarshal(raw, &entries) != nil {
		return false
	}
	for _, e := range entries {
		m, ok := e.(map[string]any)
		if !ok {
			return true
		}
		if role, _ := m["team_role"].(string); role != "admin" && role != "member" {
			return true
		}
	}
	return false
}

// backfillTeamMembers 는 옛 평면 목록을 {username, team_role} 로 바꾼다 (Python backfill_team_members, 여러 번 돌려도 같다).
func (s store) backfillTeamMembers(ctx context.Context) (int, error) {
	teams, err := s.teams(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range teams {
		if !membersNeedMigration(t.raw) {
			continue
		}
		body, _ := json.Marshal(t.members)
		// 읽은 값이 그대로일 때만 바꾼다 (사이에 관리 화면이 고쳤으면 그대로 둔다)
		changed, err := s.exec(ctx, "UPDATE auth_teams SET members = ? WHERE id = ? AND members = CAST(? AS JSON)", body, t.id, t.raw)
		if err != nil {
			return n, err
		}
		n += int(changed)
	}
	return n, nil
}

// userTeams 는 Python _resolve_user_teams 다: 이름(username/email) 중 하나가 멤버인 팀과 그 멤버의 역할(처음 맞은 항목).
func userTeams(teams []team, identities ...string) []map[string]string {
	ids := map[string]bool{}
	for _, i := range identities {
		if i != "" {
			ids[i] = true
		}
	}
	out := []map[string]string{}
	if len(ids) == 0 {
		return out
	}
	for _, t := range teams {
		for _, m := range t.members {
			if ids[m.Username] {
				out = append(out, map[string]string{"id": t.id, "name": t.name, "team_role": m.TeamRole})
				break
			}
		}
	}
	return out
}

func teamIDs(teams []map[string]string, adminOnly bool) []string {
	out := []string{}
	for _, t := range teams {
		if !adminOnly || t["team_role"] == "admin" {
			out = append(out, t["id"])
		}
	}
	return out
}

// ownerTeams 는 Python TokenService.resolve_user_and_admin_teams 다: 맞은 항목 중 하나라도 admin 이면 admin 팀이다.
func ownerTeams(teams []team, identities ...string) (all, admin []string) {
	ids := map[string]bool{}
	for _, i := range identities {
		if i != "" {
			ids[i] = true
		}
	}
	all, admin = []string{}, []string{}
	if len(ids) == 0 {
		return
	}
	for _, t := range teams {
		matched, isAdmin := false, false
		for _, m := range t.members {
			if ids[m.Username] {
				matched = true
				isAdmin = isAdmin || m.TeamRole == "admin"
			}
		}
		if matched {
			all = append(all, t.id)
			if isAdmin {
				admin = append(admin, t.id)
			}
		}
	}
	return
}

// apiToken 은 api_tokens 한 행이다.
type apiToken struct {
	id, userID, scopeType string
	scopeResources        []string
	expiresAt             time.Time
}

func (s store) activeToken(ctx context.Context, hash string) (*apiToken, error) {
	var t apiToken
	var resources sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT id, user_id, scope_type, scope_resources, expires_at FROM api_tokens
		WHERE token_hash = ? AND is_active = 1 LIMIT 1`, hash).Scan(&t.id, &t.userID, &t.scopeType, &resources, &t.expiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t.scopeResources = []string{}
	if resources.Valid {
		var list []any
		if json.Unmarshal([]byte(resources.String), &list) == nil {
			for _, r := range list {
				if v, ok := r.(string); ok {
					t.scopeResources = append(t.scopeResources, v)
				}
			}
		}
	}
	return &t, nil
}

func (s store) tokenUsed(ctx context.Context, id string) error {
	_, err := s.exec(ctx, "UPDATE api_tokens SET last_used_at = ? WHERE id = ?", s.utcnow(), id)
	return err
}

// lock 은 MySQL 권고 잠금을 연결 하나에 쥐고 fn 을 돈다 (Python common.database.startup_lock 과 같은 이름을 쓴다).
func (s store) lock(ctx context.Context, name string, timeout time.Duration, fn func() error) error {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	var got sql.NullInt64
	if err := conn.QueryRowContext(ctx, "SELECT GET_LOCK(?, ?)", name, int(timeout.Seconds())).Scan(&got); err != nil {
		return err
	}
	if got.Int64 != 1 {
		return errors.New("잠금 " + name + " 을 얻지 못했습니다")
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), "SELECT RELEASE_LOCK(?)", name)
	return fn()
}
