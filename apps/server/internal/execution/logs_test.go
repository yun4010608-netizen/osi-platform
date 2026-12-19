package execution

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

type fakeStore struct {
	mu   sync.Mutex
	runs map[string]*runRecord
	err  error
	gets int // get 을 부른 횟수 (스트림이 어디까지 왔는지 시험이 본다)
}

func (f *fakeStore) getCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.gets
}

func (f *fakeStore) get(_ context.Context, id string) (*runRecord, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.gets++
	if f.err != nil {
		return nil, f.err
	}
	if r, ok := f.runs[id]; ok {
		c := *r
		return &c, nil
	}
	return nil, nil
}

func (f *fakeStore) setContainerID(_ context.Context, id, container string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.runs[id].ContainerID = container
	return nil
}

func (f *fakeStore) update(id string, change func(*runRecord)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f.runs[id])
}

type fakeRuntime struct {
	lines   []string
	logs    string
	err     error
	cleaned []string
}

func (f *fakeRuntime) GetLogs(context.Context, string) (string, error)         { return f.logs, f.err }
func (f *fakeRuntime) Create(context.Context, ContainerConfig) (string, error) { return "", f.err }
func (f *fakeRuntime) WaitForCompletion(context.Context, string, any) (WaitResult, error) {
	return WaitResult{}, f.err
}
func (f *fakeRuntime) CollectLogs(context.Context, string) (string, string) { return f.logs, "" }
func (f *fakeRuntime) ExecCommand(context.Context, string, []string, time.Duration, func(string), map[string]string) (WaitResult, error) {
	return WaitResult{}, f.err
}
func (f *fakeRuntime) StreamLogs(_ context.Context, _ string, line func(string) bool) error {
	for _, l := range f.lines {
		if !line(l) {
			return nil
		}
	}
	return f.err
}
func (f *fakeRuntime) Cleanup(_ context.Context, id string) error {
	f.cleaned = append(f.cleaned, "container:"+id)
	return f.err
}
func (f *fakeRuntime) CleanupRun(_ context.Context, id string) error {
	f.cleaned = append(f.cleaned, "run:"+id)
	return f.err
}

const planOutput = "plan log\nPlan: 1 to add, 0 to change, 0 to destroy.\n___PLAN_JSON_START___\n{\"resource_changes\": []}\n___PLAN_JSON_END___\n"

func newTestService(t *testing.T) (*service, *fakeStore, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	store := &fakeStore{runs: map[string]*runRecord{
		"run_done":   {Status: "completed", Operation: "plan", Output: planOutput, ErrorMessage: ""},
		"run_failed": {Status: "failed", Operation: "apply", Output: "out x", ErrorMessage: "boom"},
		"run_json":   {Status: "completed", Operation: "plan", Output: "___PLAN_JSON_START___{}___PLAN_JSON_END___"},
	}}
	s := &service{store: store, redis: rdb, log: slog.New(slog.NewTextHandler(io.Discard, nil)), pollInterval: 5 * time.Millisecond,
		policy: &policyEngine{opa: "/nonexistent/opa", timeout: time.Second, maxOutput: 10}}
	return s, store, mr
}

func request(t *testing.T, s *service, method, path, body string) (int, string, http.Header) {
	t.Helper()
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(method, path, nil)
	} else {
		r = httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	s.routes().ServeHTTP(w, r)
	return w.Code, w.Body.String(), w.Header()
}

func TestLogs(t *testing.T) {
	s, store, _ := newTestService(t)
	for _, c := range []struct {
		path string
		code int
		body string
	}{
		{"/api/v1/runs/run_done/logs", 200,
			`{"run_id":"run_done","logs":"plan log\nPlan: 1 to add, 0 to change, 0 to destroy.","stdout":"plan log\nPlan: 1 to add, 0 to change, 0 to destroy.","stderr":"","status":"completed"}`},
		{"/api/v1/runs/run_failed/logs", 200,
			"{\"run_id\":\"run_failed\",\"logs\":\"out x\\n\\n--- 에러 ---\\nboom\",\"stdout\":\"out x\",\"stderr\":\"boom\",\"status\":\"failed\"}"},
		{"/api/v1/runs/run_json/logs", 200, // 블록 앞이 비면 그대로
			`{"run_id":"run_json","logs":"___PLAN_JSON_START___{}___PLAN_JSON_END___","stdout":"___PLAN_JSON_START___{}___PLAN_JSON_END___","stderr":"","status":"completed"}`},
		{"/api/v1/runs/nope/logs", 404, `{"detail":"Run을 찾을 수 없습니다: nope"}`},
	} {
		if code, body, _ := request(t, s, "GET", c.path, ""); code != c.code || body != c.body {
			t.Errorf("%s: %d %s\n원함 %s", c.path, code, body, c.body)
		}
	}

	store.runs["run_live"] = &runRecord{Status: "running", Operation: "plan", Output: "saved", ContainerID: "c1"}
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_live/logs", ""); !strings.Contains(body, `"stdout":"saved"`) {
		t.Errorf("런타임 없음: %s", body)
	}
	s.runtime = &fakeRuntime{logs: "live"}
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_live/logs", ""); !strings.Contains(body, `"stdout":"live"`) {
		t.Errorf("실시간: %s", body)
	}
	s.runtime = &fakeRuntime{err: errors.New("gone")}
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_live/logs", ""); !strings.Contains(body, `"stdout":"saved"`) {
		t.Errorf("실시간 실패: %s", body)
	}
	store.err = errors.New("db down")
	if code, body, _ := request(t, s, "GET", "/api/v1/runs/run_done/logs", ""); code != 500 || body != "Internal Server Error" {
		t.Errorf("DB 오류: %d %s", code, body)
	}
}

