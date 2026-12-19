package execution

import (
	"context"
	"fmt"
	"strings"
	"time"

	"osi/internal/pyjson"
	"osi/internal/pytime"
)

// 정리 작업 (Python stale_lock_reaper.py·pod_retention_cleanup.py·runtime_sweeper.py). 모든 인스턴스가 주기적으로 돈다.
// 같은 Run 은 Redis 선점(SET NX)으로 한 인스턴스만, 상태는 조건부로 한 번만 바꾼다. 시간만 보고 잠금을 풀지는 않는다:
// apply·승인 대기는 몇 시간 걸릴 수 있어서 살아 있는 Run 의 잠금을 풀면 두 Run 이 같은 상태 파일을 동시에 바꾼다.

const interruptedMessage = "Run 을 실행하던 서버 인스턴스가 중단되어 Run 이 중단되었습니다. " +
	"apply 중이었다면 상태 파일을 확인한 뒤 다시 실행하세요."

var finishedStatuses = map[string]bool{"completed": true, "failed": true, "cancelled": true, "policy_blocked": true}

// nonRunLockPrefixes 는 Run 이 아닌 잠금 소유자다 (조직 이름 변경, CLI 사용자): 잡은 쪽이나 관리자가 푼다.
var nonRunLockPrefixes = []string{"org-rename:", "cli:"}

type reaper struct {
	w                                    *worker
	grace, confirm                       time.Duration // 기록 없는 잠금·running Run 을 기다리는 시간, 생존 신호가 계속 없어야 하는 시간
	retentionTTL                         time.Duration // 승인 대기 Plan 컨테이너를 두는 시간
	sweepFinishedGrace, sweepOrphanGrace time.Duration
	suspected                            map[string]time.Time // 생존 신호가 없다고 처음 본 인스턴스 (단조 시계, 이 프로세스만)
}

// confirmedDead: 생존 신호(Redis TTL)가 한 번 없다고 바로 죽은 것으로 보지 않는다. 호스트·VM 이 잠들었다 깨면 모든 인스턴스의
// TTL 이 한꺼번에 만료되는데 살아 있는 인스턴스는 깬 뒤 다시 올린다. 단조 시계로 confirm 만큼 계속 없을 때만 죽은 것으로 본다.
func (r *reaper) confirmedDead(instance string, alive bool, now time.Time) bool {
	if alive {
		delete(r.suspected, instance)
		return false
	}
	first, ok := r.suspected[instance]
	if !ok {
		r.suspected[instance], first = now, now
	}
	return now.Sub(first) >= r.confirm
}

// findOrphans 는 소유 인스턴스가 죽은 활성 Run 과, DB 에는 running 인데 활성 목록에 없는 Run 이다.
func (r *reaper) findOrphans(ctx context.Context) (map[string]string, error) {
	w := r.w
	now := time.Now()
	active, err := w.redis.HGetAll(ctx, keyActive).Result()
	if err != nil {
		return nil, err
	}
	owners, err := w.redis.HGetAll(ctx, keyActiveOwners).Result()
	if err != nil {
		return nil, err
	}
	dead := map[string]bool{}
	orphans := map[string]string{}
	for runID, workspaceID := range active {
		if owner := owners[runID]; owner != "" {
			if _, seen := dead[owner]; !seen {
				n, err := w.redis.Exists(ctx, instanceKeyPrefix+owner).Result()
				if err != nil {
					return nil, err
				}
				dead[owner] = r.confirmedDead(owner, n > 0, now)
				if n == 0 && !dead[owner] {
					w.log.Info(fmt.Sprintf("실행기 생존 신호 없음, 지켜봄 (%.0f초 뒤 판단): instance=%s", r.confirm.Seconds(), owner))
				}
			}
			if !dead[owner] {
				continue
			}
		}
		orphans[runID] = workspaceID // 소유자 기록이 없으면 그 기록 이전 버전이 남긴 것이다
	}
	owned := map[string]bool{}
	for _, o := range owners {
		owned[o] = true
	}
	for instance := range r.suspected {
		if !owned[instance] {
			delete(r.suspected, instance)
		}
	}
	// 실행 중인 Run 은 꺼낼 때 활성 목록에 먼저 들어가므로, 시작한 지 grace 가 지났는데 없으면 버려진 것이다 (Redis 유실 등)
	running, err := w.store.findByStatus(ctx, "running")
	if err != nil {
		return nil, err
	}
	cutoff := utcnow().Add(-r.grace)
	for _, rec := range running {
		if _, ok := active[rec.ID]; !ok && rec.StartedAt != nil && rec.StartedAt.Before(cutoff) {
			if _, ok := orphans[rec.ID]; !ok {
				orphans[rec.ID] = rec.WorkspaceID
			}
		}
	}
	return orphans, nil
}

