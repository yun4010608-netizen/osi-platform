package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"osi/internal/execution"
	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// Run 생성·취소·승인·폐기·전체 취소 (Python services/run_control_service.py, run_queue_manager.py, approval_service.record_vote·
// record_decision). 상태는 늘 조건부로 바꾼다: 겹친 요청(다른 인스턴스·실행 엔진)이 있어도 한쪽만 이긴다.

func (s *service) runControlRoutes(mux *http.ServeMux) {
	p := "/api/v1/runs"
	mux.HandleFunc("POST "+p+"/{$}", s.createRun)
	mux.HandleFunc("POST "+p+"/queue/cancel-all", s.cancelAllRuns)
	mux.HandleFunc("POST "+p+"/{run_id}/cancel", s.cancelRun)
	mux.HandleFunc("POST "+p+"/{run_id}/approve", s.approveRun)
	mux.HandleFunc("POST "+p+"/{run_id}/discard", s.discardRun)
}

var resourceAddress = regexp.MustCompile(`^(module\.[a-zA-Z_][a-zA-Z0-9_-]*\.)*[a-zA-Z_][a-zA-Z0-9_]*\.[a-zA-Z_][a-zA-Z0-9_-]*$`)

// enqueueRun 은 run_meta 를 쓰고 run_queue 에 넣는다 (Python enqueue). 발행 확인까지 기다린다 (aio_pika 채널 기본과 같다).
// 큐의 메시지 수(대략의 위치)를 돌려준다.
func (s *service) enqueueRun(ctx context.Context, runID string, meta execution.RunMeta, priority int) (int, error) {
	if err := execution.RegisterRunMeta(ctx, s.redis, runID, meta); err != nil {
		return 0, err
	}
	conn, err := amqp.DialConfig(s.amqpURL, amqp.Config{Dial: amqp.DefaultDial(5 * time.Second)})
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return 0, err
	}
	defer ch.Close()
	if err := ch.Confirm(false); err != nil {
		return 0, err
	}
	// 실행 엔진과 같은 인자로 선언한다 (이미 있으면 그대로)
	if err := ch.ExchangeDeclare(execution.RunExchange, "direct", true, false, false, false, nil); err != nil {
		return 0, err
	}
	if _, err := ch.QueueDeclare(execution.RunQueueName, true, false, false, false, nil); err != nil {
		return 0, err
	}
	if err := ch.QueueBind(execution.RunQueueName, "run", execution.RunExchange, false, nil); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	dc, err := ch.PublishWithDeferredConfirmWithContext(ctx, execution.RunExchange, "run", false, false, amqp.Publishing{
		Body: execution.RunMessage(runID, meta.WorkspaceID, priority, time.Now()), DeliveryMode: amqp.Persistent})
	if err != nil {
		return 0, err
	}
	if ok, err := dc.WaitContext(ctx); err != nil || !ok {
		return 0, fmt.Errorf("발행이 확인되지 않았다: %v", err)
	}
	position := 0
	if q, err := ch.QueueDeclarePassive(execution.RunQueueName, true, false, false, false, nil); err == nil {
		position = q.Messages
	}
	s.markEnqueued(ctx, runID) // 결정 2: 표시 없이 멈춘 queued Run 만 정리 작업이 다시 넣는다
	s.log.Info(fmt.Sprintf("Run 큐 등록: run_id=%s, workspace_id=%s, priority=%d, position=%d", runID, meta.WorkspaceID, priority, position))
	return position, nil
}

// markCancelled 는 실행 엔진이 보는 취소 표시를 남기고 실행 중 목록에서 뺀다 (Python queue_manager.cancel).
func (s *service) markCancelled(ctx context.Context, runID string) error {
	if err := s.redis.Set(ctx, "run_cancelled:"+runID, "1", 24*time.Hour).Err(); err != nil {
		return err
	}
	if err := s.redis.HDel(ctx, "active_runs", runID).Err(); err != nil {
		return err
	}
	return s.redis.HDel(ctx, "active_run_owners", runID).Err()
}

func (s *service) clearPending(ctx context.Context, workspaceID string) error {
	return s.redis.HDel(ctx, "pending_workspaces", workspaceID).Err()
}

