package execution

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// Run 워커 (Python execution/workers/run_worker.py 와 queue_manager.dequeue·complete).
// 메시지 하나: 취소·메타데이터 없음은 버리고, 잠긴 워크스페이스는 재시도 큐로, 활성 등록(Lua) 뒤 DB 상태를 조건부로 running 으로
// 바꿔(선점) 맡고 ack 한다. Run 은 고루틴에서 돌고(동시 실행), 끝나면 완료 처리 뒤 활성 목록에서 지우고 같은 워크스페이스의
// queued Run 을 다시 큐에 넣는다.

// workStore 는 워커·완료 처리·정리기가 쓰는 runs 쓰기다 (sqlStore).
type workStore interface {
	runStore
	updateStatus(ctx context.Context, runID, status string, fields ...field) error
	updateStatusIf(ctx context.Context, runID string, expected []string, status string, fields ...field) (bool, error)
	updateFields(ctx context.Context, runID string, fields ...field) error
	findByStatus(ctx context.Context, status string) ([]*runRecord, error)
	findExpiredNeedsConfirmation(ctx context.Context, cutoff time.Time) ([]*runRecord, error)
	cleanupOldLogs(ctx context.Context, workspaceID string, keep int) (int64, error)
	createRun(ctx context.Context, r runRecord, queuePosition int) error
}

// notStarted 는 큐에서 꺼냈지만 아직 돌지 않은 상태다 (승인된 apply 는 applying 으로 기다린다).
var notStarted = []string{"queued", "applying", "pending"}

type worker struct {
	store         workStore
	redis         *redis.Client
	exec          *executor
	queue         *runQueue
	log           *slog.Logger
	instanceID    string
	maxConcurrent int
	lockURL       string
	http          *http.Client // 잠금 상태 조회 5초
	completion    *completion

	inflight      sync.WaitGroup
	running       atomic.Int64
	stopHeartbeat context.CancelFunc
}

// newInstanceID 는 인스턴스마다 다른 식별자다 (컨테이너에서는 hostname 이 컨테이너 ID 다).
func newInstanceID() string {
	host, _ := os.Hostname()
	b := make([]byte, 3)
	rand.Read(b)
	return fmt.Sprintf("%s-%d-%x", host, os.Getpid(), b)
}

type queueMessage struct {
	RunID       string `json:"run_id"`
	WorkspaceID string `json:"workspace_id"`
	Priority    any    `json:"priority"`
}

