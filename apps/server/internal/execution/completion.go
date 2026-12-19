package execution

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// Run 완료 처리 (Python execution/main.py _on_run_completed 와 그 도우미, routes/runs.py approve_run).
// 결과에 따라 runs 상태를 바꾸고(같은 DB 를 쓴다), workspace 서비스에 결과를 알리고, plan 이면 정책 평가·자동 적용·승인 대기·AI 요약을 한다.

type completion struct {
	store   workStore
	redis   *redis.Client
	exec    *executor
	worker  *worker
	policy  *policyEngine
	http    *http.Client // workspace 동기화 10초
	summary *summarizer  // nil 이면 AI 요약을 만들지 않는다 (EXEC_PLAN_AI_SUMMARY_ENABLED)
	log     *slog.Logger
}

// syncRunStatus 는 workspace 서비스에 Run 결과를 알린다 (PATCH /api/v1/runs/{id}/status). 실패는 로그만.
func (c *completion) syncRunStatus(ctx context.Context, runID, status string, kv ...any) {
	payload := pyjson.KV(append([]any{"status", status}, kv...)...)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := call(ctx, c.http, "PATCH", c.exec.workspaceURL+"/api/v1/runs/"+runID+"/status", payload)
	switch {
	case err != nil:
		c.log.Warn(fmt.Sprintf("workspace-service 동기화 실패 (무시): run_id=%s, error=%v", runID, err))
	case res.Status < 300:
		c.log.Info(fmt.Sprintf("workspace-service 동기화 성공: run_id=%s, status=%s", runID, status))
	default:
		body := string(res.Body)
		if len(body) > 200 {
			body = body[:200]
		}
		c.log.Warn(fmt.Sprintf("workspace-service 동기화 응답 오류: run_id=%s, http_status=%d, body=%s", runID, res.Status, body))
	}
}

func orNow(t time.Time) time.Time {
	if t.IsZero() {
		return utcnow()
	}
	return t.UTC()
}

func errorText(r RunResult) string {
	if r.ErrorMessage != "" {
		return r.ErrorMessage
	}
	return r.Stderr
}

// chooseLog 는 완료 처리에 쓸 로그다: Redis 에 쌓인 로그와 실행기가 모은 로그 중 plan JSON 블록이 있는 쪽, 없으면 긴 쪽.
func (c *completion) chooseLog(ctx context.Context, runID, collected string) string {
	key := redisLogKeyPrefix + runID
	raw, err := c.redis.Get(ctx, key).Result()
	c.redis.Del(ctx, key) // 쓴 뒤 지운다
	if err != nil || raw == "" {
		return collected
	}
	redisLog := strings.ToValidUTF8(raw, "�")
	redisJSON, collectedJSON := strings.Contains(redisLog, planJSONStart), strings.Contains(collected, planJSONStart)
	switch {
	case redisJSON && !collectedJSON:
		return redisLog
	case collectedJSON && !redisJSON:
		return collected
	case utf8.RuneCountInString(redisLog) > utf8.RuneCountInString(collected):
		return redisLog
	}
	return collected
}

// done 은 Run 결과를 반영한다. singleRunApply 는 승인 뒤 같은 Run 의 apply (결과를 apply_output 에).
func (c *completion) done(ctx context.Context, runID string, result RunResult, singleRunApply bool) {
	defer c.cleanupOldLogs(ctx, runID)
	stdout := c.chooseLog(ctx, runID, result.Stdout)
	rec, err := c.store.get(ctx, runID)
	if err != nil {
		c.log.Error(fmt.Sprintf("Run 완료 처리 실패: run_id=%s, error=%v", runID, err))
		return
	}
	if rec != nil && rec.Status == "cancelled" { // 취소한 Run 의 상태를 덮어쓰지 않는다
		c.log.Info(fmt.Sprintf("이미 취소된 Run, 상태 업데이트 스킵: run_id=%s", runID))
		return
	}
	completedAt := field{"completed_at", orNow(result.CompletedAt)}
	if !result.Success {
		if singleRunApply {
			c.must(runID, c.store.updateFields(ctx, runID, field{"apply_output", stdout}))
			c.must(runID, c.store.updateStatus(ctx, runID, "failed", completedAt, field{"error_message", errorText(result)}))
			c.syncRunStatus(ctx, runID, "failed", "apply_output", stdout, "error_message", errorText(result))
			return
		}
		c.must(runID, c.store.updateStatus(ctx, runID, "failed", completedAt, field{"output", stdout}, field{"error_message", errorText(result)}))
		if rec != nil && (rec.Operation == "plan" || rec.Operation == "destroy") {
			c.syncRunStatus(ctx, runID, "failed", "error_message", errorText(result), "plan_output", stdout)
		} else {
			c.syncRunStatus(ctx, runID, "failed", "apply_output", stdout, "error_message", errorText(result))
		}
		return
	}
	if singleRunApply {
		c.must(runID, c.store.updateFields(ctx, runID, field{"apply_output", stdout}))
		c.must(runID, c.store.updateStatus(ctx, runID, "completed", completedAt))
		c.syncRunStatus(ctx, runID, "completed", "apply_output", stdout)
		return
	}
	if rec == nil || (rec.Operation != "plan" && rec.Operation != "destroy") {
		c.must(runID, c.store.updateStatus(ctx, runID, "completed", completedAt, field{"output", stdout}, field{"error_message", errorText(result)}))
		c.syncRunStatus(ctx, runID, "completed", "apply_output", stdout)
		return
	}
	if rec.IsSpeculative { // PR 의 speculative plan: 결과만 남긴다 (승인·apply 로 가지 않는다)
		c.finishSpeculative(ctx, rec, stdout, result)
		return
	}
	if !result.KeepLock { // 바뀐 것이 없다
		c.must(runID, c.store.updateStatus(ctx, runID, "completed", completedAt, field{"output", stdout}))
		c.syncPlanResult(ctx, runID, stdout)
	} else if !c.enforcePolicies(ctx, rec, stdout, result) {
		c.awaitApproval(ctx, rec, stdout)
	} else {
		return // 정책 차단: 요약도 만들지 않는다
	}
	c.startSummary(ctx, rec, stdout)
}