// releaseLock 은 lock 서비스에 이 Run 의 잠금 해제를 부탁한다 (10초, 실패는 기록만 — Python release_lock).
func (s *service) releaseLock(ctx context.Context, workspaceID, runID, userID string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	q := url.Values{"run_id": {runID}, "user_id": {userID}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodDelete, s.lockURL+"/api/v1/locks/"+url.PathEscape(workspaceID)+"/lock?"+q.Encode(), nil)
	s.log.Info(fmt.Sprintf("Lock 해제 요청: workspace_id=%s, run_id=%s", workspaceID, runID))
	resp, err := s.http.Do(req)
	if err != nil {
		s.log.Warn(fmt.Sprintf("Lock 해제 연결 실패: workspace_id=%s, run_id=%s, error=%s", workspaceID, runID, err))
		return
	}
	resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusNoContent:
		s.log.Info(fmt.Sprintf("Lock 해제 완료: workspace_id=%s, run_id=%s", workspaceID, runID))
	case http.StatusForbidden:
		s.log.Info(fmt.Sprintf("다른 Run 의 lock 이라 해제하지 않음: workspace_id=%s, run_id=%s", workspaceID, runID))
	default:
		s.log.Warn(fmt.Sprintf("Lock 해제 실패 (status=%d): workspace_id=%s, run_id=%s", resp.StatusCode, workspaceID, runID))
	}
}

// cleanupContainer 는 실행 엔진에 보존 컨테이너(Pod) 정리를 부탁한다 (30초). 실패하면 오류를 돌려준다 (부르는 쪽이 기록만 한다).
func (s *service) cleanupContainer(ctx context.Context, runID, containerID string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.execURL+"/api/v1/runs/"+url.PathEscape(runID)+"/cleanup", nil)
	resp, err := s.http.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode < 400 {
		s.log.Info(fmt.Sprintf("Pod 정리 요청 완료: run_id=%s, container_id=%s", runID, containerID))
	} else {
		s.log.Warn(fmt.Sprintf("Pod 정리 요청 실패: run_id=%s, status=%d", runID, resp.StatusCode))
	}
	return nil
}

// runControl 은 취소·승인·폐기가 읽는 Run 의 칸이다.
type runControl struct {
	id, workspaceID, operation, status  string
	userID, orgID, projectID, container sql.NullString
	targets                             []byte
	created                             sql.NullTime
}

func (s *service) runForControl(w http.ResponseWriter, r *http.Request, id string) *runControl {
	var c runControl
	err := s.db.QueryRowContext(r.Context(), "SELECT id, workspace_id, operation, status, user_id, organization_id, project_id, container_id,"+
		" target_resources, created_at FROM runs WHERE id = ?", id).Scan(&c.id, &c.workspaceID, &c.operation, &c.status, &c.userID, &c.orgID,
		&c.projectID, &c.container, &c.targets, &c.created)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Run not found")
		return nil
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return nil
	}
	return &c
}