func (w *worker) handle(ctx context.Context, body []byte) outcome {
	var m queueMessage
	if err := json.Unmarshal(body, &m); err != nil || m.RunID == "" {
		w.log.Warn(fmt.Sprintf("디큐 중 오류: 읽을 수 없는 메시지를 버린다: %v", err))
		return outDrop
	}
	cancelled, err := isCancelled(ctx, w.redis, m.RunID)
	if err != nil {
		w.log.Warn(fmt.Sprintf("디큐 중 오류: %v", err))
		return outAgain
	}
	if cancelled {
		w.log.Info(fmt.Sprintf("취소된 Run 메시지 제거: run_id=%s", m.RunID))
		return outDrop
	}
	meta, err := getRunMeta(ctx, w.redis, m.RunID)
	if err != nil {
		return outAgain
	}
	if meta == nil {
		// 끝난 Run 의 중복 메시지 (완료 처리가 run_meta 를 지운다) 또는 만든 쪽이 메타데이터를 못 쓴 Run
		w.log.Error(fmt.Sprintf("Run 메타데이터 없음: run_id=%s", m.RunID))
		return outDrop
	}
	singleRunApply := meta.PlanRunID != "" && meta.PlanRunID == m.RunID
	if !singleRunApply && w.workspaceBlocked(ctx, m.WorkspaceID, m.RunID) {
		return outRetry // 잠금이 풀리면(완료·승인) 다시 본다
	}
	res, err := activateScript.Run(ctx, w.redis, []string{keyActive, keyActiveOwners},
		strconv.Itoa(w.maxConcurrent), m.RunID, m.WorkspaceID, w.instanceID).Int()
	if err != nil {
		w.log.Warn(fmt.Sprintf("디큐 중 오류: %v", err))
		return outAgain
	}
	switch res {
	case 0:
		w.log.Info(fmt.Sprintf("중복 메시지 제거 (atomic): run_id=%s", m.RunID))
		return outDrop
	case -1:
		w.log.Info(fmt.Sprintf("동시 실행 한도 도달, 재큐잉: run_id=%s", m.RunID))
		return outRetry
	}
	// 맡았다. DB 상태를 조건부로 running 으로 (다른 인스턴스·취소와 겹쳐도 한 번만)
	claimed, err := w.store.updateStatusIf(ctx, m.RunID, notStarted, "running", field{"started_at", utcnow()})
	if err != nil {
		w.releaseActive(ctx, m.RunID)
		w.log.Warn(fmt.Sprintf("Run 선점 실패, 다시 넣는다: run_id=%s, error=%v", m.RunID, err))
		return outAgain
	}
	if !claimed {
		rec, _ := w.store.get(ctx, m.RunID)
		status := ""
		if rec != nil {
			status = rec.Status
		}
		w.log.Info(fmt.Sprintf("이미 시작했거나 끝난 Run 메시지 버림: run_id=%s, status=%s", m.RunID, status))
		if status == "running" {
			w.releaseActive(ctx, m.RunID) // 다른 곳에서 돌고 있다: 그쪽의 활성 기록은 버려진 Run 정리가 본다
		} else {
			w.complete(ctx, m.RunID)
		}
		return outDrop
	}
	active, _ := w.redis.HLen(ctx, keyActive).Result()
	w.log.Info(fmt.Sprintf("Run 디큐: run_id=%s, workspace_id=%s, active=%d/%d", m.RunID, m.WorkspaceID, active, w.maxConcurrent))
	w.inflight.Add(1)
	w.running.Add(1)
	go func() {
		defer w.inflight.Done()
		defer w.running.Add(-1)
		w.executeRun(context.WithoutCancel(ctx), m.RunID, *meta)
	}()
	return outDrop
}

// workspaceBlocked 는 워크스페이스 잠금을 다른 Run 이 쥐었는지 본다. 조회하지 못하면 막힌 것으로 본다.
func (w *worker) workspaceBlocked(ctx context.Context, workspaceID, runID string) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	res, err := call(ctx, w.http, "GET", w.lockURL+"/api/v1/locks/"+workspaceID, nil)
	if err != nil {
		w.log.Warn(fmt.Sprintf("Lock Manager 조회 실패 (blocked 처리): ws=%s, error=%v", workspaceID, err))
		return true
	}
	if res.Status != 200 {
		return false
	}
	data, err := jsonObject(res)
	if err != nil {
		return true
	}
	locked, _ := pyGet(data, "locked", false)
	info, _ := pyGet(data, "lock_info", nil)
	holder, _ := pyGet(orObject(info), "run_id", nil)
	return pyTruthy(locked) && !(runID != "" && holder == runID)
}

func orObject(v any) pyjson.Object {
	if obj, ok := v.(pyjson.Object); ok && len(obj) > 0 {
		return obj
	}
	return pyjson.Object{}
}