func (c *completion) must(runID string, err error) {
	if err != nil {
		c.log.Error(fmt.Sprintf("Run 상태 저장 실패: run_id=%s, error=%v", runID, err))
	}
}

// syncPlanResult 는 plan 출력과 리소스 수를 runs 에 쓴다 (출력은 가려 저장한다). 읽지 못하면 0건.
func (c *completion) syncPlanResult(ctx context.Context, runID, stdout string) {
	var add, change, destroy int
	if p, err := ParsePlan(stdout); err == nil && p != nil {
		add, change, destroy = p.Additions, p.Changes, p.Destructions
	} else if err != nil {
		c.log.Warn(fmt.Sprintf("plan 출력 파싱 실패 (무시): run_id=%s", runID))
	}
	if err := c.store.updateFields(ctx, runID, field{"plan_output", stdout}, field{"resources_to_add", add},
		field{"resources_to_change", change}, field{"resources_to_destroy", destroy}); err != nil {
		c.log.Warn(fmt.Sprintf("plan 결과 DB 저장 실패 (무시): run_id=%s, error=%v", runID, err))
	}
}

// awaitApproval 은 바뀐 것이 있는 plan 을 승인 대기로 둔다. 자동 적용이면 바로 승인한다
// (승인 필수 워크스페이스나 설정을 확인하지 못하면 자동 적용하지 않는다).
func (c *completion) awaitApproval(ctx context.Context, rec *runRecord, stdout string) {
	auto := rec.AutoApply == "true"
	approvalRequired := true
	if ws, err := c.exec.workspaceConfig(ctx, rec.WorkspaceID); err != nil {
		c.log.Warn(fmt.Sprintf("workspace 설정 조회 실패 (자동 적용하지 않음): run_id=%s, error=%v", rec.ID, err))
	} else {
		required, _ := pyGet(ws, "approval_required", false)
		approvalRequired = pyTruthy(required)
		mode, _ := pyGet(ws, "auto_apply_mode", "disabled")
		triggeredBy := rec.TriggeredBy
		if triggeredBy == "" {
			triggeredBy = "api"
		}
		if mode == "all" || (mode == "vcs" && triggeredBy == "vcs") {
			auto = true
		}
	}
	if auto && approvalRequired {
		c.log.Info(fmt.Sprintf("승인 필수 워크스페이스라 자동 적용하지 않음: run_id=%s", rec.ID))
		auto = false
	}
	c.must(rec.ID, c.store.updateStatus(ctx, rec.ID, "needs_confirmation", field{"output", stdout}))
	c.syncPlanResult(ctx, rec.ID, stdout)
	if !auto {
		c.worker.markPending(ctx, rec.WorkspaceID, rec.ID) // 같은 워크스페이스는 승인까지 기다린다
		return
	}
	c.log.Info(fmt.Sprintf("auto_apply 활성화, 자동 승인 진행: run_id=%s", rec.ID))
	if applyID, err := c.approve(ctx, rec.ID); err != nil {
		c.log.Error(fmt.Sprintf("auto_apply 자동 승인 실패: run_id=%s, error=%v", rec.ID, err))
	} else {
		c.log.Info(fmt.Sprintf("auto_apply 자동 승인 완료: run_id=%s, apply_run_id=%s", rec.ID, applyID))
	}
}