// createRun 은 plan·destroy Run 을 만들고 큐에 넣는다. apply 는 승인한 plan 에서만 시작한다.
// 큐에 넣지 못하면 Run 을 failed 로 두고 503 (queued 에 남지 않는다).
func (s *service) createRun(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	var v map[string]any
	if errs == nil {
		fields := []field{{name: "workspace_id", kind: httpapi.String}, {name: "operation", kind: httpapi.String, pattern: "^(plan|apply|destroy)$"},
			{name: "triggered_by", kind: httpapi.String, def: "api"}, {name: "user_id", kind: httpapi.String, def: ""},
			{name: "organization_id", kind: httpapi.String, def: ""}, {name: "project_id", kind: httpapi.String, def: ""},
			{name: "priority", kind: httpapi.Int, def: int64(0), ge: &zero}, {name: "target_resources", kind: httpapi.StringList, def: []string{}},
			{name: "auto_apply", kind: httpapi.Bool, def: false}}
		var missing []httpapi.ValidationError
		for _, name := range []string{"workspace_id", "operation"} {
			if _, ok := obj[name]; !ok {
				missing = append(missing, httpapi.ValidationError{Type: "missing", Loc: []any{"body", name}, Msg: "Field required"})
			}
		}
		var ferrs []httpapi.ValidationError
		v, ferrs = readFields(obj, fields, false)
		if n, ok := v["priority"].(int64); ok && n > 1 {
			ferrs = append(ferrs, httpapi.ValidationError{Type: "less_than_equal", Loc: []any{"body", "priority"},
				Msg: "Input should be less than or equal to 1", Input: obj["priority"]})
		}
		errs = mergeInOrder(missing, ferrs, fields)
		if raw, ok := obj["vcs_metadata"]; ok && raw != nil {
			if _, isDict := raw.(map[string]any); !isDict {
				errs = append(errs, httpapi.ValidationError{Type: "dict_type", Loc: []any{"body", "vcs_metadata"},
					Msg: "Input should be a valid dictionary", Input: raw})
			}
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx := r.Context()
	if c := callerFrom(r); c.identity != nil && *c.identity != "" {
		v["user_id"] = *c.identity
	}
	wsID, op, userID := v["workspace_id"].(string), v["operation"].(string), v["user_id"].(string)
	if op == "apply" {
		httpError(w, r, http.StatusUnprocessableEntity, "Apply 는 승인한 Plan 에서만 시작합니다. Plan 을 실행한 뒤 승인하세요.")
		return
	}
	var org string
	var project sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT organization_id, project_id FROM workspaces WHERE id = ? AND deleted_at IS NULL", wsID).Scan(&org, &project)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Workspace not found")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if role, _, err := s.resolveRoleARN(ctx, wsID); err != nil {
		internalError(w, r, s.log, err)
		return
	} else if role == "" {
		httpError(w, r, http.StatusBadRequest, "이 워크스페이스에 AWS 역할 ARN 이 없어 Run 을 만들 수 없습니다. 워크스페이스 설정의 OIDC 역할 ARN 이나 "+
			"프로젝트의 기본 역할 ARN 을 지정하세요.")
		return
	}
	targets := v["target_resources"].([]string)
	for _, addr := range targets {
		if !resourceAddress.MatchString(addr) {
			httpError(w, r, http.StatusUnprocessableEntity, "유효하지 않은 리소스 주소: "+addr)
			return
		}
	}
	var targetJSON, vcsJSON any
	if len(targets) > 0 {
		b, _ := json.Marshal(targets)
		targetJSON = string(b)
	}
	if raw, ok := obj["vcs_metadata"]; ok && raw != nil {
		b, _ := json.Marshal(raw) // MySQL JSON 이 키 순서를 정규화한다 (응답은 DB 에서 다시 읽는다)
		vcsJSON = string(b)
	}
	autoApply := "false"
	if v["auto_apply"].(bool) {
		autoApply = "true"
	}
	runID, now := "run_"+randomHex(12), utcnow()
	_, err = s.db.ExecContext(ctx, "INSERT INTO runs (id, workspace_id, operation, status, triggered_by, user_id, organization_id, project_id,"+
		" target_resources, auto_apply, vcs_metadata, priority, queue_position, created_by, created_at, is_speculative, plan_ai_summary_status,"+
		" policy_status) VALUES (?, ?, ?, 'queued', ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?, 0, 'none', 'none')",
		runID, wsID, op, v["triggered_by"], userID, org, project, targetJSON, autoApply, vcsJSON, v["priority"], or(userID, "system"), now)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	position, err := s.enqueueRun(ctx, runID, execution.RunMeta{WorkspaceID: wsID, Operation: op, OrganizationID: org, ProjectID: project.String,
		UserID: userID, TargetResources: targets}, int(v["priority"].(int64)))
	if err != nil {
		s.log.Error(fmt.Sprintf("Run 큐 등록 실패: run_id=%s, error=%s", runID, err))
		if _, uerr := s.db.ExecContext(context.WithoutCancel(ctx), "UPDATE runs SET status = 'failed', completed_at = ?, error_message = ?"+
			" WHERE id = ? AND status = 'queued'", utcnow(), "큐 등록 실패: "+err.Error(), runID); uerr != nil {
			s.log.Error("큐 등록 실패한 Run 을 failed 로 두지 못함: " + uerr.Error())
		}
		httpError(w, r, http.StatusServiceUnavailable, "Run 을 큐에 넣지 못했습니다. 잠시 뒤 다시 시도하세요.")
		return
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE runs SET queue_position = ? WHERE id = ?", position, runID); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.log.Info(fmt.Sprintf("Run 생성 완료: run_id=%s, workspace_id=%s, operation=%s", runID, wsID, op))
	var vcs []byte
	var created sql.NullTime
	var status, triggered string
	if err := s.db.QueryRowContext(ctx, "SELECT status, triggered_by, vcs_metadata, created_at FROM runs WHERE id = ?", runID).
		Scan(&status, &triggered, &vcs, &created); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	var vcsOut any
	if vcs != nil {
		vcsOut, _ = pyjson.Loads(vcs)
	}
	httpapi.JSON(w, http.StatusCreated, pyjson.KV("run_id", runID, "workspace_id", wsID, "operation", op, "status", status,
		"queue_position", position, "triggered_by", triggered, "user_id", userID, "organization_id", org, "project_id", project.String,
		"created_at", nullTime(created), "started_at", nil, "completed_at", nil, "error_message", "", "plan_run_id", nil, "apply_run_id", nil,
		"target_resources", targets, "auto_apply", autoApply == "true", "vcs_metadata", vcsOut))
}

var zero = int64(0)

// cancelRun 은 끝나지 않은 Run 을 취소한다: 상태를 조건부로 먼저 바꾸고, 실행 엔진의 취소 표시·보존 컨테이너·잠금·승인 대기를 정리한다.
func (s *service) cancelRun(w http.ResponseWriter, r *http.Request) {
	c := s.runForControl(w, r, r.PathValue("run_id"))
	if c == nil {
		return
	}
	if terminalStatuses[c.status] {
		httpError(w, r, http.StatusBadRequest, "이미 종료된 Run은 취소할 수 없습니다: "+c.status)
		return
	}
	ctx := r.Context()
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET status = 'cancelled', completed_at = ? WHERE id = ? AND status NOT IN"+
		" ('completed', 'failed', 'cancelled')", utcnow(), c.id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		httpError(w, r, http.StatusBadRequest, "이미 종료된 Run은 취소할 수 없습니다.")
		return
	}
	if err := s.markCancelled(ctx, c.id); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	switch c.status {
	case "running", "needs_confirmation", "pending", "applying":
		if c.container.String != "" {
			if err := s.cleanupContainer(ctx, c.id, c.container.String); err != nil {
				s.log.Warn(fmt.Sprintf("Pod 정리 실패 (cancel): run_id=%s, container_id=%s", c.id, c.container.String))
			}
		}
		s.releaseLock(ctx, c.workspaceID, c.id, c.userID.String)
		if err := s.clearPending(ctx, c.workspaceID); err != nil {
			internalError(w, r, s.log, err)
			return
		}
	}
	s.log.Info(fmt.Sprintf("Run 취소 완료: run_id=%s, previous_status=%s", c.id, c.status))
	httpapi.JSON(w, http.StatusOK, pyjson.KV("detail", "Run cancelled", "run_id", c.id, "status", "cancelled"))
}

// recordDecision 은 승인·폐기한 사람을 남긴다 (같은 사람이 이미 있으면 그 행을 바꾼다). 실패는 기록만.
func (s *service) recordDecision(ctx context.Context, runID string, actor *string, status string) {
	if actor == nil || *actor == "" {
		return
	}
	now := utcnow()
	_, err := s.db.ExecContext(ctx, "INSERT INTO approvals (id, run_id, approver_id, approver_email, status, created_at, responded_at)"+
		" VALUES (?, ?, ?, ?, ?, ?, ?)", "appr_"+randomHex(12), runID, *actor, *actor, status, now, now)
	if mysql.Duplicate(err) {
		_, err = s.db.ExecContext(ctx, "UPDATE approvals SET status = ?, responded_at = ? WHERE run_id = ? AND approver_id = ?", status, now, runID, *actor)
	}
	if err != nil {
		s.log.Warn(fmt.Sprintf("승인·폐기 기록 실패: run_id=%s, status=%s, error=%s", runID, status, err))
	}
}

// approveRun 은 승인 대기 plan·destroy 를 승인해 apply 를 큐에 넣는다. 다중 승인이면 표를 남기고 모자라면 202.
// 승인은 조건부(needs_confirmation → applying)라 겹쳐도 apply 는 한 번만 큐에 들어간다.
func (s *service) approveRun(w http.ResponseWriter, r *http.Request) {
	c := s.runForControl(w, r, r.PathValue("run_id"))
	if c == nil {
		return
	}
	if c.status != "needs_confirmation" {
		httpError(w, r, http.StatusBadRequest, "승인 대기 상태가 아닙니다: "+c.status)
		return
	}
	if c.operation != "plan" && c.operation != "destroy" {
		httpError(w, r, http.StatusBadRequest, "plan 또는 destroy Run만 승인할 수 있습니다.")
		return
	}
	ctx, approver := r.Context(), callerFrom(r).identity
	var approvals []any
	var required sql.NullBool
	var need sql.NullInt64
	err := s.db.QueryRowContext(ctx, "SELECT approval_required, required_approvals FROM workspaces WHERE id = ?", c.workspaceID).Scan(&required, &need)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		internalError(w, r, s.log, err)
		return
	}
	if required.Bool {
		if approver == nil || *approver == "" {
			httpError(w, r, http.StatusForbidden, "승인자를 알 수 없습니다.")
			return
		}
		if c.created.Valid && c.created.Time.Before(utcnow().Add(-24*time.Hour)) {
			httpError(w, r, http.StatusBadRequest, "plan 이 24시간보다 오래되었습니다. plan 을 다시 실행하세요.")
			return
		}
		now := utcnow()
		_, err := s.db.ExecContext(ctx, "INSERT INTO approvals (id, run_id, approver_id, approver_email, status, created_at, responded_at)"+
			" VALUES (?, ?, ?, ?, 'approved', ?, ?)", "appr_"+randomHex(12), c.id, *approver, *approver, now, now)
		if mysql.Duplicate(err) {
			httpError(w, r, http.StatusConflict, "이미 승인했습니다.")
			return
		}
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		var count int64
		if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM approvals WHERE run_id = ? AND status = 'approved'", c.id).Scan(&count); err != nil {
			internalError(w, r, s.log, err)
			return
		}
		want := max(1, need.Int64)
		approvals = []any{"approvals", count, "required_approvals", want}
		if count < want {
			s.log.Info(fmt.Sprintf("Run 승인 표 기록: run_id=%s, approver=%s, %d/%d", c.id, *approver, count, want))
			httpapi.JSON(w, http.StatusAccepted, pyjson.KV(append([]any{"run_id", c.id, "status", "needs_confirmation", "approved", false}, approvals...)...))
			return
		}
	}
	set := "status = 'applying', apply_started_at = COALESCE(apply_started_at, ?)"
	if approvals != nil {
		set += ", approval_status = 'approved'"
	}
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET "+set+" WHERE id = ? AND status = 'needs_confirmation'", utcnow(), c.id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		httpError(w, r, http.StatusConflict, "이미 승인되어 적용 중입니다.")
		return
	}
	if approvals == nil {
		s.recordDecision(ctx, c.id, approver, "approved")
	}
	if err := s.clearPending(ctx, c.workspaceID); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	op := "apply"
	if c.operation == "destroy" {
		op = "destroy"
	}
	var targets []string
	if c.targets != nil {
		_ = json.Unmarshal(c.targets, &targets)
	}
	if _, err := s.enqueueRun(ctx, c.id, execution.RunMeta{WorkspaceID: c.workspaceID, Operation: op, OrganizationID: c.orgID.String,
		ProjectID: c.projectID.String, UserID: c.userID.String, TargetResources: targets, PlanRunID: c.id}, 0); err != nil {
		s.log.Error(fmt.Sprintf("apply 큐 등록 실패: run_id=%s, error=%s", c.id, err))
		if _, uerr := s.db.ExecContext(context.WithoutCancel(ctx), "UPDATE runs SET status = 'needs_confirmation' WHERE id = ? AND status = 'applying'",
			c.id); uerr != nil {
			s.log.Error("apply 큐 등록 실패한 Run 을 되돌리지 못함: " + uerr.Error())
		}
		httpError(w, r, http.StatusServiceUnavailable, "apply 를 큐에 넣지 못했습니다. 잠시 뒤 다시 승인하세요.")
		return
	}
	s.log.Info(fmt.Sprintf("Run 승인 완료 (단일 Run): run_id=%s, operation=%s → applying", c.id, op))
	httpapi.JSON(w, http.StatusOK, pyjson.KV(append([]any{"run_id", c.id, "status", "applying", "approved", true}, approvals...)...))
}