// executeRun 은 Run 하나를 돌리고 완료 처리한 뒤 활성 목록에서 지운다 (Python _execute_run).
func (w *worker) executeRun(ctx context.Context, runID string, meta runMeta) {
	defer w.complete(ctx, runID)
	defer func() {
		if p := recover(); p != nil {
			w.log.Error(fmt.Sprintf("Run 실행 실패: run_id=%s, panic=%v", runID, p))
			now := utcnow()
			w.completion.done(ctx, runID, RunResult{RunID: runID, ExitCode: -1, ErrorMessage: fmt.Sprintf("워커 실행 오류: %v", p),
				StartedAt: now, CompletedAt: now}, false)
		}
	}()
	// 단일 Run 라이프사이클: 승인하면 workspace 서비스가 같은 run_id 로 plan_run_id=run_id 인 apply 메시지를 넣는다
	singleRunApply := meta.PlanRunID != "" && meta.PlanRunID == runID
	operation := meta.Operation
	if operation == "destroy" && meta.PlanRunID == "" {
		operation = "destroy_plan" // 전체 삭제는 먼저 삭제 plan (승인 대기)
	}
	// 승인 없이 적용하지 않는다 (롤링 배포 중 옛 인스턴스가 넣었을 수 있다)
	if meta.Operation == "apply" && meta.PlanRunID == "" {
		w.refuse(ctx, runID, "승인한 Plan 없이 Apply 를 실행하지 않습니다. Plan 을 실행한 뒤 승인하세요.", meta)
		return
	}
	retained := ""
	if meta.PlanRunID != "" {
		if plan, err := w.store.get(ctx, meta.PlanRunID); err == nil && plan != nil {
			retained = plan.ContainerID
		} else if err != nil {
			w.log.Error(fmt.Sprintf("Plan Run container_id 조회 실패: plan_run_id=%s, error=%v", meta.PlanRunID, err))
		}
		// 승인한 Plan 그대로 적용한다: 보존된 Plan 컨테이너가 없으면 새 컨테이너에서 다시 하지 않는다
		if retained == "" {
			w.refuse(ctx, runID, "보존된 Plan Pod 가 없어 승인한 Plan 그대로 적용할 수 없습니다. Plan 을 다시 실행하세요.", meta)
			return
		}
	}
	result := w.exec.Execute(ctx, RunRequest{RunID: runID, WorkspaceID: meta.WorkspaceID, Operation: operation,
		OrganizationID: meta.OrganizationID, ProjectID: meta.ProjectID, UserID: meta.UserID, TargetResources: meta.TargetResources,
		RetainedContainerID: retained})
	w.completion.done(ctx, runID, result, singleRunApply)
}

// refuse 는 Run 을 돌리지 않고 실패로 끝낸다. 승인 뒤 apply 는 plan 의 잠금을 이어 받으므로 이 Run 의 잠금만 푼다.
func (w *worker) refuse(ctx context.Context, runID, reason string, meta runMeta) {
	w.log.Warn(fmt.Sprintf("Run 실행 거부: run_id=%s, %s", runID, reason))
	if _, err := w.exec.releaseLock(ctx, meta.WorkspaceID, runID, meta.UserID); err != nil {
		w.log.Warn(fmt.Sprintf("거부한 Run 의 잠금 해제 실패 (남은 잠금 정리가 푼다): run_id=%s", runID))
	}
	now := utcnow()
	w.completion.done(ctx, runID, RunResult{RunID: runID, ExitCode: -1, ErrorMessage: reason, StartedAt: now, CompletedAt: now}, false)
}

func (w *worker) releaseActive(ctx context.Context, runID string) {
	w.redis.HDel(ctx, keyActive, runID)
	w.redis.HDel(ctx, keyActiveOwners, runID)
}

// complete 는 Run 을 활성 목록에서 지우고 메타데이터·취소 표시를 지운 뒤 같은 워크스페이스의 queued Run 을 다시 넣는다.
func (w *worker) complete(ctx context.Context, runID string) {
	ws, _ := w.redis.HGet(ctx, keyActive, runID).Result()
	w.releaseActive(ctx, runID)
	w.redis.Del(ctx, metaKey(runID), "run_cancelled:"+runID)
	if ws == "" {
		return
	}
	active, _ := w.redis.HLen(ctx, keyActive).Result()
	w.log.Info(fmt.Sprintf("Run 완료 처리: run_id=%s, workspace_id=%s, active=%d/%d", runID, ws, active, w.maxConcurrent))
	if err := w.requeueQueued(ctx, ws); err != nil {
		w.log.Warn(fmt.Sprintf("complete 후 재큐잉 실패 (무시): ws=%s, error=%v", ws, err))
	}
}

// requeueQueued 는 DB 의 queued Run 을 (workspaceID 가 비면 모두) 메타데이터와 함께 다시 큐에 넣는다.
// 중복 메시지는 활성 등록과 상태 선점이 거른다.
func (w *worker) requeueQueued(ctx context.Context, workspaceID string) error {
	queued, err := w.store.findByStatus(ctx, "queued")
	if err != nil {
		return err
	}
	for _, r := range queued {
		if workspaceID != "" && r.WorkspaceID != workspaceID {
			continue
		}
		operation := r.Operation
		if operation == "" {
			operation = "plan"
		}
		w.log.Info(fmt.Sprintf("queued Run 재큐잉: run_id=%s, workspace_id=%s", r.ID, r.WorkspaceID))
		if err := registerRunMeta(ctx, w.redis, r.ID, runMeta{WorkspaceID: r.WorkspaceID, Operation: operation,
			OrganizationID: r.OrganizationID, ProjectID: r.ProjectID, UserID: r.UserID}); err != nil {
			return err
		}
		if _, err := w.queue.enqueue(ctx, r.ID, r.WorkspaceID, 0); err != nil {
			return err
		}
	}
	return nil
}

