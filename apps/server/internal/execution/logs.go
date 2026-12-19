package execution

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// Run 로그 조회·SSE·정리 (Python execution/routes/runs.py).

// activeStatuses 는 SSE 가 실시간으로 따라가는 상태다.
var activeStatuses = map[string]bool{"running": true, "queued": true, "applying": true, "needs_confirmation": true}

func (s *service) record(w http.ResponseWriter, r *http.Request, notFound string) (*runRecord, bool) {
	rec, err := s.store.get(r.Context(), r.PathValue("run_id"))
	if err != nil {
		httpapi.InternalError(w, s.log, err)
		return nil, false
	}
	if rec == nil {
		httpapi.Detail(w, http.StatusNotFound, notFound+r.PathValue("run_id"))
		return nil, false
	}
	return rec, true
}

// displayLog 는 plan JSON 블록을 뗀 로그다 (웹에 JSON 원문을 보이지 않는다). 블록 앞이 비면 그대로.
func displayLog(stdout string) string {
	if text, _ := ExtractPlanJSON(stdout); text != "" {
		return text
	}
	return stdout
}

// logs: 실행 중인 Run 은 런타임의 실시간 로그를, 끝난 Run 은 저장된 출력·오류를 준다.
func (s *service) logs(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.record(w, r, "Run을 찾을 수 없습니다: ")
	if !ok {
		return
	}
	stdout, stderr := rec.Output, rec.ErrorMessage
	if rec.Status == "running" && s.runtime != nil && rec.ContainerID != "" {
		if live, err := s.runtime.GetLogs(r.Context(), rec.ContainerID); err == nil && live != "" {
			stdout = live // 실패하면 저장된 로그로
		}
	}
	display := displayLog(stdout)
	var parts []string
	if display != "" {
		parts = append(parts, display)
	}
	if stderr != "" {
		parts = append(parts, "\n--- 에러 ---\n"+stderr)
	}
	writeJSON(w, http.StatusOK, pyjson.KV("run_id", r.PathValue("run_id"), "logs", strings.Join(parts, "\n"),
		"stdout", display, "stderr", stderr, "status", rec.Status))
}

// cleanup: 취소 때 workspace 서비스가 불러 Run 의 컨테이너·볼륨을 지운다. 실패해도 200 에 이유를 담는다.
func (s *service) cleanup(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.record(w, r, "Run not found: ")
	if !ok {
		return
	}
	runID := r.PathValue("run_id")
	if s.runtime == nil {
		writeJSON(w, http.StatusOK, pyjson.KV("detail", "Executor not available", "run_id", runID))
		return
	}
	step := func(f func(context.Context) error) error {
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		return f(ctx)
	}
	err := func() error {
		if rec.ContainerID != "" {
			if err := step(func(ctx context.Context) error { return s.runtime.Cleanup(ctx, rec.ContainerID) }); err != nil {
				return err
			}
		}
		// 볼륨, 컨테이너 id 를 저장하기 전에 만든 컨테이너까지 run_id 로 지운다
		return step(func(ctx context.Context) error { return s.runtime.CleanupRun(ctx, runID) })
	}()
	if err != nil {
		s.log.Error("Pod 정리 실패", "run_id", runID, "container_id", rec.ContainerID, "error", err.Error())
		reason := err.Error()
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "" // Python: str(TimeoutError()) 는 빈 문자열
		}
		writeJSON(w, http.StatusOK, pyjson.KV("detail", "Cleanup failed: "+reason, "run_id", runID))
		return
	}
	s.log.Info("Pod 정리 완료", "run_id", runID, "container_id", rec.ContainerID)
	writeJSON(w, http.StatusOK, pyjson.KV("detail", "Cleanup completed", "run_id", runID, "container_id", rec.ContainerID))
}

// streamLogs: Run 로그를 SSE 로 보낸다. 실행 중이면 따라가고, 끝났거나 따라가지 못하면 저장된 로그를 한 번에 보낸다.
func (s *service) streamLogs(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.record(w, r, "Run을 찾을 수 없습니다: ")
	if !ok {
		return
	}
	runID, phase, ctx := r.PathValue("run_id"), httpapi.Query(r, "phase"), r.Context()
	h := w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	send := func(event string) bool {
		if _, err := w.Write([]byte(event)); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return ctx.Err() == nil
	}
	sendLines := func(text string) bool {
		for _, line := range pySplitLines(text) {
			if !send("data: " + line + "\n\n") {
				return false
			}
		}
		return true
	}

	if activeStatuses[rec.Status] {
		done, alive := s.followActive(ctx, runID, phase, rec, send, sendLines)
		if done || !alive {
			return
		}
	}
	// 끝났거나 따라가지 못하면: DB 의 최신 로그
	fresh, err := s.store.get(ctx, runID)
	if err != nil {
		s.log.Error("Run 로그를 읽지 못함", "run_id", runID, "error", err.Error())
		return // Python 도 응답을 시작한 뒤라 스트림이 끊긴다
	}
	if fresh == nil {
		fresh = rec
	}
	text := displayLog(fresh.Output)
	if fresh.ErrorMessage != "" {
		text += "\n--- 에러 ---\n" + fresh.ErrorMessage
	}
	if sendLines(text) {
		send("event: done\ndata: stream_end\n\n")
	}
}

