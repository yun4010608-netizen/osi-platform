package workspace

import (
	"context"
	"net/http"
	"strings"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// 내부 라우트 (Python routes/internal.py). /internal 은 gateway 가 인증하지 않고 밖에 열지 않는다 (컨테이너 루프백).
func (s *service) internalRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /internal/authorize", s.authorizeRoute)
	mux.HandleFunc("POST /internal/team-cleanup/{team_id}", s.teamCleanup)
	mux.HandleFunc("POST /internal/user-cleanup/{username}", s.userCleanup)
}

// authorizeRoute 는 allow·deny 와 상관없이 늘 200 이다. deny 를 403 으로 바꾸는 것은 gateway 다.
func (s *service) authorizeRoute(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	var sub subject
	var ref resourceRef
	var action string
	errs = nil
	// pydantic 처럼 필드 순서(subject, resource, action)대로 모든 오류를 모은다
	if raw, ok := obj["subject"]; !ok {
		errs = append(errs, missing("body", "subject"))
	} else if m, ok := raw.(map[string]any); !ok {
		errs = append(errs, httpapi.NotObject([]any{"body", "subject"}, raw))
	} else {
		v, e := httpapi.Validate(m, []any{"body", "subject"},
			httpapi.Spec{Name: "identity", Kind: httpapi.String, Required: true},
			httpapi.Spec{Name: "roles", Kind: httpapi.StringList, Default: []string{}},
			httpapi.Spec{Name: "teams", Kind: httpapi.StringList, Default: []string{}},
			httpapi.Spec{Name: "admin_teams", Kind: httpapi.StringList, Default: []string{}},
			httpapi.Spec{Name: "auth_type", Kind: httpapi.String, Default: "jwt"})
		errs = append(errs, e...)
		if e == nil {
			sub = subject{identity: v["identity"].(string), roles: v["roles"].([]string), teams: v["teams"].([]string),
				adminTeams: v["admin_teams"].([]string)}
		}
	}
	if raw, ok := obj["resource"]; !ok {
		errs = append(errs, missing("body", "resource"))
	} else {
		var e []httpapi.ValidationError
		ref, e = resourceRefFrom(raw, []any{"body", "resource"})
		errs = append(errs, e...)
	}
	if v, e := httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "action", Kind: httpapi.String, Required: true}); e != nil {
		errs = append(errs, e...)
	} else {
		action = v["action"].(string)
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	d, err := s.authorize(r.Context(), sub, ref, action)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("allow", d.allow, "reason", d.reason, "effective_permissions", d.effective))
}

// resourceRefFrom 은 ResourceRefModel{kind, id, parent: ResourceRefModel | None} 이다 (재귀).
func resourceRefFrom(raw any, loc []any) (resourceRef, []httpapi.ValidationError) {
	m, ok := raw.(map[string]any)
	if !ok {
		return resourceRef{}, []httpapi.ValidationError{httpapi.NotObject(loc, raw)}
	}
	v, errs := httpapi.Validate(m, loc, httpapi.Spec{Name: "kind", Kind: httpapi.String, Required: true},
		httpapi.Spec{Name: "id", Kind: httpapi.String, Required: true})
	var parent *resourceRef
	if p, ok := m["parent"]; ok && p != nil {
		ref, e := resourceRefFrom(p, append(append([]any{}, loc...), "parent"))
		errs = append(errs, e...)
		parent = &ref
	}
	if errs != nil {
		return resourceRef{}, errs
	}
	return resourceRef{kind: v["kind"].(string), id: v["id"].(string), parent: parent}, nil
}

func missing(loc ...any) httpapi.ValidationError {
	return httpapi.ValidationError{Type: "missing", Loc: loc, Msg: "Field required"}
}

// teamCleanup 은 팀 삭제 뒤 auth 가 부른다: 그 팀의 팀 게이트·옛 워크스페이스 접근을 지운다. 다시 불러도 같다.
func (s *service) teamCleanup(w http.ResponseWriter, r *http.Request) {
	team := r.PathValue("team_id")
	counts, err := s.deleteCounting(r.Context(), []any{team},
		"DELETE FROM project_access WHERE team_id = ?", "DELETE FROM workspace_access WHERE team_id = ?")
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.log.Info("팀 '" + team + "' 접근 권한 정리 완료")
	httpapi.JSON(w, http.StatusOK, pyjson.KV("project_access_deleted", counts[0], "workspace_access_deleted", counts[1]))
}

// userCleanup 은 사용자 삭제 뒤 auth 가 부른다: username(그리고 email)으로 남은 사용자별 권한을 지운다.
func (s *service) userCleanup(w http.ResponseWriter, r *http.Request) {
	ids := []any{r.PathValue("username")}
	if email := httpapi.Query(r, "email"); email != "" && email != ids[0] {
		ids = append(ids, email)
	}
	in := "(?" + strings.Repeat(", ?", len(ids)-1) + ")"
	counts, err := s.deleteCounting(r.Context(), ids,
		"DELETE FROM project_user_permission WHERE username IN "+in, "DELETE FROM workspace_user_permission WHERE username IN "+in)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.log.Info("사용자 '" + r.PathValue("username") + "' per-user 권한 정리 완료")
	httpapi.JSON(w, http.StatusOK, pyjson.KV("project_user_permission_deleted", counts[0],
		"workspace_user_permission_deleted", counts[1]))
}

// deleteCounting 은 DELETE 들을 한 트랜잭션에서 돌리고 지운 행 수를 돌려준다 (Python 은 세고 지웠다 — 같은 값이고 경쟁이 없다).
func (s *service) deleteCounting(ctx context.Context, args []any, stmts ...string) ([]int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var counts []int64
	for _, stmt := range stmts {
		res, err := tx.ExecContext(ctx, stmt, args...)
		if err != nil {
			return nil, err
		}
		n, _ := res.RowsAffected()
		counts = append(counts, n)
	}
	return counts, tx.Commit()
}