// approve 는 승인 대기 plan Run 을 끝내고 apply Run 을 만들어 큐에 넣는다 (Python approve_run, 자동 적용에서만 쓴다).
// plan 이 쥔 잠금은 놓지 않고 apply Run 으로 넘긴다.
func (c *completion) approve(ctx context.Context, runID string) (string, error) {
	rec, err := c.store.get(ctx, runID)
	if err != nil {
		return "", err
	}
	switch {
	case rec == nil:
		return "", fmt.Errorf("Run을 찾을 수 없습니다: %s", runID)
	case rec.Status != "needs_confirmation":
		return "", fmt.Errorf("승인 대기 상태가 아닙니다: %s", rec.Status)
	case rec.Operation != "plan" && rec.Operation != "destroy":
		return "", fmt.Errorf("plan 또는 destroy Run만 승인할 수 있습니다.")
	}
	b := make([]byte, 6)
	rand.Read(b)
	applyID := "run_" + hex.EncodeToString(b)
	operation := "apply"
	if rec.Operation == "destroy" {
		operation = "destroy"
	}
	if _, err := c.exec.transferLock(ctx, rec.WorkspaceID, runID, applyID, rec.UserID, operation); err != nil {
		c.log.Warn(fmt.Sprintf("잠금을 넘기지 못함 (apply 가 시작할 때 새로 잡는다): run_id=%s, error=%v", runID, err))
	}
	// 잠금을 넘긴 뒤에 plan Run 을 끝낸다 (먼저 끝내면 남은 잠금 정리가 "끝난 Run 의 잠금"으로 풀 수 있다)
	if err := c.store.updateStatus(ctx, runID, "completed", field{"completed_at", utcnow()}); err != nil {
		return "", err
	}
	c.worker.clearPending(ctx, rec.WorkspaceID)
	triggeredBy := rec.TriggeredBy
	if triggeredBy == "" {
		triggeredBy = "api"
	}
	apply := runRecord{ID: applyID, WorkspaceID: rec.WorkspaceID, Operation: operation, TriggeredBy: triggeredBy, UserID: rec.UserID,
		OrganizationID: rec.OrganizationID, ProjectID: rec.ProjectID, ContainerID: rec.ContainerID, PlanRunID: runID,
		TargetResources: rec.TargetResources}
	if err := c.store.createRun(ctx, apply, 0); err != nil {
		return "", err
	}
	if err := registerRunMeta(ctx, c.redis, applyID, runMeta{WorkspaceID: rec.WorkspaceID, Operation: operation,
		OrganizationID: rec.OrganizationID, ProjectID: rec.ProjectID, UserID: rec.UserID, TargetResources: rec.TargetResources,
		PlanRunID: runID}); err != nil {
		return "", err
	}
	position, err := c.worker.queue.enqueue(ctx, applyID, rec.WorkspaceID, 0)
	if err != nil {
		return "", err
	}
	return applyID, c.store.updateFields(ctx, applyID, field{"queue_position", position})
}

// policyInput 은 workspace 서비스가 준 유효 정책 목록을 평가할 정책으로 바꾼다 (Python 의 dict.get 과 같은 기본값).
// shortcut: dict 가 아닌 항목은 Python 이 예외를 내지만 여기서는 건너뛴다.
func policyInput(list []any) []Policy {
	var out []Policy
	for _, item := range list {
		pol, ok := item.(pyjson.Object)
		if !ok {
			continue
		}
		get := func(key string, def any) any { v, _ := pyGet(pol, key, def); return v }
		rego, level := get("rego", nil), get("enforcement_level", nil)
		p := Policy{ID: pyStr(get("id", "")), Name: pyStr(get("name", "")), Enabled: pyTruthy(get("enabled", true))}
		if pyTruthy(rego) {
			p.Rego = pyStr(rego)
		}
		if pyTruthy(level) {
			p.EnforcementLevel = pyStr(level)
		}
		out = append(out, p)
	}
	return out
}

