package lock

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"osi/internal/pytime"
)

// memStore 는 DynamoDB 조건부 쓰기와 같은 뜻으로 동작하는 메모리 저장소다.
type memStore struct {
	items   map[string]item
	failGet error
	updates []string
}

func newMem(items ...item) *memStore {
	m := &memStore{items: map[string]item{}}
	for _, it := range items {
		m.items[it["LockID"]] = it
	}
	return m
}

func (m *memStore) get(_ context.Context, ws string) (item, bool, error) {
	if m.failGet != nil {
		return nil, false, m.failGet
	}
	it, ok := m.items[ws]
	if !ok {
		return nil, false, nil
	}
	cp := item{"workspace_id": ws}
	for k, v := range it {
		cp[k] = v
	}
	return cp, true, nil
}

func (m *memStore) putIfAbsent(_ context.Context, it item) (bool, error) {
	if _, ok := m.items[it["LockID"]]; ok {
		return false, nil
	}
	m.items[it["LockID"]] = it
	return true, nil
}

func (m *memStore) delete(_ context.Context, ws string) error { delete(m.items, ws); return nil }

func (m *memStore) deleteWhere(ws, attr, want string) bool {
	if it, ok := m.items[ws]; ok && it[attr] == want {
		delete(m.items, ws)
		return true
	}
	return false
}

func (m *memStore) deleteIfRun(_ context.Context, ws, run string) (bool, error) {
	return m.deleteWhere(ws, "run_id", run), nil
}

func (m *memStore) deleteIfOwner(_ context.Context, ws, user string) (bool, error) {
	return m.deleteWhere(ws, "locked_by", user), nil
}

func (m *memStore) updateIfRun(_ context.Context, ws, run string, values []pair) (bool, error) {
	m.updates = append(m.updates, ws+":"+run)
	it, ok := m.items[ws]
	if !ok || it["run_id"] != run {
		return false, nil
	}
	for _, p := range values {
		it[p.key] = p.value
	}
	return true, nil
}

func (m *memStore) scan(context.Context) ([]item, error) {
	var out []item
	for _, it := range m.items {
		out = append(out, it)
	}
	return out, nil
}

var fixed = time.Date(2026, 10, 29, 11, 28, 10, 944554000, time.UTC)

func svcWith(db store) service {
	return service{db: db, ttl: time.Hour, now: func() time.Time { return fixed }}
}

func held(ws, user, run, op string) item {
	return item{"LockID": ws, "locked_by": user, "locked_at": "2026-10-29T10:00:00.000001+00:00",
		"expires_at": "2026-10-29T11:00:00.000001+00:00", "run_id": run, "operation": op}
}

func TestAcquireStoresPythonShapedItem(t *testing.T) {
	db := newMem()
	res, err := svcWith(db).acquire(context.Background(), "ws-1", "user-1", "run-1", "apply")
	if err != nil || !res.Locked || res.Message != "잠금 획득 성공" {
		t.Fatalf("%+v %v", res, err)
	}
	want := item{"LockID": "ws-1", "locked_by": "user-1", "locked_at": "2026-10-29T11:28:10.944554+00:00",
		"expires_at": "2026-10-29T12:28:10.944554+00:00", "run_id": "run-1", "operation": "apply"}
	if got := db.items["ws-1"]; !equal(got, want) {
		t.Errorf("저장 항목 %v\n원함 %v", got, want)
	}
}

func TestAcquireRejectedWhileOtherRunHolds(t *testing.T) {
	db := newMem(held("ws-1", "other-user", "run-plan", "plan"))
	res, err := svcWith(db).acquire(context.Background(), "ws-1", "user-2", "run-other", "plan")
	if err != nil || res.Locked || res.LockInfo.LockedBy != "other-user" || !strings.Contains(res.Message, "other-user") {
		t.Fatalf("%+v %v", res, err)
	}
	if len(db.updates) != 0 {
		t.Errorf("다른 Run 이면 갱신하지 않는다: %v", db.updates)
	}
}

func TestSameRunReacquiresAndUpdatesOperation(t *testing.T) {
	db := newMem(held("ws-1", "user-1", "run-1", "plan"))
	res, err := svcWith(db).acquire(context.Background(), "ws-1", "user-1", "run-1", "apply")
	if err != nil || !res.Locked || *res.LockInfo.Operation != "apply" || res.Message != "이 Run 이 이미 잠금을 쥐고 있습니다" {
		t.Fatalf("%+v %v", res, err)
	}
	if db.items["ws-1"]["operation"] != "apply" {
		t.Error("저장된 operation 도 바뀌어야 한다")
	}
}