// markPending·clearPending 은 승인 대기 워크스페이스 표시다 (큐 상태 조회가 본다).
func (w *worker) markPending(ctx context.Context, workspaceID, runID string) {
	w.redis.HSet(ctx, keyPendingWS, workspaceID, runID)
	w.log.Info(fmt.Sprintf("워크스페이스 승인 대기 등록: workspace_id=%s, run_id=%s", workspaceID, runID))
}

func (w *worker) clearPending(ctx context.Context, workspaceID string) {
	w.redis.HDel(ctx, keyPendingWS, workspaceID)
	w.log.Info(fmt.Sprintf("워크스페이스 승인 대기 해제: workspace_id=%s", workspaceID))
	if err := w.requeueQueued(ctx, workspaceID); err != nil {
		w.log.Warn(fmt.Sprintf("queued Run 재큐잉 실패 (무시): workspace_id=%s, error=%v", workspaceID, err))
	}
}

// heartbeat 는 이 인스턴스의 생존 신호다. 다른 인스턴스의 정리기가 이것이 끊긴 인스턴스의 Run 을 거둔다.
func (w *worker) heartbeat(ctx context.Context, ttl time.Duration) error {
	return w.redis.Set(ctx, instanceKeyPrefix+w.instanceID, "1", ttl).Err()
}

// parseBool 은 pydantic 의 bool 환경 변수다 (true/false, 1/0, yes/no, on/off).
func parseBool(v string, def bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "":
		return def, nil
	case "1", "true", "yes", "on", "t", "y":
		return true, nil
	case "0", "false", "no", "off", "f", "n":
		return false, nil
	}
	return false, fmt.Errorf("bool 이 아니다: %q", v)
}

func envInt(getenv func(string) string, name string, def int) (int, error) {
	v, err := strconv.Atoi(or(getenv(name), strconv.Itoa(def)))
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return v, nil
}