// discardRun 은 승인 대기 Run 을 거부한다 (조건부로 cancelled), 보존 컨테이너·잠금·승인 대기를 정리한다.
func (s *service) discardRun(w http.ResponseWriter, r *http.Request) {
	c := s.runForControl(w, r, r.PathValue("run_id"))
	if c == nil {
		return
	}
	if c.status != "needs_confirmation" {
		httpError(w, r, http.StatusBadRequest, "승인 대기 상태가 아닙니다: "+c.status)
		return
	}
	ctx := r.Context()
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET status = 'cancelled', completed_at = ? WHERE id = ? AND status = 'needs_confirmation'",
		utcnow(), c.id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if n, _ := res.RowsAffected(); n != 1 {
		httpError(w, r, http.StatusConflict, "이미 승인되었거나 처리된 Run 입니다.")
		return
	}
	s.recordDecision(ctx, c.id, callerFrom(r).identity, "rejected")
	if err := s.cleanupContainer(ctx, c.id, c.container.String); err != nil {
		s.log.Warn(fmt.Sprintf("보존 컨테이너 정리 요청 실패 (discard): run_id=%s", c.id))
	}
	s.releaseLock(ctx, c.workspaceID, c.id, c.userID.String)
	if err := s.clearPending(ctx, c.workspaceID); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.log.Info(fmt.Sprintf("Run 거부 완료: run_id=%s", c.id))
	httpapi.JSON(w, http.StatusOK, pyjson.KV("detail", "Run discarded", "run_id", c.id, "status", "cancelled"))
}

