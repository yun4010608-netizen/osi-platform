package execution

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"osi/internal/pyjson"
)

// runs 테이블 읽기·쓰기 (Python execution/services/run_repository.py). 스키마는 workspace 모델과 Alembic 이 맡는다.

// runRecord 는 실행 엔진이 쓰는 runs 행의 칸이다 (NULL 문자열은 빈 문자열).
type runRecord struct {
	ID, WorkspaceID, Operation, Status, TriggeredBy string
	UserID, OrganizationID, ProjectID, ContainerID  string
	PlanRunID, AutoApply, Output, ErrorMessage      string
	IsSpeculative                                   bool
	TargetResources                                 []string // JSON 목록 (없으면 nil)
	StartedAt, CompletedAt, CreatedAt               *time.Time
}

type runStore interface {
	get(ctx context.Context, runID string) (*runRecord, error)
	setContainerID(ctx context.Context, runID, containerID string) error
}

type sqlStore struct{ db *sql.DB }

const runColumns = "id, workspace_id, operation, status, triggered_by, user_id, organization_id, project_id, container_id, " +
	"plan_run_id, auto_apply, output, error_message, is_speculative, target_resources, started_at, completed_at, created_at"

func scanRun(row interface{ Scan(...any) error }) (*runRecord, error) {
	var s [13]sql.NullString
	var speculative sql.NullBool
	var targets sql.NullString
	var started, completed, created sql.NullTime
	err := row.Scan(&s[0], &s[1], &s[2], &s[3], &s[4], &s[5], &s[6], &s[7], &s[8], &s[9], &s[10], &s[11], &s[12],
		&speculative, &targets, &started, &completed, &created)
	if err != nil {
		return nil, err
	}
	r := &runRecord{ID: s[0].String, WorkspaceID: s[1].String, Operation: s[2].String, Status: s[3].String, TriggeredBy: s[4].String,
		UserID: s[5].String, OrganizationID: s[6].String, ProjectID: s[7].String, ContainerID: s[8].String, PlanRunID: s[9].String,
		AutoApply: s[10].String, Output: s[11].String, ErrorMessage: s[12].String, IsSpeculative: speculative.Bool}
	if targets.Valid {
		if v, err := pyjson.Loads([]byte(targets.String)); err == nil {
			if list, ok := v.([]any); ok {
				for _, item := range list {
					r.TargetResources = append(r.TargetResources, pyStr(item))
				}
			}
		}
	}
	for _, t := range []struct {
		src *sql.NullTime
		dst **time.Time
	}{{&started, &r.StartedAt}, {&completed, &r.CompletedAt}, {&created, &r.CreatedAt}} {
		if t.src.Valid {
			v := t.src.Time
			*t.dst = &v
		}
	}
	return r, nil
}