// recoverOrphans 는 버려진 Run 을 정리한다: 시작 전이면 다시 큐에, 실행 중이었으면 컨테이너를 지우고 failed 로 바꾼 뒤 잠금을 푼다.
func (r *reaper) recoverOrphans(ctx context.Context) int {
	w := r.w
	orphans, err := r.findOrphans(ctx)
	if err != nil {
		w.log.Error("버려진 Run 정리 태스크 오류", "error", err.Error())
		return 0
	}
	handled, recovered := 0, 0
	for runID, workspaceID := range orphans {
		if ok, err := w.redis.SetNX(ctx, recoveryPrefix+runID, w.instanceID, 120*time.Second).Result(); err != nil || !ok {
			continue // 다른 인스턴스가 정리 중
		}
		handled++
		if r.recoverRun(ctx, runID, workspaceID) {
			recovered++
		}
	}
	if handled > 0 {
		// 죽은 인스턴스가 재시도 큐에 두지 못하고 쥐고 있던 queued Run 도 살린다
		if err := w.requeueQueued(ctx, ""); err != nil {
			w.log.Warn("버려진 Run 정리 후 queued Run 재큐잉 실패", "error", err.Error())
		}
	}
	return recovered
}

func (r *reaper) recoverRun(ctx context.Context, runID, workspaceID string) bool {
	w := r.w
	rec, err := w.store.get(ctx, runID)
	if err != nil {
		w.log.Error(fmt.Sprintf("버려진 Run 정리 실패: run_id=%s, error=%v", runID, err))
		return false
	}
	if rec == nil {
		w.releaseActive(ctx, runID)
		return false
	}
	if rec.WorkspaceID != "" {
		workspaceID = rec.WorkspaceID
	}
	switch {
	case rec.Status == "queued" || rec.Status == "applying" || rec.Status == "pending":
		// 꺼냈지만 시작하기 전에 죽었다. 메타데이터는 남아 있으니 다시 큐에 넣는다
		w.releaseActive(ctx, runID)
		if _, err := w.queue.enqueue(ctx, runID, workspaceID, 0); err != nil {
			w.log.Error(fmt.Sprintf("버려진 Run 재큐잉 실패: run_id=%s, error=%v", runID, err))
			return false
		}
		w.log.Warn(fmt.Sprintf("시작 전에 버려진 Run 을 다시 큐에 넣음: run_id=%s, status=%s", runID, rec.Status))
		return true
	case rec.Status != "running":
		w.releaseActive(ctx, runID) // 상태를 바꾼 뒤 활성 목록에서 지우기 전에 죽었다
		return false
	}
	if rt := w.exec.runtime; rt != nil {
		err := func() error {
			if rec.ContainerID != "" {
				if err := rt.Cleanup(ctx, rec.ContainerID); err != nil {
					return err
				}
			}
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			return rt.CleanupRun(cctx, runID) // 컨테이너 id 를 저장하기 전에 죽었으면 run_id 로 찾는다
		}()
		if err != nil {
			// 컨테이너가 아직 상태 파일을 바꾸고 있을 수 있으니 잠금을 두고 다음 주기에 다시 본다
			w.log.Error(fmt.Sprintf("버려진 Run 의 컨테이너 정리 실패, 잠금 유지: run_id=%s, container_id=%s, error=%v", runID, rec.ContainerID, err))
			return false
		}
	}
	changed, err := w.store.updateStatusIf(ctx, runID, []string{"running"}, "failed",
		field{"error_message", interruptedMessage}, field{"completed_at", utcnow()})
	if err != nil {
		w.log.Error(fmt.Sprintf("버려진 Run 상태 저장 실패: run_id=%s, error=%v", runID, err))
		return false
	}
	if changed {
		// 풀지 못해도 Run 이 failed 라 남은 잠금 정리가 나중에 푼다
		if _, err := w.exec.releaseLock(ctx, workspaceID, runID, rec.UserID); err != nil {
			w.log.Warn(fmt.Sprintf("버려진 Run 의 잠금 해제 실패 (나중에 다시 시도): run_id=%s, workspace_id=%s", runID, workspaceID))
		}
		w.log.Warn(fmt.Sprintf("버려진 Run 정리: run_id=%s, workspace_id=%s", runID, workspaceID))
	}
	w.complete(ctx, runID)
	return changed
}

