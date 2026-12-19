package workspace

import (
	"context"
	"net/http"
	"slices"
	"strings"
)

// caller 는 gateway 가 넣는 신뢰된 X-Subject-* 헤더의 호출자다 (Python utils/caller_context.py).
// 헤더가 없으면 신뢰된 내부 호출이다 (identity 가 nil). gateway 는 클라이언트가 보낸 X-Subject-* 를 늘 지운다.
type caller struct {
	identity   *string
	roles      []string
	teams      []string
	adminTeams []string // 호출자가 팀 관리자인 팀
}

func callerFrom(r *http.Request) caller {
	c := caller{roles: splitCSV(r.Header.Get("X-Subject-Roles")), teams: splitCSV(r.Header.Get("X-Subject-Teams")),
		adminTeams: splitCSV(r.Header.Get("X-Subject-Admin-Teams"))}
	if v, ok := r.Header["X-Subject-User"]; ok && len(v) > 0 {
		c.identity = &v[0]
	}
	return c
}

// actor 는 기록에 남길 작업자다: 인증한 주체, 없으면(내부 호출) "admin". 예전 x-user 헤더는 클라이언트가 정해 쓰지 않는다.
func (c caller) actor() string {
	if c.identity != nil && *c.identity != "" {
		return *c.identity
	}
	return "admin"
}

// unrestricted 는 관리 평면 제약이 없는 호출자다: 조직 관리자, 주체가 없는 신뢰된 내부 호출
// (Python caller.is_org_admin or not caller.is_authenticated_subject).
func (c caller) unrestricted() bool {
	return c.identity == nil || slices.Contains(c.roles, orgAdminRole)
}

func splitCSV(v string) []string {
	out := []string{}
	for _, item := range strings.Split(v, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// accessibleProjects 는 목록·집계를 거를 프로젝트 id 다 (Python resolve_accessible_project_ids). all 이면 거르지 않는다:
// administrator, 팀 인가 꺼짐, 주체가 없는 내부 호출. 팀이 없으면 빈 집합.
func (s *service) accessibleProjects(ctx context.Context, c caller) (ids []string, all bool, err error) {
	if slices.Contains(c.roles, orgAdminRole) || !s.enforcement || c.identity == nil || *c.identity == "" {
		return nil, true, nil
	}
	if len(c.teams) == 0 {
		return []string{}, false, nil
	}
	args := make([]any, len(c.teams))
	for i, t := range c.teams {
		args[i] = t
	}
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT project_id FROM project_access WHERE team_id IN (?"+
		strings.Repeat(", ?", len(c.teams)-1)+")", args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	ids = []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, false, err
		}
		ids = append(ids, id)
	}
	return ids, false, rows.Err()
}