func (s sqlStore) get(ctx context.Context, runID string) (*runRecord, error) {
	r, err := scanRun(s.db.QueryRowContext(ctx, "SELECT "+runColumns+" FROM runs WHERE id = ?", runID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

func (s sqlStore) setContainerID(ctx context.Context, runID, containerID string) error {
	_, err := s.db.ExecContext(ctx, "UPDATE runs SET container_id = ? WHERE id = ?", containerID, runID)
	return err
}

// field 는 UPDATE 의 칸 하나다 (Python 의 키워드 인자 순서대로 쓴다).
type field struct {
	Column string
	Value  any
}

// utcnow 는 Python osi.common.clock.utcnow (시간대 없는 UTC) 다.
func utcnow() time.Time { return time.Now().UTC() }

// setClauses 는 칸들의 SET 절이다. 출력 칸은 plan JSON 의 민감 값을 가려 저장한다.
func setClauses(fields []field) (string, []any) {
	parts := make([]string, 0, len(fields))
	args := make([]any, 0, len(fields))
	for _, f := range fields {
		v := f.Value
		if out, ok := v.(string); ok && (f.Column == "output" || f.Column == "plan_output" || f.Column == "apply_output") {
			v = RedactPlanOutput(out)
		}
		if strings.HasPrefix(f.Column, "COALESCE:") { // 이미 있으면 그대로 두는 단계 시각
			col := strings.TrimPrefix(f.Column, "COALESCE:")
			parts = append(parts, col+" = COALESCE("+col+", ?)")
		} else {
			parts = append(parts, f.Column+" = ?")
		}
		args = append(args, v)
	}
	return strings.Join(parts, ", "), args
}

// statusFields 는 상태와 함께 남길 단계 시각이다 (같은 상태를 다시 보고해도 처음 시각을 둔다).
func statusFields(status string, fields []field) []field {
	out := []field{{"status", status}}
	switch status {
	case "needs_confirmation":
		out = append(out, field{"COALESCE:plan_finished_at", utcnow()})
	case "applying":
		out = append(out, field{"COALESCE:apply_started_at", utcnow()})
	}
	return append(out, fields...)
}

func (s sqlStore) updateStatus(ctx context.Context, runID, status string, fields ...field) error {
	set, args := setClauses(statusFields(status, fields))
	_, err := s.db.ExecContext(ctx, "UPDATE runs SET "+set+" WHERE id = ?", append(args, runID)...)
	return err
}

// updateStatusIf 는 지금 상태가 expected 중 하나일 때만 바꾼다 (여러 인스턴스가 같은 Run 을 만져도 한 번만). 바꿨으면 true.
func (s sqlStore) updateStatusIf(ctx context.Context, runID string, expected []string, status string, fields ...field) (bool, error) {
	set, args := setClauses(statusFields(status, fields))
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(expected)), ", ")
	args = append(args, runID)
	for _, e := range expected {
		args = append(args, e)
	}
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET "+set+" WHERE id = ? AND status IN ("+marks+")", args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s sqlStore) updateFields(ctx context.Context, runID string, fields ...field) error {
	if len(fields) == 0 {
		return nil
	}
	set, args := setClauses(fields)
	_, err := s.db.ExecContext(ctx, "UPDATE runs SET "+set+" WHERE id = ?", append(args, runID)...)
	return err
}

func (s sqlStore) query(ctx context.Context, where string, args ...any) ([]*runRecord, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+runColumns+" FROM runs WHERE "+where+" ORDER BY created_at ASC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*runRecord
	for rows.Next() {
		r, err := scanRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s sqlStore) findByStatus(ctx context.Context, status string) ([]*runRecord, error) {
	return s.query(ctx, "status = ?", status)
}

// findExpiredNeedsConfirmation 은 cutoff 전에 만든 승인 대기 Run 이다 (보존 컨테이너 TTL).
func (s sqlStore) findExpiredNeedsConfirmation(ctx context.Context, cutoff time.Time) ([]*runRecord, error) {
	return s.query(ctx, "status = 'needs_confirmation' AND created_at < ?", cutoff)
}

// cleanupOldLogs 는 워크스페이스의 최근 keep 개를 뺀 Run 의 output·error_message 를 비운다. 비운 수.
func (s sqlStore) cleanupOldLogs(ctx context.Context, workspaceID string, keep int) (int64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id FROM runs WHERE workspace_id = ? ORDER BY created_at DESC LIMIT ?", workspaceID, keep)
	if err != nil {
		return 0, err
	}
	var recent []any
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return 0, err
		}
		recent = append(recent, id)
	}
	rows.Close()
	if len(recent) == 0 {
		return 0, nil
	}
	marks := strings.TrimSuffix(strings.Repeat("?, ", len(recent)), ", ")
	res, err := s.db.ExecContext(ctx, "UPDATE runs SET output = '', error_message = '' WHERE workspace_id = ? AND id NOT IN ("+marks+
		") AND (output != '' OR error_message != '')", append([]any{workspaceID}, recent...)...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// createRun 은 새 Run 을 만든다 (자동 적용의 apply Run). 넣지 않는 칸은 workspace 모델의 기본값이다.
func (s sqlStore) createRun(ctx context.Context, r runRecord, queuePosition int) error {
	var targets any
	if r.TargetResources != nil {
		list := make([]any, len(r.TargetResources))
		for i, t := range r.TargetResources {
			list[i] = t
		}
		targets = pyjson.Dumps(list)
	}
	now := utcnow()
	_, err := s.db.ExecContext(ctx, "INSERT INTO runs (id, workspace_id, operation, target_resources, status, triggered_by, is_speculative, "+
		"user_id, organization_id, project_id, queue_position, container_id, plan_run_id, auto_apply, priority, output, error_message, "+
		"plan_ai_summary_status, policy_status, approval_status, created_by, created_at) "+
		"VALUES (?, ?, ?, ?, 'queued', ?, 0, ?, ?, ?, ?, ?, ?, 'false', 0, '', '', 'none', 'none', 'pending', 'system', ?)",
		r.ID, r.WorkspaceID, r.Operation, targets, r.TriggeredBy, r.UserID, r.OrganizationID, r.ProjectID, queuePosition,
		r.ContainerID, r.PlanRunID, now)
	return err
}

// maxConcurrentRuns 는 조직 런타임 설정의 동시 실행 수다 (없으면 def).
func (s sqlStore) maxConcurrentRuns(ctx context.Context, def int) int {
	var n sql.NullInt64
	if err := s.db.QueryRowContext(ctx, "SELECT max_concurrent_runs FROM organizations LIMIT 1").Scan(&n); err != nil || !n.Valid || n.Int64 == 0 {
		return def
	}
	return int(n.Int64)
}
