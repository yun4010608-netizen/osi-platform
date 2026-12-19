package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"osi/internal/execution"
	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// Run 조회·큐 상태·실행 엔진의 상태 갱신 (Python routes/runs.py, services/run_service.py·run_queue_manager.py,
// services/approval_service.list_approvals). 생성·취소·승인·폐기·전체 취소는 8c-2.

func (s *service) runRoutes(mux *http.ServeMux) {
	p := "/api/v1/runs"
	mux.HandleFunc("GET "+p+"/{$}", s.listRuns)
	mux.HandleFunc("GET "+p+"/queue/status", s.queueStatus)
	mux.HandleFunc("DELETE "+p+"/queue/active", s.resetActiveRuns)
	mux.HandleFunc("GET "+p+"/{run_id}", s.getRun)
	mux.HandleFunc("GET "+p+"/{run_id}/approvals", s.runApprovals)
	mux.HandleFunc("PATCH "+p+"/{run_id}/status", s.updateRunStatus)
}

var terminalStatuses = map[string]bool{"completed": true, "failed": true, "cancelled": true}

const runColumns = "id, workspace_id, operation, status, triggered_by, started_at, plan_finished_at, apply_started_at, completed_at," +
	" duration_seconds, plan_output, apply_output, error_message, plan_ai_summary, plan_ai_summary_status, plan_ai_summary_model," +
	" plan_ai_summary_generated_at, policy_status, policy_result, resources_to_add, resources_to_change, resources_to_destroy," +
	" estimated_monthly_cost, cost_delta, approval_status, state_version_id, lock_id, vcs_metadata, created_by, created_at"

type runRow struct {
	id, workspaceID, operation, status, triggeredBy                 string
	started, planFinished, applyStarted, completed, aiGenerated     sql.NullTime
	duration, add, change, destroy                                  sql.NullInt64
	planOut, applyOut, errMsg, aiSummary, aiStatus, aiModel         sql.NullString
	policyStatus, policyResult, cost, delta, approval, stateVersion sql.NullString
	lockID, createdBy                                               sql.NullString
	vcs                                                             []byte
	created                                                         sql.NullTime
}

func scanRun(row interface{ Scan(...any) error }) (*runRow, error) {
	var r runRow
	err := row.Scan(&r.id, &r.workspaceID, &r.operation, &r.status, &r.triggeredBy, &r.started, &r.planFinished, &r.applyStarted,
		&r.completed, &r.duration, &r.planOut, &r.applyOut, &r.errMsg, &r.aiSummary, &r.aiStatus, &r.aiModel, &r.aiGenerated,
		&r.policyStatus, &r.policyResult, &r.add, &r.change, &r.destroy, &r.cost, &r.delta, &r.approval, &r.stateVersion, &r.lockID,
		&r.vcs, &r.createdBy, &r.created)
	return &r, err
}

// decimal 은 Numeric → float (Decimal('10.00') 은 10.0).
func decimal(v sql.NullString) any {
	if !v.Valid {
		return nil
	}
	f, err := strconv.ParseFloat(v.String, 64)
	if err != nil {
		return nil
	}
	return pyFloat(f)
}

