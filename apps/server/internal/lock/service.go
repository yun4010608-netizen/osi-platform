package lock

import (
	"context"
	"errors"
	"time"

	"osi/internal/pytime"
)

// Info · Response 는 Python LockInfo · LockResponse 와 같은 필드·순서다.
type Info struct {
	WorkspaceID string      `json:"workspace_id"`
	LockedBy    string      `json:"locked_by"`
	LockedAt    pytime.Time `json:"locked_at"`
	ExpiresAt   pytime.Time `json:"expires_at"`
	RunID       *string     `json:"run_id"`
	Operation   *string     `json:"operation"`
}

type Response struct {
	Locked   bool   `json:"locked"`
	LockInfo *Info  `json:"lock_info"`
	Message  string `json:"message"`
}

type service struct {
	db  store
	ttl time.Duration
	now func() time.Time
}

func optional(it item, k string) *string {
	if v, ok := it[k]; ok {
		return &v
	}
	return nil
}

// info 는 잠금 항목을 Info 로 바꾼다. 필요한 속성이 없거나 시각이 깨졌으면 오류다.
func info(it item) (*Info, error) {
	id := it["workspace_id"]
	if id == "" {
		id = it["LockID"]
	}
	lockedBy, ok := it["locked_by"]
	if !ok {
		return nil, errors.New("잠금 항목에 locked_by 가 없다")
	}
	lockedAt, err := pytime.Parse(it["locked_at"])
	if err != nil {
		return nil, err
	}
	expiresAt, err := pytime.Parse(it["expires_at"])
	if err != nil {
		return nil, err
	}
	return &Info{WorkspaceID: id, LockedBy: lockedBy, LockedAt: lockedAt, ExpiresAt: expiresAt,
		RunID: optional(it, "run_id"), Operation: optional(it, "operation")}, nil
}

// acquire 는 조건부 쓰기로 잠근다. 같은 Run 이 이미 쥐고 있으면 그대로 성공이다
// (plan 이 잡은 잠금을 같은 Run 의 apply 가 이어 받는다).
func (s service) acquire(ctx context.Context, workspaceID, userID, runID, operation string) (Response, error) {
	now := s.now().UTC().Truncate(time.Microsecond)
	expires := now.Add(s.ttl)
	ok, err := s.db.putIfAbsent(ctx, item{
		"LockID": workspaceID, "locked_by": userID, "locked_at": pytime.IsoFormat(now),
		"expires_at": pytime.IsoFormat(expires), "run_id": runID, "operation": operation,
	})
	if err != nil {
		return Response{}, err
	}
	if ok {
		return Response{Locked: true, Message: "잠금 획득 성공", LockInfo: &Info{
			WorkspaceID: workspaceID, LockedBy: userID, LockedAt: pytime.Time{Time: now},
			ExpiresAt: pytime.Time{Time: expires}, RunID: &runID, Operation: &operation,
		}}, nil
	}
	existing, found, err := s.db.get(ctx, workspaceID)
	if err != nil {
		return Response{}, err
	}
	if !found {
		return Response{Message: "잠금 획득에 실패했습니다."}, nil
	}
	if held, ok := existing["run_id"]; ok && held == runID {
		if _, err := s.db.updateIfRun(ctx, workspaceID, runID, []pair{{"operation", operation}}); err != nil {
			return Response{}, err
		}
		existing["operation"] = operation
		li, err := info(existing)
		return Response{Locked: true, LockInfo: li, Message: "이 Run 이 이미 잠금을 쥐고 있습니다"}, err
	}
	li, err := info(existing)
	return Response{LockInfo: li, Message: "워크스페이스가 이미 잠겨 있습니다. 잠금 보유자: " + existing["locked_by"]}, err
}

// release 는 runID 를 주면 그 Run 이 잡은 잠금만, 아니면 잠금을 잡은 사용자일 때만 지운다.
func (s service) release(ctx context.Context, workspaceID, userID, runID string) (Response, error) {
	var released bool
	var err error
	if runID != "" {
		released, err = s.db.deleteIfRun(ctx, workspaceID, runID)
	} else {
		released, err = s.db.deleteIfOwner(ctx, workspaceID, userID)
	}
	if err != nil {
		return Response{}, err
	}
	if released {
		return Response{Message: "잠금 해제 성공"}, nil
	}
	existing, found, err := s.db.get(ctx, workspaceID)
	if err != nil || !found {
		return Response{Message: "잠금이 존재하지 않습니다."}, err
	}
	li, err := info(existing)
	return Response{Locked: true, LockInfo: li, Message: "잠금 해제 권한이 없습니다. 잠금 보유자: " + existing["locked_by"]}, err
}

// transfer 는 fromRunID 가 쥔 잠금을 한 번에 toRunID 로 바꾼다 (놓았다 다시 잡으면 그 사이 다른 Run 이 끼어든다).
func (s service) transfer(ctx context.Context, workspaceID, fromRunID, toRunID, userID, operation string) (Response, error) {
	moved, err := s.db.updateIfRun(ctx, workspaceID, fromRunID,
		[]pair{{"run_id", toRunID}, {"locked_by", userID}, {"operation", operation}})
	if err != nil {
		return Response{}, err
	}
	existing, found, err := s.db.get(ctx, workspaceID)
	if err != nil {
		return Response{}, err
	}
	var li *Info
	if found {
		if li, err = info(existing); err != nil {
			return Response{}, err
		}
	}
	if moved && found {
		return Response{Locked: true, LockInfo: li, Message: "잠금을 넘겼습니다"}, nil
	}
	return Response{LockInfo: li, Message: "넘길 잠금이 없습니다 (그 Run 이 쥔 잠금이 아님)"}, nil
}

func (s service) status(ctx context.Context, workspaceID string) (Response, error) {
	existing, found, err := s.db.get(ctx, workspaceID)
	if err != nil || !found {
		return Response{Message: "잠금 상태: 해제됨"}, err
	}
	li, err := info(existing)
	return Response{Locked: true, LockInfo: li, Message: "잠금 상태: 잠김"}, err
}

// forceUnlock 은 소유자 확인 없이 지운다 (관리자).
func (s service) forceUnlock(ctx context.Context, workspaceID string) (Response, error) {
	_, found, err := s.db.get(ctx, workspaceID)
	if err != nil || !found {
		return Response{Message: "잠금이 존재하지 않습니다."}, err
	}
	if err := s.db.delete(ctx, workspaceID); err != nil {
		return Response{}, err
	}
	return Response{Message: "강제 잠금 해제 완료"}, nil
}

// list 는 워크스페이스 잠금만 돌려준다. 같은 테이블을 OpenTofu 상태 잠금도 쓰므로(LockID 가 "버킷/키")
// 워크스페이스 잠금 속성이 없거나 시각이 깨진 항목은 건너뛴다.
func (s service) list(ctx context.Context) ([]Info, error) {
	items, err := s.db.scan(ctx)
	if err != nil {
		return nil, err
	}
	locks := []Info{}
	for _, it := range items {
		if !has(it, "LockID", "locked_by", "locked_at", "expires_at") {
			continue
		}
		if li, err := info(it); err == nil {
			locks = append(locks, *li)
		}
	}
	return locks, nil
}

func has(it item, keys ...string) bool {
	for _, k := range keys {
		if _, ok := it[k]; !ok {
			return false
		}
	}
	return true
}
