package lock

import (
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

type quietLog struct{}

func (quietLog) Error(string, ...any) {}

// 기대 본문은 Python lock 서비스(FastAPI)에 같은 순서로 요청을 보내 뽑은 응답이다. 시각만 고정값으로 바꿨다.
func TestHandlerMatchesPythonResponses(t *testing.T) {
	h := handler(svcWith(newMem()), quietLog{})
	const at = `"locked_at":"2026-10-29T11:28:10.944554Z","expires_at":"2026-10-29T12:28:10.944554Z"`
	steps := []struct {
		method, path, body string
		code               int
		want               string
	}{
		{"GET", "/health", "", 200, `{"status":"ok","service":"lock-manager","services":{}}`},
		{"POST", "/api/v1/locks/ws-1/lock", `{"user_id":"u1","run_id":"r1"}`, 200,
			`{"locked":true,"lock_info":{"workspace_id":"ws-1","locked_by":"u1",` + at + `,"run_id":"r1","operation":"plan"},"message":"잠금 획득 성공"}`},
		{"POST", "/api/v1/locks/ws-1/lock", `{"user_id":"u2","run_id":"r2","operation":"apply"}`, 409,
			`{"detail":{"locked":false,"lock_info":{"workspace_id":"ws-1","locked_by":"u1",` + at + `,"run_id":"r1","operation":"plan"},"message":"워크스페이스가 이미 잠겨 있습니다. 잠금 보유자: u1"}}`},
		{"POST", "/api/v1/locks/ws-1/lock", `{"user_id":"u1","run_id":"r1","operation":"apply"}`, 200,
			`{"locked":true,"lock_info":{"workspace_id":"ws-1","locked_by":"u1",` + at + `,"run_id":"r1","operation":"apply"},"message":"이 Run 이 이미 잠금을 쥐고 있습니다"}`},
		{"GET", "/api/v1/locks/ws-1", "", 200,
			`{"locked":true,"lock_info":{"workspace_id":"ws-1","locked_by":"u1",` + at + `,"run_id":"r1","operation":"apply"},"message":"잠금 상태: 잠김"}`},
		{"GET", "/api/v1/locks", "", 200,
			`[{"workspace_id":"ws-1","locked_by":"u1",` + at + `,"run_id":"r1","operation":"apply"}]`},
		{"DELETE", "/api/v1/locks/ws-1/lock?run_id=r2", "", 403,
			`{"detail":{"locked":true,"lock_info":{"workspace_id":"ws-1","locked_by":"u1",` + at + `,"run_id":"r1","operation":"apply"},"message":"잠금 해제 권한이 없습니다. 잠금 보유자: u1"}}`},
		{"DELETE", "/api/v1/locks/ws-1/lock", "", 400, `{"detail":"run_id 또는 user_id 가 필요합니다."}`},
		{"POST", "/api/v1/locks/ws-1/lock/transfer", `{"from_run_id":"x","to_run_id":"y"}`, 409,
			`{"detail":{"locked":false,"lock_info":{"workspace_id":"ws-1","locked_by":"u1",` + at + `,"run_id":"r1","operation":"apply"},"message":"넘길 잠금이 없습니다 (그 Run 이 쥔 잠금이 아님)"}}`},
		{"POST", "/api/v1/locks/ws-1/lock/transfer", `{"from_run_id":"r1","to_run_id":"r3","user_id":"u3"}`, 200,
			`{"locked":true,"lock_info":{"workspace_id":"ws-1","locked_by":"u3",` + at + `,"run_id":"r3","operation":"apply"},"message":"잠금을 넘겼습니다"}`},
		{"DELETE", "/api/v1/locks/ws-1/lock?user_id=u3", "", 200, `{"locked":false,"lock_info":null,"message":"잠금 해제 성공"}`},
		{"GET", "/api/v1/locks/ws-1", "", 200, `{"locked":false,"lock_info":null,"message":"잠금 상태: 해제됨"}`},
		{"DELETE", "/api/v1/locks/ws-9/lock?run_id=r1", "", 200, `{"locked":false,"lock_info":null,"message":"잠금이 존재하지 않습니다."}`},
		{"POST", "/api/v1/locks/ws-9/force-unlock", "", 200, `{"locked":false,"lock_info":null,"message":"잠금이 존재하지 않습니다."}`},
		{"POST", "/api/v1/locks/ws-1/lock", `{"run_id":"r1"}`, 422,
			`{"detail":[{"type":"missing","loc":["body","user_id"],"msg":"Field required","input":{"run_id":"r1"}}]}`},
		{"GET", "/api/v1/nope", "", 404, `{"detail":"Not Found"}`},
		{"PUT", "/api/v1/locks/ws-1/lock", "", 405, `{"detail":"Method Not Allowed"}`},
	}
	for _, s := range steps {
		r := httptest.NewRequest(s.method, s.path, strings.NewReader(s.body))
		if s.body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != s.code || !sameJSON(t, w.Body.String(), s.want) {
			t.Errorf("%s %s: %d %s\n원함 %d %s", s.method, s.path, w.Code, w.Body, s.code, s.want)
		}
	}
}

func TestHandlerStoreErrorIs500(t *testing.T) {
	db := newMem()
	db.failGet = errorString("throttled")
	w := httptest.NewRecorder()
	handler(svcWith(db), quietLog{}).ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/locks/ws-1", nil))
	if w.Code != 500 || w.Body.String() != "Internal Server Error" {
		t.Errorf("%d %q", w.Code, w.Body)
	}
}

type errorString string

func (e errorString) Error() string { return string(e) }

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal([]byte(a), &x); err != nil {
		t.Fatalf("%s: %v", a, err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	return reflect.DeepEqual(x, y)
}