// newWorker 는 Run 워커를 만들고 큐 소비·생존 신호를 시작한다 (설정은 Python execution/config.py 의 EXEC_ 값).
func newWorker(ctx context.Context, getenv func(string) string, s *service, store sqlStore) (*worker, error) {
	ssl, err := parseBool(getenv("EXEC_RABBITMQ_USE_SSL"), false)
	if err != nil {
		return nil, fmt.Errorf("EXEC_RABBITMQ_USE_SSL: %w", err)
	}
	port, err := envInt(getenv, "EXEC_RABBITMQ_PORT", 5672)
	if err != nil {
		return nil, err
	}
	scheme := "amqp"
	if ssl {
		scheme = "amqps"
	}
	amqpURL := (&url.URL{Scheme: scheme, User: url.UserPassword(or(getenv("EXEC_RABBITMQ_USER"), "guest"), or(getenv("EXEC_RABBITMQ_PASSWORD"), "guest")),
		Host: net.JoinHostPort(or(getenv("EXEC_RABBITMQ_HOST"), "localhost"), strconv.Itoa(port)), Path: "/"}).String()
	defMax, err := envInt(getenv, "EXEC_MAX_CONCURRENT_RUNS", 10)
	if err != nil {
		return nil, err
	}
	ttl, err := envInt(getenv, "EXEC_INSTANCE_HEARTBEAT_TTL_SECONDS", 45)
	if err != nil {
		return nil, err
	}
	interval, err := envInt(getenv, "EXEC_INSTANCE_HEARTBEAT_INTERVAL_SECONDS", 10)
	if err != nil {
		return nil, err
	}
	summary, err := newSummarizer(getenv)
	if err != nil {
		return nil, err
	}
	w := &worker{store: store, redis: s.redis, exec: s.exec, log: s.log, instanceID: newInstanceID(),
		maxConcurrent: store.maxConcurrentRuns(ctx, defMax), lockURL: s.exec.lockManagerURL, http: &http.Client{}}
	w.completion = &completion{store: store, redis: s.redis, exec: s.exec, worker: w, policy: s.policy,
		http: &http.Client{}, summary: summary, log: s.log}
	w.queue = &runQueue{url: amqpURL, log: s.log, redis: s.redis, handle: w.handle}
	// Run 을 꺼내기 전에 생존 신호부터 올린다 (다른 인스턴스가 이 인스턴스의 Run 을 버려진 것으로 보지 않게)
	if err := w.heartbeat(ctx, time.Duration(ttl)*time.Second); err != nil {
		s.log.Warn("실행기 생존 신호 갱신 실패", "error", err.Error())
	}
	hbCtx, stopHB := context.WithCancel(context.Background())
	w.stopHeartbeat = stopHB
	go func() {
		for sleep(hbCtx, time.Duration(interval)*time.Second) {
			if err := w.heartbeat(hbCtx, time.Duration(ttl)*time.Second); err != nil && hbCtx.Err() == nil {
				s.log.Warn("실행기 생존 신호 갱신 실패", "error", err.Error())
			}
		}
	}()
	durations := map[string]time.Duration{}
	for name, def := range map[string]int{"EXEC_STALE_LOCK_CHECK_INTERVAL_SECONDS": 30, "EXEC_STALE_LOCK_GRACE_SECONDS": 300,
		"EXEC_POD_RETENTION_TTL_SECONDS": 3600, "EXEC_POD_RETENTION_CLEANUP_INTERVAL_SECONDS": 300, "EXEC_RUNTIME_SWEEP_INTERVAL_SECONDS": 300,
		"EXEC_RUNTIME_SWEEP_FINISHED_GRACE_SECONDS": 120, "EXEC_RUNTIME_SWEEP_ORPHAN_GRACE_SECONDS": 900} {
		v, err := envInt(getenv, name, def)
		if err != nil {
			return nil, err
		}
		durations[name] = time.Duration(v) * time.Second
	}
	r := &reaper{w: w, grace: durations["EXEC_STALE_LOCK_GRACE_SECONDS"], confirm: time.Duration(ttl) * time.Second,
		retentionTTL: durations["EXEC_POD_RETENTION_TTL_SECONDS"], sweepFinishedGrace: durations["EXEC_RUNTIME_SWEEP_FINISHED_GRACE_SECONDS"],
		sweepOrphanGrace: durations["EXEC_RUNTIME_SWEEP_ORPHAN_GRACE_SECONDS"], suspected: map[string]time.Time{}}
	// 정리 작업 (모든 인스턴스): 버려진 Run·남은 잠금·고아 요약, 승인 대기 TTL, 남은 실행 리소스
	go every(hbCtx, durations["EXEC_STALE_LOCK_CHECK_INTERVAL_SECONDS"], func() {
		r.recoverOrphans(hbCtx)
		r.releaseStaleLocks(hbCtx)
		r.resetOrphanedSummaries(hbCtx, store)
	})
	go every(hbCtx, durations["EXEC_POD_RETENTION_CLEANUP_INTERVAL_SECONDS"], func() { r.cleanupExpiredApprovals(hbCtx) })
	if w.exec.runtime != nil {
		go every(hbCtx, durations["EXEC_RUNTIME_SWEEP_INTERVAL_SECONDS"], func() { r.sweep(hbCtx) })
	}
	s.log.Info(fmt.Sprintf("실행기 인스턴스: %s, 동시 실행 %d", w.instanceID, w.maxConcurrent))
	w.queue.start()
	return w, nil
}

// stop 은 큐 소비·연결, AI 요약, 생존 신호를 멈추고 생존 신호를 지운다.
func (w *worker) stop() {
	if w.queue != nil {
		w.queue.close()
	}
	if w.completion != nil && w.completion.summary != nil {
		w.completion.summary.stop()
	}
	if w.stopHeartbeat != nil {
		w.stopHeartbeat()
	}
	if w.redis != nil && w.instanceID != "" {
		if err := w.redis.Del(context.Background(), instanceKeyPrefix+w.instanceID).Err(); err != nil {
			w.log.Warn("실행기 생존 신호 삭제 실패 (TTL 뒤 만료)", "error", err.Error())
		}
	}
}