func TestStreamFinishedRun(t *testing.T) {
	s, _, _ := newTestService(t)
	code, body, h := request(t, s, "GET", "/api/v1/runs/run_failed/logs/stream", "")
	want := "data: out\n\ndata: x\n\ndata: --- 에러 ---\n\ndata: boom\n\nevent: done\ndata: stream_end\n\n"
	if code != 200 || body != want || h.Get("Content-Type") != "text/event-stream; charset=utf-8" || h.Get("X-Accel-Buffering") != "no" {
		t.Errorf("%d %q %v", code, body, h)
	}
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_done/logs/stream", ""); body !=
		"data: plan log\n\ndata: Plan: 1 to add, 0 to change, 0 to destroy.\n\nevent: done\ndata: stream_end\n\n" {
		t.Errorf("%q", body)
	}
	if code, body, _ := request(t, s, "GET", "/api/v1/runs/nope/logs/stream", ""); code != 404 || body != `{"detail":"Run을 찾을 수 없습니다: nope"}` {
		t.Errorf("%d %s", code, body)
	}
}

func TestStreamApplyFollowsRedis(t *testing.T) {
	s, store, mr := newTestService(t)
	store.runs["run_apply"] = &runRecord{Status: "applying", Operation: "plan", Output: planOutput, ContainerID: "c1"}
	mr.Set("run_logs:run_apply", "plan line\n")
	before := store.getCount()
	go func() {
		// 스트림이 이미 쌓인 plan 로그 길이를 읽은 뒤에 apply 로그를 쓴다: Run 조회(1) → Redis 읽기 → 반복의 첫 Run 조회(2).
		// 30ms 안에 접속한다고 두었더니 VM 부하가 높을 때 접속이 늦어 apply 1 이 건너뛸 부분으로 읽혔다 (main CI 143, T-19).
		for deadline := time.Now().Add(5 * time.Second); store.getCount() < before+2 && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
		}
		mr.Set("run_logs:run_apply", "plan line\napply 1\n")
		time.Sleep(30 * time.Millisecond)
		mr.Set("run_logs:run_apply", "plan line\napply 1\n한글 2\n")
		mr.Set("run_logs:run_apply", "plan line\napply 1\n한글 2\nApply complete!\n")
		store.update("run_apply", func(r *runRecord) { r.Status = "completed" })
	}()
	_, body, _ := request(t, s, "GET", "/api/v1/runs/run_apply/logs/stream?phase=apply", "")
	if body != "data: apply 1\n\ndata: 한글 2\n\ndata: Apply complete!\n\nevent: done\ndata: stream_end\n\n" {
		t.Errorf("%q", body)
	}
	if strings.Contains(body, "plan line") {
		t.Errorf("phase=apply 인데 plan 로그를 보냈다: %q", body)
	}

	// 로그가 줄면(새 단계가 처음부터 쌓이면) 처음부터 보낸다
	store.runs["run_restart"] = &runRecord{Status: "applying", Operation: "apply", ContainerID: "c1"}
	mr.Set("run_logs:run_restart", "old 1\nold 2\n")
	go func() {
		time.Sleep(30 * time.Millisecond)
		mr.Set("run_logs:run_restart", "new\n")
		time.Sleep(30 * time.Millisecond)
		store.update("run_restart", func(r *runRecord) { r.Status = "failed" })
	}()
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_restart/logs/stream", ""); body !=
		"data: old 1\n\ndata: old 2\n\ndata: new\n\nevent: done\ndata: stream_end\n\n" {
		t.Errorf("%q", body)
	}
}

