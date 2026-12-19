package workspace

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
)

// 2-tier 인가 (Python services/authorization.py): 팀 게이트(project_access 행이 있는지만 본다, access_level 은 안 쓴다)와
// 사용자별 권한 레벨. 모든 조회는 읽기만 한다.

const orgAdminRole = "administrator"

// levelActions 는 사용자별 권한 레벨 → 액션 (admin ⊇ write ⊇ plan ⊇ read). 응답 순서는 actionOrder.
var levelActions = map[string][]string{
	"read":  {"read"},
	"plan":  {"read", "plan"},
	"write": {"read", "plan", "apply"},
	"admin": {"read", "plan", "apply", "admin"},
}

var allActions = []string{"read", "plan", "apply", "admin"}

// roleActions 는 전역 역할의 상한이다: administrator 모두, operator read·plan·apply, 그 밖에는 read.
func roleActions(roles []string) []string {
	switch {
	case slices.Contains(roles, orgAdminRole):
		return allActions
	case slices.Contains(roles, "operator"):
		return allActions[:3]
	}
	return allActions[:1]
}

type subject struct {
	identity   string
	roles      []string
	teams      []string
	adminTeams []string
}

type resourceRef struct {
	kind, id string
	parent   *resourceRef
}

type resolved struct {
	projectID   sql.NullString // 워크스페이스의 project_id 는 NULL 일 수 있다
	workspaceID string
	found       bool
}

type decision struct {
	allow     bool
	reason    string
	effective []string
}

// authorize 는 정해진 순서로 판정한다: administrator → 꺼짐(열림) → 없음(허용, gateway 가 넘겨 백엔드가 404) →
// 팀 관리자 승격 → 팀 없음 → 역할 상한 → 팀 게이트 → 사용자 권한.
func (s *service) authorize(ctx context.Context, sub subject, ref resourceRef, action string) (decision, error) {
	if slices.Contains(sub.roles, orgAdminRole) {
		return decision{true, "administrator_bypass", allActions}, nil
	}
	if !s.enforcement {
		return decision{true, "flag_disabled_open", []string{}}, nil
	}
	res, err := s.resolve(ctx, ref)
	if err != nil || !res.found {
		return decision{true, "not_found", []string{}}, err
	}
	if len(sub.adminTeams) > 0 {
		gated, err := s.teamGate(ctx, sub.adminTeams, res.projectID)
		if err != nil {
			return decision{}, err
		}
		if gated {
			return decision{true, "team_admin_grant", allActions}, nil
		}
	}
	if len(sub.teams) == 0 {
		return decision{false, "no_teams", []string{}}, nil
	}
	if !slices.Contains(roleActions(sub.roles), action) {
		return decision{false, "role_ceiling", []string{}}, nil
	}
	gated, err := s.teamGate(ctx, sub.teams, res.projectID)
	if err != nil {
		return decision{}, err
	}
	if !gated {
		return decision{false, "no_team_grant", []string{}}, nil
	}
	level, err := s.userLevel(ctx, sub.identity, res)
	if err != nil {
		return decision{}, err
	}
	actions := levelActions[level]
	if actions == nil {
		actions = []string{} // 모르는 레벨은 아무 액션도 없다
	}
	if slices.Contains(actions, action) {
		return decision{true, "granted", actions}, nil
	}
	return decision{false, "no_user_grant", actions}, nil
}

// resolve 는 리소스를 (project_id, workspace_id, 있는지) 로 푼다. 지워진(deleted_at) 행도 있는 것으로 본다 (Python 과 같다).
func (s *service) resolve(ctx context.Context, ref resourceRef) (resolved, error) {
	switch ref.kind {
	case "project":
		return s.resolveProject(ctx, ref.id)
	case "workspace":
		return s.resolveWorkspace(ctx, ref.id)
	case "run":
		var wsID, projectID sql.NullString
		err := s.db.QueryRowContext(ctx, "SELECT workspace_id, project_id FROM runs WHERE id = ?", ref.id).Scan(&wsID, &projectID)
		if err != nil {
			return resolved{}, noRows(err)
		}
		if projectID.String != "" {
			return resolved{projectID: projectID, workspaceID: wsID.String, found: true}, nil
		}
		if wsID.String != "" {
			ws, err := s.resolveWorkspace(ctx, wsID.String)
			if err != nil || ws.found {
				return ws, err
			}
		}
		return resolved{workspaceID: wsID.String}, nil
	case "variable":
		if ref.parent != nil {
			return s.resolve(ctx, *ref.parent)
		}
		var scope, scopeID, projectID sql.NullString
		err := s.db.QueryRowContext(ctx, "SELECT scope, scope_id, project_id FROM variables WHERE id = ?", ref.id).
			Scan(&scope, &scopeID, &projectID)
		if err != nil {
			return resolved{}, noRows(err)
		}
		if scope.String == "workspace" {
			return s.resolveWorkspace(ctx, scopeID.String)
		}
		project := projectID.String
		if project == "" && scope.String == "project" {
			project = scopeID.String
		}
		if project == "" {
			return resolved{}, nil
		}
		return s.resolveProject(ctx, project)
	}
	return resolved{}, nil // 모르는 종류는 없는 것으로
}

func (s *service) resolveProject(ctx context.Context, id string) (resolved, error) {
	var found string
	err := s.db.QueryRowContext(ctx, "SELECT id FROM projects WHERE id = ?", id).Scan(&found)
	if err != nil {
		return resolved{}, noRows(err)
	}
	return resolved{projectID: sql.NullString{String: id, Valid: true}, found: true}, nil
}

func (s *service) resolveWorkspace(ctx context.Context, id string) (resolved, error) {
	var projectID sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT project_id FROM workspaces WHERE id = ?", id).Scan(&projectID)
	if err != nil {
		return resolved{}, noRows(err)
	}
	return resolved{projectID: projectID, workspaceID: id, found: true}, nil
}

// teamGate 는 팀 중 하나라도 프로젝트에 project_access 행이 있는지다. 팀이 없거나 프로젝트가 NULL 이면 false.
func (s *service) teamGate(ctx context.Context, teams []string, projectID sql.NullString) (bool, error) {
	if len(teams) == 0 || !projectID.Valid {
		return false, nil
	}
	args := []any{projectID.String}
	for _, t := range teams {
		args = append(args, t)
	}
	var id string
	err := s.db.QueryRowContext(ctx, "SELECT id FROM project_access WHERE project_id = ? AND team_id IN (?"+
		strings.Repeat(", ?", len(teams)-1)+") LIMIT 1", args...).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// userLevel 은 워크스페이스 권한(있으면 우선) → 프로젝트 권한 → 기본 read 다.
func (s *service) userLevel(ctx context.Context, username string, res resolved) (string, error) {
	var level string
	if res.workspaceID != "" {
		err := s.db.QueryRowContext(ctx, "SELECT permission_level FROM workspace_user_permission WHERE workspace_id = ? AND username = ?",
			res.workspaceID, username).Scan(&level)
		if err == nil {
			return level, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	if res.projectID.Valid {
		err := s.db.QueryRowContext(ctx, "SELECT permission_level FROM project_user_permission WHERE project_id = ? AND username = ?",
			res.projectID.String, username).Scan(&level)
		if err == nil {
			return level, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	return "read", nil
}

// noRows 는 행이 없으면 nil 이다 (없는 것은 오류가 아니다).
func noRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	return err
}