// enforcePolicies 는 plan 결과를 정책으로 평가한다. mandatory 위반이면 policy_blocked 로 바꾸고 잠금·컨테이너를 정리한 뒤 true.
// 정책 목록을 받지 못하면 평가하지 않고 진행한다 (fail-open: 플랫폼 가용성 우선, 결과는 error 로 남긴다).
func (c *completion) enforcePolicies(ctx context.Context, rec *runRecord, stdout string, result RunResult) bool {
	_, planJSON := ExtractPlanJSON(stdout)
	if planJSON == nil || *planJSON == "" {
		c.log.Info(fmt.Sprintf("plan JSON 없음 → 정책 평가 스킵: run_id=%s", rec.ID))
		return false
	}
	list, err := c.exec.projectPolicies(ctx, rec.ProjectID)
	if err != nil {
		c.log.Warn(fmt.Sprintf("정책 조회 실패 → 평가 스킵(fail-open): run_id=%s, error=%v", rec.ID, err))
		if err := c.store.updateFields(ctx, rec.ID, field{"policy_status", "error"},
			field{"policy_result", `{"status": "error", "reason": "policy_fetch_failed"}`}); err != nil {
			c.log.Warn(fmt.Sprintf("정책 error 상태 저장 실패 (무시): run_id=%s", rec.ID))
		}
		return false
	}
	if len(list) == 0 {
		return false
	}
	check := c.policy.EvaluatePolicies(ctx, policyInput(list), *planJSON)
	if text, err := pyjson.DumpsUnicode(check.Object()); err == nil {
		if err := c.store.updateFields(ctx, rec.ID, field{"policy_status", check.Status}, field{"policy_result", text}); err != nil {
			c.log.Warn(fmt.Sprintf("정책 결과 저장 실패 (무시): run_id=%s", rec.ID))
		}
	}
	if !check.Blocked() {
		return false
	}
	c.log.Warn(fmt.Sprintf("정책 위반으로 plan 차단: run_id=%s, status=%s, violations=%d", rec.ID, check.Status, len(check.Violations)))
	c.syncPlanResult(ctx, rec.ID, stdout) // 차단이어도 plan 은 보여 준다
	c.must(rec.ID, c.store.updateStatus(ctx, rec.ID, "policy_blocked", field{"completed_at", orNow(result.CompletedAt)}, field{"output", stdout}))
	c.releaseAndClean(ctx, rec, "정책 차단 후")
	return true
}

// releaseAndClean 은 승인 대기를 위해 붙들었던 잠금을 풀고 보존한 컨테이너를 지운다.
func (c *completion) releaseAndClean(ctx context.Context, rec *runRecord, when string) {
	if _, err := c.exec.releaseLock(ctx, rec.WorkspaceID, rec.ID, rec.UserID); err != nil {
		c.log.Warn(fmt.Sprintf("%s lock 해제 실패 (무시): run_id=%s", when, rec.ID))
	}
	if rec.ContainerID != "" && c.exec.runtime != nil {
		if err := c.exec.runtime.Cleanup(ctx, rec.ContainerID); err != nil {
			c.log.Warn(fmt.Sprintf("%s Pod 정리 실패 (무시): run_id=%s", when, rec.ID))
		}
	}
}

// finishSpeculative 는 PR speculative plan 을 끝낸다: 정책은 평가하되 승인·apply 로 가지 않고, 잡아 둔 잠금·컨테이너를 바로 푼다.
func (c *completion) finishSpeculative(ctx context.Context, rec *runRecord, stdout string, result RunResult) {
	if c.enforcePolicies(ctx, rec, stdout, result) {
		return
	}
	c.syncPlanResult(ctx, rec.ID, stdout)
	c.must(rec.ID, c.store.updateStatus(ctx, rec.ID, "completed", field{"completed_at", orNow(result.CompletedAt)}, field{"output", stdout}))
	if result.KeepLock {
		c.releaseAndClean(ctx, rec, "speculative plan")
	}
	c.startSummary(ctx, rec, stdout)
}

// cleanupOldLogs 는 워크스페이스의 최근 5개를 뺀 Run 로그를 비운다.
func (c *completion) cleanupOldLogs(ctx context.Context, runID string) {
	rec, err := c.store.get(ctx, runID)
	if err != nil || rec == nil || rec.WorkspaceID == "" {
		return
	}
	if n, err := c.store.cleanupOldLogs(ctx, rec.WorkspaceID, 5); err != nil {
		c.log.Warn(fmt.Sprintf("오래된 로그 정리 실패 (무시): run_id=%s", runID))
	} else if n > 0 {
		c.log.Info(fmt.Sprintf("오래된 로그 정리: workspace_id=%s, 정리된 Run 수=%d", rec.WorkspaceID, n))
	}
}

// startSummary 는 plan AI 요약을 뒤에서 만든다 (워크스페이스 설정이 켜져 있을 때, 완료 처리를 늦추지 않는다).
func (c *completion) startSummary(ctx context.Context, rec *runRecord, stdout string) {
	if c.summary == nil {
		return
	}
	c.summary.start(ctx, c, rec.ID, rec.WorkspaceID, stdout)
}
