package migration

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"osi/internal/pytime"
)

// store 는 migration_jobs 다. data 는 작업 전체의 pydantic JSON 이라 Python 판과 서로 읽는다.
type store struct{ db *sql.DB }

func encodeJob(j Job) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // pydantic 은 <>& 를 이스케이프하지 않는다
	if err := enc.Encode(j); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}

func naive(t *pytime.Time) any {
	if t == nil {
		return nil
	}
	return t.Time.UTC()
}

// put 은 작업을 통째로 쓴다 (Python session.merge: 있으면 덮어쓰기).
func (s store) put(ctx context.Context, j Job) error {
	data, err := encodeJob(j)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		"INSERT INTO migration_jobs (id, tfc_organization, status, created_at, updated_at, data) VALUES (?, ?, ?, ?, ?, ?) AS new "+
			"ON DUPLICATE KEY UPDATE tfc_organization = new.tfc_organization, status = new.status, created_at = new.created_at, "+
			"updated_at = new.updated_at, data = new.data",
		j.ID, j.TFCOrganization, j.Status, j.CreatedAt.Time.UTC(), naive(j.UpdatedAt), data)
	return err
}

var errNoJob = errors.New("마이그레이션 작업을 찾을 수 없습니다.")

func (s store) get(ctx context.Context, id string) (Job, error) {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT data FROM migration_jobs WHERE id = ?", id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, errNoJob
	}
	if err != nil {
		return Job{}, err
	}
	var j Job
	if err := json.Unmarshal([]byte(data), &j); err != nil {
		return Job{}, err
	}
	if j.WorkspaceResults == nil {
		j.WorkspaceResults = []WorkspaceResult{}
	}
	return j, nil
}

// check 는 Python list_jobs(limit=1) 다: 저장소에 닿는지(그리고 최근 작업을 읽을 수 있는지) 본다.
func (s store) check(ctx context.Context) error {
	var data string
	err := s.db.QueryRowContext(ctx, "SELECT data FROM migration_jobs ORDER BY created_at DESC LIMIT 1").Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	var j Job
	return json.Unmarshal([]byte(data), &j)
}

// leaseFor 는 실행 중 작업을 다른 소비자가 넘겨받기 전에 기다리는 시간이다. 실행 중에는 heartbeatEvery 마다 시각을 늘린다.
const (
	leaseFor       = 10 * time.Minute
	heartbeatEvery = time.Minute
)

// claim 은 큐 메시지를 받은 소비자가 작업을 잡는다: pending 이거나, in_progress 인데 갱신이 leaseFor 넘게 멈췄으면
// (실행하던 인스턴스가 죽었다) in_progress 로 바꾸고 true. 끝난 작업이면 false, 다른 소비자가 실행 중이면 errBusy.
// 같은 메시지가 두 번 와도(재전송, 롤링 배포) 작업은 한 번만 돈다.
func (s store) claim(ctx context.Context, id string, now time.Time) (Job, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Job{}, false, err
	}
	defer tx.Rollback()
	var status, data string
	var updated sql.NullTime
	err = tx.QueryRowContext(ctx, "SELECT status, updated_at, data FROM migration_jobs WHERE id = ? FOR UPDATE", id).Scan(&status, &updated, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, false, errNoJob
	}
	if err != nil {
		return Job{}, false, err
	}
	stale := status == statusInProgress && (!updated.Valid || now.Sub(updated.Time) > leaseFor)
	if status == statusInProgress && !stale {
		return Job{}, false, errBusy
	}
	if status != statusPending && !stale {
		return Job{}, false, nil
	}
	var j Job
	if err := json.Unmarshal([]byte(data), &j); err != nil {
		return Job{}, false, err
	}
	if j.WorkspaceResults == nil {
		j.WorkspaceResults = []WorkspaceResult{}
	}
	j.Status, j.UpdatedAt = statusInProgress, &pytime.Time{Time: now}
	encoded, err := encodeJob(j)
	if err != nil {
		return Job{}, false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE migration_jobs SET status = ?, updated_at = ?, data = ? WHERE id = ?",
		j.Status, now.UTC(), encoded, id); err != nil {
		return Job{}, false, err
	}
	return j, true, tx.Commit()
}

// heartbeat 는 실행 중임을 알린다 (claim 이 죽은 실행으로 보지 않게).
func (s store) heartbeat(ctx context.Context, id string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE migration_jobs SET updated_at = ? WHERE id = ? AND status = ?", now.UTC(), id, statusInProgress)
	return err
}