func nullInt(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// json 은 RunResponse 다 (None 이면 자원 수 0, 승인 pending, 요약·정책 none).
func (r *runRow) json(workspaceName any) any {
	var vcs any
	if r.vcs != nil {
		vcs, _ = pyjson.Loads(r.vcs) // 키 순서를 지킨다
	}
	return pyjson.KV("id", r.id, "workspace_id", r.workspaceID, "workspace_name", workspaceName, "operation", r.operation, "status", r.status,
		"triggered_by", r.triggeredBy, "started_at", nullTime(r.started), "plan_finished_at", nullTime(r.planFinished),
		"apply_started_at", nullTime(r.applyStarted), "completed_at", nullTime(r.completed), "duration_seconds", nullInt(r.duration),
		"plan_output", nullString(r.planOut), "apply_output", nullString(r.applyOut), "error_message", nullString(r.errMsg),
		"plan_ai_summary", nullString(r.aiSummary), "plan_ai_summary_status", or(r.aiStatus.String, "none"),
		"plan_ai_summary_model", nullString(r.aiModel), "plan_ai_summary_generated_at", nullTime(r.aiGenerated),
		"policy_status", or(r.policyStatus.String, "none"), "policy_result", nullString(r.policyResult),
		"resources_to_add", r.add.Int64, "resources_to_change", r.change.Int64, "resources_to_destroy", r.destroy.Int64,
		"estimated_monthly_cost", decimal(r.cost), "cost_delta", decimal(r.delta), "approval_status", or(r.approval.String, "pending"),
		"state_version_id", nullString(r.stateVersion), "lock_id", nullString(r.lockID), "vcs_metadata", vcs,
		"created_by", r.createdBy.String, "created_at", nullTime(r.created))
}

// run 은 Run 하나다. 없으면 404 를 쓰고 nil.
func (s *service) run(w http.ResponseWriter, r *http.Request, id string) *runRow {
	run, err := scanRun(s.db.QueryRowContext(r.Context(), "SELECT "+runColumns+" FROM runs WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Run not found")
		return nil
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return nil
	}
	return run
}

func (s *service) getRun(w http.ResponseWriter, r *http.Request) {
	if run := s.run(w, r, r.PathValue("run_id")); run != nil {
		httpapi.JSON(w, http.StatusOK, run.json(nil))
	}
}

// parseQueryTime 은 date_from·date_to 다. ISO 날짜·날짜시각만 받는다 (pydantic 은 유닉스 시각도 받지만 부르는 곳이 없다).
// 시간대가 있으면 UTC 로 바꾼다 (DB 는 naive UTC).
func parseQueryTime(v string) (time.Time, bool) {
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02T15:04:05.999999", "2006-01-02T15:04", "2006-01-02 15:04:05.999999",
		"2006-01-02 15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}

// listRuns 는 Run 목록이다: 팀 범위, 워크스페이스·상태·만든 사람·만든 때 필터, 최근 것부터, 워크스페이스 이름을 붙인다.
func (s *service) listRuns(w http.ResponseWriter, r *http.Request) {
	v, errs := httpapi.QueryValues(r,
		httpapi.Spec{Name: "workspace_id", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "status", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "created_by", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "limit", Kind: httpapi.Int, Default: int64(50)},
		httpapi.Spec{Name: "offset", Kind: httpapi.Int, Default: int64(0)})
	times := map[string]*time.Time{}
	for _, name := range []string{"date_from", "date_to"} {
		if raw, ok := r.URL.Query()[name]; ok {
			t, valid := parseQueryTime(raw[0])
			if !valid {
				errs = append(errs, httpapi.ValidationError{Type: "datetime_from_date_parsing", Loc: []any{"query", name},
					Msg: "Input should be a valid datetime or date", Input: raw[0]})
				continue
			}
			times[name] = &t
		}
	}
	if n, ok := v["limit"].(int64); ok && (n < 1 || n > 200) {
		typ, msg := "greater_than_equal", "Input should be greater than or equal to 1"
		if n > 200 {
			typ, msg = "less_than_equal", "Input should be less than or equal to 200"
		}
		errs = append(errs, httpapi.ValidationError{Type: typ, Loc: []any{"query", "limit"}, Msg: msg, Input: r.URL.Query().Get("limit")})
	}
	if n, ok := v["offset"].(int64); ok && n < 0 {
		errs = append(errs, httpapi.ValidationError{Type: "greater_than_equal", Loc: []any{"query", "offset"},
			Msg: "Input should be greater than or equal to 0", Input: r.URL.Query().Get("offset")})
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx := r.Context()
	projects, all, err := s.accessibleProjects(ctx, callerFrom(r))
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	items, total := []any{}, int64(0)
	if all || len(projects) > 0 {
		where, args := "TRUE", []any{}
		if !all {
			where += " AND workspace_id IN (SELECT id FROM workspaces WHERE project_id IN (" + placeholders(len(projects)) + "))"
			for _, p := range projects {
				args = append(args, p)
			}
		}
		for _, f := range []struct{ name, col string }{{"workspace_id", "workspace_id"}, {"status", "status"}, {"created_by", "created_by"}} {
			if p := v[f.name].(*string); p != nil && *p != "" {
				where, args = where+" AND "+f.col+" = ?", append(args, *p)
			}
		}
		if t := times["date_from"]; t != nil {
			where, args = where+" AND created_at >= ?", append(args, *t)
		}
		if t := times["date_to"]; t != nil {
			where, args = where+" AND created_at <= ?", append(args, *t)
		}
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(id) FROM runs WHERE "+where, args...).Scan(&total); err != nil {
			internalError(w, r, s.log, err)
			return
		}
		rows, err := s.db.QueryContext(ctx, "SELECT "+runColumns+" FROM runs WHERE "+where+" ORDER BY created_at DESC LIMIT ? OFFSET ?",
			append(args, v["limit"], v["offset"])...)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		var runs []*runRow
		for rows.Next() {
			run, err := scanRun(rows)
			if err != nil {
				rows.Close()
				internalError(w, r, s.log, err)
				return
			}
			runs = append(runs, run)
		}
		rows.Close()
		names, err := s.workspaceNames(ctx, runs)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		for _, run := range runs {
			var name any
			if n, ok := names[run.workspaceID]; ok {
				name = n
			}
			items = append(items, run.json(name))
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("runs", items, "total", total))
}

// workspaceNames 는 Run 들의 워크스페이스 이름이다 (지운 것 포함).
func (s *service) workspaceNames(ctx context.Context, runs []*runRow) (map[string]string, error) {
	out := map[string]string{}
	if len(runs) == 0 {
		return out, nil
	}
	args := []any{}
	for _, run := range runs {
		args = append(args, run.workspaceID)
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id, name FROM workspaces WHERE id IN ("+placeholders(len(args))+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// runApprovals 는 Run 의 승인·거부 기록이다 (만든 때 순).
func (s *service) runApprovals(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("run_id")
	if s.run(w, r, id) == nil {
		return
	}
	rows, err := s.db.QueryContext(r.Context(), "SELECT id, run_id, approver_id, approver_email, status, comment, created_at, responded_at"+
		" FROM approvals WHERE run_id = ? ORDER BY created_at ASC", id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	defer rows.Close()
	out := []any{}
	for rows.Next() {
		var aid, runID, approver, email, status string
		var comment sql.NullString
		var created, responded sql.NullTime
		if err := rows.Scan(&aid, &runID, &approver, &email, &status, &comment, &created, &responded); err != nil {
			internalError(w, r, s.log, err)
			return
		}
		out = append(out, pyjson.KV("id", aid, "run_id", runID, "approver_id", approver, "approver_email", email, "status", status,
			"comment", nullString(comment), "created_at", nullTime(created), "responded_at", nullTime(responded)))
	}
	if err := rows.Err(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("approvals", out))
}

// hashPairs 는 Redis 해시를 서버가 준 순서대로 읽는다 (RESP2 HGETALL — Python dict 의 순서와 같다).
func (s *service) hashPairs(ctx context.Context, key string) ([][2]string, error) {
	flat, err := s.redis.Do(ctx, "HGETALL", key).StringSlice()
	if err != nil {
		return nil, err
	}
	out := make([][2]string, 0, len(flat)/2)
	for i := 0; i+1 < len(flat); i += 2 {
		out = append(out, [2]string{flat[i], flat[i+1]})
	}
	return out, nil
}

// queuedRuns 는 run_queue 의 메시지 수다 (passive declare, 닿지 못하면 0 — Python 과 같다).
func (s *service) queuedRuns(ctx context.Context) int {
	conn, err := amqp.DialConfig(s.amqpURL, amqp.Config{Dial: amqp.DefaultDial(5 * time.Second)})
	if err != nil {
		return 0
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return 0
	}
	defer ch.Close()
	q, err := ch.QueueDeclarePassive("run_queue", true, false, false, false, nil)
	if err != nil {
		return 0
	}
	return q.Messages
}

// queueStatus 는 실행 중 Run(워크스페이스별)·대기 수·승인 대기 워크스페이스다. Redis 에 닿지 못하면 기본값 (max_concurrent 10).
func (s *service) queueStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	reply := func(active []string, queues []any, queued, max int, pending []any) {
		httpapi.JSON(w, http.StatusOK, pyjson.KV("active_runs", active, "active_count", len(active), "total_queued", queued,
			"max_concurrent", max, "workspace_queues", pyjson.KV(queues...), "pending_workspaces", pyjson.KV(pending...)))
	}
	active, err := s.hashPairs(ctx, "active_runs")
	var pending [][2]string
	if err == nil {
		pending, err = s.hashPairs(ctx, "pending_workspaces")
	}
	if err != nil {
		s.log.Warn("Redis 연결 실패: 큐 상태 기본값 반환")
		reply([]string{}, nil, 0, 10, nil)
		return
	}
	runs := []string{}
	var queues []any // 워크스페이스 → Run 목록 (처음 나온 순서)
	for _, p := range active {
		runs = append(runs, p[0])
		found := false
		for i := 0; i < len(queues); i += 2 {
			if queues[i] == p[1] {
				queues[i+1] = append(queues[i+1].([]string), p[0])
				found = true
				break
			}
		}
		if !found {
			queues = append(queues, p[1], []string{p[0]})
		}
	}
	var pend []any
	for _, p := range pending {
		pend = setPair(pend, p[0], p[1])
	}
	reply(runs, queues, s.queuedRuns(ctx), s.maxConcurrent, pend)
}

// resetActiveRuns 는 실행 중 목록을 비운다 (운영 복구용). Redis 에 닿지 못하면 503.
func (s *service) resetActiveRuns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	n, err := s.redis.HLen(ctx, "active_runs").Result()
	if err == nil && n > 0 {
		err = s.redis.Del(ctx, "active_runs", "active_run_owners").Err()
	}
	if err != nil {
		httpError(w, r, http.StatusServiceUnavailable, "Redis 연결 불가")
		return
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("detail", "Active runs reset", "removed_count", n))
}

// updateRunStatus 는 실행 엔진이 보내는 상태·출력이다. 저장할 출력은 민감 값을 가린다. 끝난 Run 은 같은 상태로만(출력 보충) 받고,
// 다른 상태면 400. 읽은 뒤 바뀌었으면(취소 등) 다시 판단한다 — 조건부 UPDATE 라 끝난 상태를 덮지 않는다 (설계 「여러 인스턴스」).
func (s *service) updateRunStatus(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var v map[string]any
	if errs == nil {
		v, errs = readFields(obj, []field{
			{name: "status", kind: httpapi.String, pattern: "^(queued|running|completed|failed|cancelled|needs_confirmation|applying)$"},
			{name: "error_message", kind: httpapi.String, nullable: true}, {name: "plan_output", kind: httpapi.String, nullable: true},
			{name: "apply_output", kind: httpapi.String, nullable: true}, {name: "resources_to_add", kind: httpapi.Int, nullable: true},
			{name: "resources_to_change", kind: httpapi.Int, nullable: true}, {name: "resources_to_destroy", kind: httpapi.Int, nullable: true},
		}, false)
		if _, ok := obj["status"]; !ok {
			errs = append([]httpapi.ValidationError{{Type: "missing", Loc: []any{"body", "status"}, Msg: "Field required"}}, errs...)
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	for _, k := range []string{"plan_output", "apply_output"} {
		if out, ok := v[k].(string); ok {
			v[k] = execution.RedactPlanOutput(out)
		}
	}
	id, status := r.PathValue("run_id"), v["status"].(string)
	for attempt := 0; ; attempt++ {
		run := s.run(w, r, id)
		if run == nil {
			return
		}
		sets, args := []string{}, []any{}
		same := run.status == status && terminalStatuses[status]
		if !same {
			if terminalStatuses[run.status] {
				httpError(w, r, http.StatusBadRequest, fmt.Sprintf("Cannot update status of a %s run", run.status))
				return
			}
			now := utcnow()
			sets, args = append(sets, "status = ?"), append(args, status)
			if status == "running" && !run.started.Valid {
				sets, args = append(sets, "started_at = ?"), append(args, now)
			}
			if status == "needs_confirmation" && !run.planFinished.Valid {
				sets, args = append(sets, "plan_finished_at = ?"), append(args, now)
			}
			if status == "applying" && !run.applyStarted.Valid {
				sets, args = append(sets, "apply_started_at = ?"), append(args, now)
			}
			if terminalStatuses[status] {
				sets, args = append(sets, "completed_at = ?"), append(args, now)
				if run.started.Valid {
					sets, args = append(sets, "duration_seconds = ?"), append(args, int64(now.Sub(run.started.Time).Seconds()))
				}
			}
		}
		for _, k := range []string{"error_message", "plan_output", "apply_output", "resources_to_add", "resources_to_change", "resources_to_destroy"} {
			if v[k] != nil {
				sets, args = append(sets, k+" = ?"), append(args, v[k])
			}
		}
		if len(sets) == 0 {
			httpapi.JSON(w, http.StatusOK, run.json(nil))
			return
		}
		res, err := s.db.ExecContext(r.Context(), "UPDATE runs SET "+strings.Join(sets, ", ")+" WHERE id = ? AND status = ?",
			append(args, id, run.status)...)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		if n, _ := res.RowsAffected(); n == 1 || attempt == 2 {
			break
		}
		// 읽은 뒤 다른 쪽(취소·다른 인스턴스)이 상태를 바꿨다: 새 상태로 다시 판단한다
	}
	if run := s.run(w, r, id); run != nil {
		httpapi.JSON(w, http.StatusOK, run.json(nil))
	}
}