// followActive 는 실행 중인 Run 을 따라간다. done 이면 스트림을 끝냈고, 아니면 저장된 로그로 넘어간다 (Python 의 except: pass).
// alive 가 거짓이면 요청이 끊겼다.
func (s *service) followActive(ctx context.Context, runID, phase string, rec *runRecord,
	send func(string) bool, sendLines func(string) bool) (done, alive bool) {
	containerID := rec.ContainerID
	if containerID == "" {
		// Job 을 만들기 전이면 container_id 가 생길 때까지 DB 를 본다 (최대 60초)
		for range 30 {
			if !sleep(ctx, 2*s.pollInterval) {
				return false, false
			}
			fresh, err := s.store.get(ctx, runID)
			if err != nil {
				return false, true
			}
			if fresh != nil && fresh.ContainerID != "" {
				containerID = fresh.ContainerID
				break
			}
			if fresh != nil && !activeStatuses[fresh.Status] {
				break
			}
		}
		if containerID == "" {
			return false, true
		}
	}
	// apply 단계(또는 plan 을 마친 단일 Run)는 실행 엔진이 Redis 에 쌓는 로그를 따라간다
	isApply := phase == "apply" || rec.Operation == "apply" || rec.Operation == "destroy" ||
		(rec.Operation == "plan" && rec.Output != "")
	if isApply {
		return s.followRedis(ctx, runID, phase, send, sendLines)
	}
	if s.runtime == nil {
		return false, true
	}
	streamed, inJSON := false, false
	err := s.runtime.StreamLogs(ctx, containerID, func(line string) bool {
		stripped := pyRstrip(line)
		if strings.Contains(stripped, planJSONStart) {
			inJSON = true
		}
		streamed = true
		if !inJSON && !send("data: "+stripped+"\n\n") {
			return false
		}
		if strings.Contains(stripped, planJSONEnd) {
			inJSON = false
		}
		return true
	})
	if ctx.Err() != nil {
		return false, false
	}
	if err != nil || !streamed {
		return false, true
	}
	return send("event: done\ndata: stream_end\n\n"), true
}

func (s *service) followRedis(ctx context.Context, runID, phase string, send func(string) bool, sendLines func(string) bool) (bool, bool) {
	key := redisLogKeyPrefix + runID
	read := func() string {
		raw, err := s.redis.Get(ctx, key).Result()
		if err != nil {
			return ""
		}
		return strings.ToValidUTF8(raw, "�")
	}
	lastLen := 0 // Python len(str): 글자 수
	if phase == "apply" {
		lastLen = utf8.RuneCountInString(read()) // 이미 쌓인 plan 로그는 건너뛴다
	}
	// tail 은 바뀐 부분을 보낸다: 늘었으면 늘어난 만큼, 줄었으면(새 로그가 시작됐으면) 처음부터
	tail := func(current string) bool {
		n := utf8.RuneCountInString(current)
		switch {
		case n > lastLen:
			text := current[runeOffset(current, lastLen):]
			lastLen = n
			return sendLines(text)
		case n < lastLen && current != "":
			lastLen = n
			return sendLines(current)
		case n < lastLen:
			lastLen = 0
		}
		return true
	}
	for idle := 0; idle < 600; { // 최대 10분 기다린다
		current := read()
		if n := utf8.RuneCountInString(current); n != lastLen {
			idle = 0
		} else {
			idle++
		}
		if !tail(current) {
			return false, false
		}
		fresh, err := s.store.get(ctx, runID)
		if err != nil {
			return false, ctx.Err() == nil
		}
		if fresh != nil && !activeStatuses[fresh.Status] {
			if !tail(read()) { // 마지막 로그
				return false, false
			}
			break
		}
		if !sleep(ctx, s.pollInterval) {
			return false, false
		}
	}
	return send("event: done\ndata: stream_end\n\n"), true
}

func runeOffset(s string, n int) int {
	for i := range s {
		if n == 0 {
			return i
		}
		n--
	}
	return len(s)
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
