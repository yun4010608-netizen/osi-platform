//go:build integration

package itest

import (
	"context"
	"database/sql"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
)

// execution 서비스 (parity/test_execution.py 를 옮긴 것). 서비스는 닿지 않는 Docker 주소로 떠 있어 런타임 호출이 실패하고
// (실행 중 Run 의 컨테이너 로그 → 저장된 로그로), 정책 검증은 실제 opa 를 돌린다. 정리(cleanup)의 실패 문구는 보지 않는다 (Go 단위 테스트).

const execPlan = "Initializing...\nPlan: 1 to add, 0 to change, 0 to destroy.\n" +
	"___PLAN_JSON_START___\n{\"resource_changes\": []}\n___PLAN_JSON_END___\n"

func execScenario(t *testing.T, execURL, rdURL string, db *sql.DB, tag string) []any {
	rid := func(name string) string { return "run_" + name + "_" + tag }
	t.Cleanup(func() { // 이 실행이 넣은 Run 만 지운다
		if _, err := db.Exec("DELETE FROM runs WHERE id LIKE ?", "run\\_%\\_"+tag); err != nil {
			t.Logf("Run 정리 실패: %v", err)
		}
	})
	execInsert(t, db, rid("plan"), "completed", "plan", execPlan, nil, nil)
	execInsert(t, db, rid("failed"), "failed", "apply", "out\u2028line\r\nnext" /* U+2028 (줄 구분자): Python 의 splitlines 가 줄로 나눈다 */, "boom\n두 번째", nil)
	execInsert(t, db, rid("marker"), "completed", "plan", `___PLAN_JSON_START___{"a": 1}___PLAN_JSON_END___`, nil, nil)
	execInsert(t, db, rid("nulls"), "cancelled", "plan", nil, nil, nil)
	execInsert(t, db, rid("running"), "running", "plan", "", "saved error", "container-1")
	var out []any
	call := func(rq request) {
		out = append(out, []any{rq.Method, strings.ReplaceAll(rq.Path, tag, "<tag>"), execResponse(do(t, execURL, rq), tag)})
	}
	get := func(path string) request { return request{Method: "GET", Path: path} }

	call(get("/health")) // 워커가 돌고 Redis 에 닿으면 200
	for _, name := range []string{"plan", "failed", "marker", "nulls", "running"} {
		call(get("/api/v1/runs/" + rid(name) + "/logs"))
		call(get("/api/v1/runs/" + rid(name) + "/logs/stream"))
	}
	call(get("/api/v1/runs/run_nope/logs"))
	call(get("/api/v1/runs/run_nope/logs/stream"))
	call(request{Method: "POST", Path: "/api/v1/runs/run_nope/cleanup"})
	call(get("/api/v1/runs/x/nope"))
	call(request{Method: "DELETE", Path: "/api/v1/runs/" + rid("plan") + "/logs"})

	// apply 단계: 실행 엔진이 Redis 에 쌓는 로그를 따라가다 Run 이 끝나면 닫는다
	applyID := rid("apply")
	execInsert(t, db, applyID, "applying", "plan", execPlan, nil, "container-2")
	opt, err := redis.ParseURL(rdURL)
	if err != nil {
		t.Fatal(err)
	}
	rd := redis.NewClient(opt)
	defer rd.Close()
	ctx := context.Background()
	key := "run_logs:" + applyID
	if err := rd.Set(ctx, key, "plan line\n", 10*time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	progress := make(chan error, 1)
	go func() {
		time.Sleep(1500 * time.Millisecond)
		if err := rd.Set(ctx, key, "plan line\napply 1\n한글 2\n", 10*time.Minute).Err(); err != nil {
			progress <- err
			return
		}
		time.Sleep(1500 * time.Millisecond)
		if err := rd.Set(ctx, key, "plan line\napply 1\n한글 2\nApply complete!\n", 10*time.Minute).Err(); err != nil {
			progress <- err
			return
		}
		progress <- execSetStatus(db, applyID, "completed")
	}()
	call(request{Method: "GET", Path: "/api/v1/runs/" + applyID + "/logs/stream", Params: url.Values{"phase": {"apply"}}})
	if err := <-progress; err != nil {
		t.Fatal(err)
	}
	rd.Del(ctx, key)

	// 컨테이너가 아직 없는 대기 Run: 2초마다 DB 를 보다 끝나면 저장된 로그
	queuedID := rid("queued")
	execInsert(t, db, queuedID, "queued", "plan", nil, "never started", nil)
	cancelled := make(chan error, 1)
	time.AfterFunc(time.Second, func() { cancelled <- execSetStatus(db, queuedID, "cancelled") })
	call(get("/api/v1/runs/" + queuedID + "/logs/stream"))
	if err := <-cancelled; err != nil {
		t.Fatal(err)
	}

	regoOK := "package osi.policy\n\nimport rego.v1\n\ndeny contains \"x\" if input.x == 1\n"
	for _, body := range []map[string]any{
		{"rego": regoOK},
		{"rego": "package osi.policy\n\ndeny[msg] { msg := \"v0\" }\n"},
		{"rego": "package other\n"},
		{"rego": "package osi.policyx\n"},
		{"rego": " \n\t"},
		{"rego": "package osi.policy\n\ndeny contains x if {\n"},
		{"rego": "package osi.policy\n\nx := http.send({\"method\": \"get\", \"url\": \"http://127.0.0.1:8006/health\"})\n"},
		{"rego": "package osi.policy\n\nx := opa.runtime()\n"},
		{"rego": 5},
		{},
	} {
		call(jsonReq("POST", "/internal/policy/validate", body))
	}
	call(request{Method: "POST", Path: "/internal/policy/validate", Content: "{bad", Headers: map[string]string{"content-type": "application/json"}})
	call(request{Method: "POST", Path: "/internal/policy/validate", Content: `{"rego": "package osi.policy"}`,
		Headers: map[string]string{"content-type": "text/plain"}})
	call(get("/internal/policy/validate"))
	return out
}

// 같은 요청에 Python 판과 같은 상태 코드·헤더·본문이다 (저장된 로그·SSE·정책 검증·요청 오류).
func TestExecutionScenario(t *testing.T) {
	golden(t, "execution/scenario", execScenario(t, base(t, "execution"), base(t, "redis"), mysqlDB(t), randHex(8)))
}