// releaseStaleLocks 는 쥔 Run 이 이미 끝났거나 기록이 없는(grace 가 지난) 잠금을 푼다. 승인 대기는 두고 TTL 정리가 맡는다.
func (r *reaper) releaseStaleLocks(ctx context.Context) int {
	w := r.w
	raw, err := w.exec.listLocks(ctx)
	if err != nil {
		w.log.Error("남은 잠금 정리 태스크 오류", "error", err.Error())
		return 0
	}
	locks, _ := pyIter(raw)
	released := 0
	for _, item := range locks {
		lock, ok := item.(pyjson.Object)
		if !ok {
			continue
		}
		get := func(key string) string {
			v, _ := pyGet(lock, key, nil)
			if !pyTruthy(v) {
				return ""
			}
			return pyStr(v)
		}
		runID, workspaceID := get("run_id"), get("workspace_id")
		if runID == "" || workspaceID == "" {
			continue // Run 없이 잡은 잠금은 관리자가 푼다
		}
		if hasPrefix(runID, nonRunLockPrefixes) {
			continue
		}
		rec, err := w.store.get(ctx, runID)
		if err != nil {
			continue
		}
		var reason, userID string
		switch {
		case rec == nil:
			locked, err := pytime.Parse(get("locked_at"))
			if err != nil || time.Since(locked.Time) < r.grace {
				continue
			}
			reason, userID = "Run 기록 없음", get("locked_by")
		case finishedStatuses[rec.Status]:
			reason, userID = fmt.Sprintf("Run 이 이미 끝남 (%s)", rec.Status), rec.UserID
		default:
			continue
		}
		if ok, err := w.exec.releaseLock(ctx, workspaceID, runID, userID); err != nil {
			w.log.Warn(fmt.Sprintf("남은 잠금 해제 실패 (다음 주기에 다시 시도): workspace_id=%s, run_id=%s", workspaceID, runID))
		} else if ok {
			released++
			w.log.Warn(fmt.Sprintf("남은 잠금 해제: workspace_id=%s, run_id=%s, 이유=%s", workspaceID, runID, reason))
		}
	}
	return released
}

func hasPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// resetOrphanedSummaries 는 생성 중 표시가 없는 AI 요약 pending 을 error 로 바꾼다 (만들던 인스턴스가 죽었다).
func (r *reaper) resetOrphanedSummaries(ctx context.Context, store sqlStore) int {
	w := r.w
	rows, err := store.db.QueryContext(ctx, "SELECT id FROM runs WHERE plan_ai_summary_status = 'pending'")
	if err != nil {
		return 0
	}
	var orphaned []any
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			if n, err := w.redis.Exists(ctx, summaryInflightPrefix+id).Result(); err == nil && n == 0 {
				orphaned = append(orphaned, id)
			}
		}
	}
	rows.Close()
	if len(orphaned) == 0 {
		return 0
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(orphaned)), ", ")
	res, err := store.db.ExecContext(ctx, "UPDATE runs SET plan_ai_summary_status = 'error' WHERE plan_ai_summary_status = 'pending' AND id IN ("+marks+")", orphaned...)
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		w.log.Info(fmt.Sprintf("고아 plan AI 요약 pending 정리: %d건", n))
	}
	return int(n)
}