func TestReleaseByOwnerAndRun(t *testing.T) {
	ctx := context.Background()
	db := newMem(held("ws-1", "user-1", "run-1", "plan"))
	s := svcWith(db)

	res, _ := s.release(ctx, "ws-1", "user-2", "")
	if !res.Locked || !strings.Contains(res.Message, "잠금 보유자: user-1") {
		t.Errorf("소유자가 아니면 거절: %+v", res)
	}
	// 같은 사용자의 다른 Run 이 run_id 로 풀어도 그 잠금은 남는다
	if res, _ = s.release(ctx, "ws-1", "user-1", "run-queued"); !res.Locked {
		t.Errorf("다른 Run 의 잠금은 남아야 한다: %+v", res)
	}
	if res, _ = s.release(ctx, "ws-1", "", "run-1"); res.Locked || res.Message != "잠금 해제 성공" {
		t.Errorf("%+v", res)
	}
	if res, _ = s.release(ctx, "ws-1", "user-1", ""); res.Locked || res.Message != "잠금이 존재하지 않습니다." {
		t.Errorf("%+v", res)
	}
}

func TestTransferMovesInOneStep(t *testing.T) {
	ctx := context.Background()
	db := newMem(held("ws-1", "user-1", "run-plan", "plan"))
	s := svcWith(db)
	res, err := s.transfer(ctx, "ws-1", "run-plan", "run-apply", "user-2", "apply")
	if err != nil || !res.Locked || *res.LockInfo.RunID != "run-apply" || res.LockInfo.LockedBy != "user-2" {
		t.Fatalf("%+v %v", res, err)
	}
	// 그 Run 이 쥔 잠금이 아니면 넘기지 않고 지금 잠금을 보여 준다
	res, _ = s.transfer(ctx, "ws-1", "run-plan", "run-x", "user-3", "apply")
	if res.Locked || *res.LockInfo.RunID != "run-apply" || res.Message != "넘길 잠금이 없습니다 (그 Run 이 쥔 잠금이 아님)" {
		t.Errorf("%+v", res)
	}
	if res, _ = s.transfer(ctx, "ws-9", "a", "b", "", "apply"); res.Locked || res.LockInfo != nil {
		t.Errorf("잠금이 없으면 lock_info 는 null: %+v", res)
	}
}

func TestForceUnlock(t *testing.T) {
	ctx := context.Background()
	db := newMem(held("ws-1", "user-1", "run-1", "plan"))
	s := svcWith(db)
	if res, _ := s.forceUnlock(ctx, "ws-1"); res.Message != "강제 잠금 해제 완료" || len(db.items) != 0 {
		t.Errorf("%+v", res)
	}
	if res, _ := s.forceUnlock(ctx, "ws-1"); res.Message != "잠금이 존재하지 않습니다." {
		t.Errorf("%+v", res)
	}
}

func TestListSkipsStateLocksAndBrokenTimes(t *testing.T) {
	db := newMem(
		held("ws-1", "user-1", "run-1", "apply"),
		// OpenTofu S3 백엔드가 같은 테이블에 쓰는 상태 잠금과 digest 항목
		item{"LockID": "osi-platform-state/org/ws-1.tfstate", "Info": "{}"},
		item{"LockID": "osi-platform-state/org/ws-1.tfstate-md5", "Digest": "abc"},
		item{"LockID": "ws-broken", "locked_by": "user-2", "locked_at": "not-a-time", "expires_at": "not-a-time"},
	)
	locks, err := svcWith(db).list(context.Background())
	if err != nil || len(locks) != 1 || locks[0].WorkspaceID != "ws-1" || *locks[0].Operation != "apply" {
		t.Fatalf("%+v %v", locks, err)
	}
	if empty, _ := svcWith(newMem()).list(context.Background()); empty == nil || len(empty) != 0 {
		t.Error("잠금이 없으면 null 이 아니라 빈 목록이다")
	}
}

func TestStoreErrorsPropagate(t *testing.T) {
	db := newMem()
	db.failGet = errors.New("throttled")
	if _, err := svcWith(db).status(context.Background(), "ws-1"); err == nil {
		t.Error("저장소 오류는 500 으로 올라가야 한다")
	}
}

func TestInfoKeepsMissingOptionalAsNull(t *testing.T) {
	li, err := info(item{"LockID": "ws-1", "locked_by": "u", "locked_at": "2026-10-29T10:00:00+00:00", "expires_at": "2026-10-29T11:00:00+00:00"})
	if err != nil || li.RunID != nil || li.Operation != nil || li.LockedAt != (pytime.Time{Time: li.LockedAt.Time}) {
		t.Errorf("%+v %v", li, err)
	}
}

func equal(a, b item) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