var activeRunStatuses = []string{"queued", "running", "pending", "needs_confirmation", "applying"}

// cancelAllRuns 는 끝나지 않은 Run 을 모두 취소한다 (운영 복구용). 상태는 조건부로 바꾼다 — 그 사이 끝난 Run 은 덮지 않는다 (설계 고칠 점).
func (s *service) cancelAllRuns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.db.QueryContext(ctx, "SELECT id, workspace_id, status, user_id, container_id FROM runs WHERE status IN (?, ?, ?, ?, ?)",
		"queued", "running", "pending", "needs_confirmation", "applying")
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	type target struct{ id, ws, status, user, container string }
	var runs []target
	for rows.Next() {
		var t target
		var user, container sql.NullString
		if err := rows.Scan(&t.id, &t.ws, &t.status, &user, &container); err != nil {
			rows.Close()
			internalError(w, r, s.log, err)
			return
		}
		t.user, t.container = user.String, container.String
		runs = append(runs, t)
	}
	rows.Close()
	var ids []any
	cleaned, seen := 0, map[string]bool{}
	for _, t := range runs {
		if err := s.markCancelled(ctx, t.id); err != nil {
			s.log.Warn("취소 마크 실패 (bulk): run_id=" + t.id)
		}
		if t.status != "queued" {
			if t.container != "" {
				if err := s.cleanupContainer(ctx, t.id, t.container); err != nil {
					s.log.Warn("Pod 정리 실패 (bulk): run_id=" + t.id)
				} else {
					cleaned++
				}
			}
			s.releaseLock(ctx, t.ws, t.id, t.user)
			if t.ws != "" && !seen[t.ws] {
				seen[t.ws] = true
				if err := s.clearPending(ctx, t.ws); err != nil {
					s.log.Warn("pending 해제 실패 (bulk): ws=" + t.ws)
				}
			}
		}
		ids = append(ids, t.id)
	}
	if len(ids) > 0 {
		args := append([]any{utcnow()}, ids...)
		for _, st := range activeRunStatuses {
			args = append(args, st)
		}
		if _, err := s.db.ExecContext(ctx, "UPDATE runs SET status = 'cancelled', completed_at = ? WHERE id IN ("+placeholders(len(ids))+
			") AND status IN ("+placeholders(len(activeRunStatuses))+")", args...); err != nil {
			internalError(w, r, s.log, err)
			return
		}
	}
	purged := s.purgeRunQueue(ctx)
	removed, err := s.redis.HLen(ctx, "active_runs").Result()
	if err == nil && removed > 0 {
		err = s.redis.Del(ctx, "active_runs", "active_run_owners").Err()
	}
	if err != nil {
		s.log.Warn("active 초기화 실패 (bulk)")
		removed = 0
	}
	s.log.Info(fmt.Sprintf("전체 Run 일괄 취소: cancelled=%d, pods=%d, purged=%d, reset_active=%d", len(ids), cleaned, purged, removed))
	httpapi.JSON(w, http.StatusOK, pyjson.KV("detail", "실행 중/대기 중 Run을 모두 취소했습니다.", "cancelled_count", len(ids),
		"cleaned_pods", cleaned, "purged_messages", purged, "reset_active", removed))
}

// purgeRunQueue 는 run_queue 를 비운다 (실패하면 0).
func (s *service) purgeRunQueue(ctx context.Context) int {
	conn, err := amqp.DialConfig(s.amqpURL, amqp.Config{Dial: amqp.DefaultDial(5 * time.Second)})
	if err != nil {
		s.log.Warn("큐 purge 실패 (bulk)")
		return 0
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		return 0
	}
	defer ch.Close()
	n, err := ch.QueuePurge(execution.RunQueueName, false)
	if err != nil {
		s.log.Warn(fmt.Sprintf("run_queue purge 실패: %s", err))
		return 0
	}
	s.log.Info(fmt.Sprintf("run_queue purge: %d개 메시지 제거", n))
	return n
}
