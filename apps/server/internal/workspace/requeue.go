package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"osi/internal/execution"
)

// 결정 2 (설계 결함 4): Run 을 만든 커밋과 큐 발행 사이에 프로세스가 죽으면 Run 이 queued 에 영원히 남는다 (API·webhook 모두).
// 발행이 확인되면 run_enqueued:{id}(하루)를 남기고(enqueueRun), 표시 없이 requeueAfter 넘게 queued 인 Run(하루 안)을 이 정리
// 작업이 다시 발행한다. 실행 엔진은 DB 조건부 선점(queued→running) 뒤에 ack 하므로 같은 Run 의 메시지가 둘이어도 한 번만 돈다.
// 실행 한도로 기다리는 Run 은 표시가 있어 다시 넣지 않는다. 섞여 도는 동안 Python 이 넣은 Run 은 표시가 없어 한 번 더 들어갈 수 있다.

const runEnqueued = "run_enqueued:"

// requeueAfterFrom 은 WS_REQUEUE_AFTER_SECONDS (기본 120초)다. 비교 시험은 시험 중 직접 만든 queued Run 을 건드리지 않게 늘린다.
func requeueAfterFrom(getenv func(string) string) time.Duration {
	if n, err := strconv.Atoi(getenv("WS_REQUEUE_AFTER_SECONDS")); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return 2 * time.Minute
}

func (s *service) requeueLoop(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.requeueStale(ctx); err != nil {
			s.log.Warn(fmt.Sprintf("멈춘 queued Run 정리 실패: %s", err))
		}
	}
}

type staleRun struct {
	id, workspaceID, operation string
	org, project, user         sql.NullString
	targets                    []byte
	priority                   int
}

func (s *service) requeueStale(ctx context.Context) error {
	now := utcnow()
	rows, err := s.db.QueryContext(ctx, "SELECT id, workspace_id, operation, organization_id, project_id, user_id, target_resources, priority FROM runs"+
		" WHERE status = 'queued' AND created_at < ? AND created_at > ? ORDER BY created_at LIMIT 100", now.Add(-s.requeueAfter), now.Add(-24*time.Hour))
	if err != nil {
		return err
	}
	var stale []staleRun
	for rows.Next() {
		var c staleRun
		if err := rows.Scan(&c.id, &c.workspaceID, &c.operation, &c.org, &c.project, &c.user, &c.targets, &c.priority); err != nil {
			rows.Close()
			return err
		}
		stale = append(stale, c)
	}
	rows.Close()
	for _, c := range stale {
		if n, err := s.redis.Exists(ctx, runEnqueued+c.id).Result(); err != nil || n > 0 {
			continue
		}
		// 여러 인스턴스 중 하나만 다시 넣는다 (1분 동안). 잡은 뒤 표시·상태를 다시 본다 (그 사이 원래 발행이 끝났거나 엔진이 잡았을 수 있다)
		if ok, err := s.redis.SetNX(ctx, "run_requeue:"+c.id, "1", time.Minute).Result(); err != nil || !ok {
			continue
		}
		var status string
		err := s.db.QueryRowContext(ctx, "SELECT status FROM runs WHERE id = ?", c.id).Scan(&status)
		if n, rerr := s.redis.Exists(ctx, runEnqueued+c.id).Result(); err != nil || status != "queued" || rerr != nil || n > 0 {
			continue
		}
		var targets []string
		if c.targets != nil {
			_ = json.Unmarshal(c.targets, &targets)
		}
		if _, err := s.enqueueRun(ctx, c.id, execution.RunMeta{WorkspaceID: c.workspaceID, Operation: c.operation, OrganizationID: c.org.String,
			ProjectID: c.project.String, UserID: c.user.String, TargetResources: targets}, c.priority); err != nil {
			s.log.Warn(fmt.Sprintf("멈춘 queued Run 다시 넣기 실패 (다음 정리 때 다시): run_id=%s, error=%s", c.id, err))
			continue
		}
		s.log.Warn(fmt.Sprintf("발행 표시 없이 멈춘 queued Run 을 다시 큐에 넣었다: run_id=%s", c.id))
	}
	return nil
}

// markEnqueued 는 발행이 확인된 Run 의 표시다. 남기지 못하면 정리 작업이 한 번 더 넣을 수 있다 (실행은 한 번).
func (s *service) markEnqueued(ctx context.Context, runID string) {
	if err := s.redis.Set(ctx, runEnqueued+runID, "1", 24*time.Hour).Err(); err != nil {
		s.log.Warn(fmt.Sprintf("발행 표시를 남기지 못했다: run_id=%s, error=%s", runID, err))
	}
}