func TestStreamPlanFromRuntimeHidesPlanJSON(t *testing.T) {
	s, store, _ := newTestService(t)
	// plan 을 아직 마치지 않은 plan Run (출력이 있으면 apply 단계로 보고 Redis 를 따라간다)
	store.runs["run_plan"] = &runRecord{Status: "running", Operation: "plan", ErrorMessage: "e"}
	go func() {
		time.Sleep(20 * time.Millisecond)
		store.update("run_plan", func(r *runRecord) { r.ContainerID = "c1" })
	}()
	s.runtime = &fakeRuntime{lines: []string{"init  \n", "___PLAN_JSON_START___", "{}", "___PLAN_JSON_END___", "after"}}
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_plan/logs/stream", ""); body !=
		"data: init\n\ndata: after\n\nevent: done\ndata: stream_end\n\n" {
		t.Errorf("%q", body)
	}
	// 런타임이 아무것도 못 주면 저장된 로그로
	s.runtime = &fakeRuntime{}
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_plan/logs/stream", ""); body != "data: \n\ndata: --- 에러 ---\n\ndata: e\n\nevent: done\ndata: stream_end\n\n" {
		t.Errorf("%q", body)
	}
	// 런타임이 없으면 (7a) 저장된 로그로
	s.runtime = nil
	if _, body, _ := request(t, s, "GET", "/api/v1/runs/run_plan/logs/stream", ""); body != "data: \n\ndata: --- 에러 ---\n\ndata: e\n\nevent: done\ndata: stream_end\n\n" {
		t.Errorf("%q", body)
	}
}

func TestCleanup(t *testing.T) {
	s, store, _ := newTestService(t)
	store.runs["run_c"] = &runRecord{Status: "cancelled", ContainerID: "c9"}
	for _, c := range []struct {
		runtime *fakeRuntime
		path    string
		code    int
		body    string
	}{
		{nil, "/api/v1/runs/run_c/cleanup", 200, `{"detail":"Executor not available","run_id":"run_c"}`},
		{&fakeRuntime{}, "/api/v1/runs/run_c/cleanup", 200, `{"detail":"Cleanup completed","run_id":"run_c","container_id":"c9"}`},
		{&fakeRuntime{err: errors.New("no such container")}, "/api/v1/runs/run_c/cleanup", 200, `{"detail":"Cleanup failed: no such container","run_id":"run_c"}`},
		{&fakeRuntime{}, "/api/v1/runs/nope/cleanup", 404, `{"detail":"Run not found: nope"}`},
	} {
		s.runtime = nil
		if c.runtime != nil {
			s.runtime = c.runtime
		}
		if code, body, _ := request(t, s, "POST", c.path, ""); code != c.code || body != c.body {
			t.Errorf("%s: %d %s", c.path, code, body)
		}
	}
	rt := &fakeRuntime{}
	s.runtime = rt
	request(t, s, "POST", "/api/v1/runs/run_c/cleanup", "")
	if strings.Join(rt.cleaned, ",") != "container:c9,run:run_c" {
		t.Errorf("%v", rt.cleaned)
	}
}

func TestHealthAndPolicyValidate(t *testing.T) {
	s, _, mr := newTestService(t)
	if code, body, _ := request(t, s, "GET", "/health", ""); code != 503 || body != `{"status":"error","problems":["run worker not started"]}` {
		t.Errorf("%d %s", code, body)
	}
	s.worker = &worker{}
	if code, body, _ := request(t, s, "GET", "/health", ""); code != 200 || body != `{"status":"ok","service":"execution-engine"}` {
		t.Errorf("%d %s", code, body)
	}
	mr.Close()
	if code, body, _ := request(t, s, "GET", "/health", ""); code != 503 || body != `{"status":"error","problems":["redis unreachable"]}` {
		t.Errorf("%d %s", code, body)
	}

	if code, body, _ := request(t, s, "POST", "/internal/policy/validate", `{}`); code != 422 ||
		body != `{"detail":[{"type":"missing","loc":["body","rego"],"msg":"Field required","input":{}}]}` {
		t.Errorf("%d %s", code, body)
	}
	if code, body, _ := request(t, s, "POST", "/internal/policy/validate", `{"rego":"package other"}`); code != 200 ||
		body != `{"valid":false,"error":"정책 패키지는 반드시 `+"`package osi.policy`"+` 여야 합니다 (위반 규칙 deny 는 data.osi.policy.deny 로 평가됩니다)."}` {
		t.Errorf("%d %s", code, body)
	}
	_, e := newFakeOpa(t)
	s.policy = e
	if code, body, _ := request(t, s, "POST", "/internal/policy/validate", `{"rego":"package osi.policy\n"}`); code != 200 || body != `{"valid":true,"error":null}` {
		t.Errorf("%d %s", code, body)
	}
}