// cleanupExpiredApprovals 는 승인을 TTL 넘게 기다린 Run 을 cancelled 로 바꾸고 보존한 Plan 컨테이너·잠금·승인 대기 표시를 정리한다.
// 상태를 조건부로 먼저 바꾼다: 그 사이 승인됐으면 손대지 않는다 (Python 은 조건 없이 바꾸고 컨테이너부터 지웠다).
func (r *reaper) cleanupExpiredApprovals(ctx context.Context) int {
	w := r.w
	expired, err := w.store.findExpiredNeedsConfirmation(ctx, utcnow().Add(-r.retentionTTL))
	if err != nil {
		w.log.Error("TTL 정리 태스크 오류", "error", err.Error())
		return 0
	}
	cleaned := 0
	for _, rec := range expired {
		w.log.Info(fmt.Sprintf("TTL 만료 Run 정리 시작: run_id=%s, workspace_id=%s, container_id=%s", rec.ID, rec.WorkspaceID, rec.ContainerID))
		changed, err := w.store.updateStatusIf(ctx, rec.ID, []string{"needs_confirmation"}, "cancelled", field{"completed_at", utcnow()})
		if err != nil {
			w.log.Error(fmt.Sprintf("TTL 만료 Run 상태 전환 실패: run_id=%s", rec.ID))
			continue
		}
		if !changed {
			continue // 그 사이 승인·취소됐다
		}
		if rec.ContainerID != "" && w.exec.runtime != nil {
			if err := w.exec.runtime.Cleanup(ctx, rec.ContainerID); err != nil {
				w.log.Error(fmt.Sprintf("TTL 만료 Pod 정리 실패 (계속 진행): run_id=%s, container_id=%s", rec.ID, rec.ContainerID))
			}
		}
		if _, err := w.exec.releaseLock(ctx, rec.WorkspaceID, rec.ID, rec.UserID); err != nil {
			w.log.Error(fmt.Sprintf("TTL 만료 Lock 해제 실패 (계속 진행): run_id=%s, workspace_id=%s", rec.ID, rec.WorkspaceID))
		}
		w.clearPending(ctx, rec.WorkspaceID)
		cleaned++
	}
	if cleaned > 0 {
		w.log.Info(fmt.Sprintf("TTL 정리 완료: %d건 처리", cleaned))
	}
	return cleaned
}

// sweep 은 정리 요청이 실패해 남은 실행 리소스(컨테이너·볼륨)를 치운다: 끝난 Run 것(finished grace 뒤),
// 기록 없는 이 설치본의 것(orphan grace 뒤). 다른 설치본·라벨 이전 리소스는 누구 것인지 몰라 두지 않는다.
func (r *reaper) sweep(ctx context.Context) int {
	w := r.w
	lister, ok := w.exec.runtime.(interface {
		ListRunResources(context.Context) (map[string]RunResources, error)
	})
	if !ok {
		return 0
	}
	resources, err := lister.ListRunResources(ctx)
	if err != nil {
		w.log.Error("남은 실행 리소스 정리 태스크 오류", "error", err.Error())
		return 0
	}
	now := utcnow()
	cleaned := 0
	for runID, found := range resources {
		rec, err := w.store.get(ctx, runID)
		if err != nil {
			continue
		}
		var reason string
		switch {
		case rec == nil:
			if !found.Ours || now.Sub(found.CreatedAt) < r.sweepOrphanGrace {
				continue
			}
			reason = "Run 기록 없음"
		case finishedStatuses[rec.Status]:
			finished := found.CreatedAt
			if rec.CompletedAt != nil {
				finished = *rec.CompletedAt
			}
			if now.Sub(finished) < r.sweepFinishedGrace {
				continue
			}
			reason = fmt.Sprintf("Run 이 끝남 (%s)", rec.Status)
		default:
			continue // 실행 중, apply 를 위해 보존 중, 대기 중
		}
		if ok, err := w.redis.SetNX(ctx, "runtime_sweep:"+runID, "1", 300*time.Second).Result(); err != nil || !ok {
			continue // 다른 인스턴스가 정리 중
		}
		cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		err = w.exec.runtime.CleanupRun(cctx, runID)
		cancel()
		if err != nil {
			w.log.Error(fmt.Sprintf("남은 실행 리소스 정리 실패 (다음 주기에 다시): run_id=%s, error=%v", runID, err))
			continue
		}
		cleaned++
		w.log.Warn(fmt.Sprintf("남은 실행 리소스 정리: run_id=%s, 이유=%s", runID, reason))
	}
	return cleaned
}

// every 는 stop 될 때까지 f 를 interval 마다 돈다 (처음은 바로).
func every(ctx context.Context, interval time.Duration, f func()) {
	for {
		f()
		if !sleep(ctx, interval) {
			return
		}
	}
}
