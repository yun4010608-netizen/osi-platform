package execution

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"
)

// 실제 MySQL·Valkey·RabbitMQ 로 워커·완료 처리를 본다 (컨테이너·서비스는 가짜). 실행할 때마다 따로 DB 를 만들고
// (runs 는 FK 없이 LIKE 로), Redis 는 OSI_TEST_REDIS 의 DB 를 비우고, run_queue 를 비운다 — 실서비스와 무관한 시험용 서버에만 쓴다.
//
//	OSI_TEST_MYSQL=root:password@tcp(127.0.0.1:13306)/ OSI_TEST_REDIS=redis://127.0.0.1:16379/5 \
//	OSI_TEST_AMQP=amqp://parity:parity@127.0.0.1:15673/ go test -run Worker ./internal/execution
type workerEnv struct {
	t        *testing.T
	db       *sql.DB
	rdb      *redis.Client
	w        *worker
	services *fakeServices
	rt       *planRuntime
	pub      *amqp.Channel
}

func newWorkerEnv(t *testing.T) *workerEnv {
	dsn, redisURL, amqpURL := os.Getenv("OSI_TEST_MYSQL"), os.Getenv("OSI_TEST_REDIS"), os.Getenv("OSI_TEST_AMQP")
	if dsn == "" || redisURL == "" || amqpURL == "" {
		t.Skip("OSI_TEST_MYSQL·OSI_TEST_REDIS·OSI_TEST_AMQP 가 없다")
	}
	name := fmt.Sprintf("osi_gotest_%d", time.Now().UnixNano()%1_000_000_000)
	root, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE DATABASE " + name, "CREATE TABLE " + name + ".runs LIKE osi_platform.runs",
		"CREATE TABLE " + name + ".organizations LIKE osi_platform.organizations"} {
		if _, err := root.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	t.Cleanup(func() { root.Exec("DROP DATABASE " + name); root.Close() })
	cfg, _ := mysql.ParseDSN(dsn)
	cfg.DBName, cfg.ParseTime, cfg.Loc = name, true, time.UTC
	db, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	opt, _ := redis.ParseURL(redisURL)
	rdb := redis.NewClient(opt)
	rdb.FlushDB(context.Background())
	t.Cleanup(func() { rdb.FlushDB(context.Background()); rdb.Close() })

	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	pub, _ := conn.Channel()
	if err := declare(pub); err != nil {
		t.Fatal(err)
	}
	pub.QueuePurge(runQueueName, false)
	pub.QueuePurge(runRetryQueue, false)

	x, services, rt, _, _, _ := newTestExecutor(t)
	x.redis, x.store = rdb, sqlStore{db}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	_, e := newFakeOpa(t)
	w := &worker{store: sqlStore{db}, redis: rdb, exec: x, log: log, instanceID: "go-test-instance", maxConcurrent: 10,
		lockURL: x.lockManagerURL, http: &http.Client{}}
	w.completion = &completion{store: sqlStore{db}, redis: rdb, exec: x, worker: w, policy: e, http: &http.Client{}, log: log}
	w.queue = &runQueue{url: amqpURL, log: log, redis: rdb, handle: w.handle}
	w.queue.start()
	t.Cleanup(func() { w.queue.close(); w.inflight.Wait() })
	<-w.queue.ready
	return &workerEnv{t: t, db: db, rdb: rdb, w: w, services: services, rt: rt, pub: pub}
}

// submit 은 Run 을 만드는 쪽(workspace)처럼 행·메타데이터를 먼저 쓰고 큐에 넣는다.
func (e *workerEnv) submit(id, status, operation, planRunID, extra string) {
	_, err := e.db.Exec("INSERT INTO runs (id, workspace_id, operation, status, triggered_by, is_speculative, user_id, organization_id, "+
		"project_id, queue_position, priority, plan_ai_summary_status, policy_status, created_by, auto_apply, plan_run_id, created_at) "+
		"VALUES (?, 'ws1', ?, ?, 'api', 0, 'u1', 'org_ws', 'proj_ws', 0, 0, 'none', 'none', 'u1', 'false', ?, UTC_TIMESTAMP())", id, operation, status, planRunID)
	if err != nil {
		e.t.Fatal(err)
	}
	if extra != "" {
		if _, err := e.db.Exec("UPDATE runs SET "+extra+" WHERE id = ?", id); err != nil {
			e.t.Fatal(err)
		}
	}
	registerRunMeta(context.Background(), e.rdb, id, runMeta{WorkspaceID: "ws1", Operation: operation, OrganizationID: "org_ws",
		ProjectID: "proj_ws", UserID: "u1", PlanRunID: planRunID})
	e.publish(id)
}

func (e *workerEnv) publish(id string) {
	body := `{"run_id": "` + id + `", "workspace_id": "ws1", "priority": 0, "queued_at": "2026-12-04T00:00:00+00:00"}`
	if err := e.pub.Publish(runExchange, "run", false, false, amqp.Publishing{Body: []byte(body), DeliveryMode: amqp.Persistent}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *workerEnv) row(id string) map[string]string {
	cols := []string{"status", "output", "plan_output", "apply_output", "error_message", "container_id", "resources_to_add",
		"policy_status", "plan_finished_at", "started_at", "completed_at", "operation", "plan_run_id"}
	vals := make([]sql.NullString, len(cols))
	ptrs := make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := e.db.QueryRow("SELECT "+strings.Join(cols, ", ")+" FROM runs WHERE id = ?", id).Scan(ptrs...); err != nil {
		e.t.Fatal(id, err)
	}
	out := map[string]string{}
	for i, c := range cols {
		if vals[i].Valid {
			out[c] = vals[i].String
		} else {
			out[c] = "<null>"
		}
	}
	return out
}

// waitStatus 는 Run 이 want 가 되고 워커가 그 Run 을 끝낼(활성 목록에서 지울) 때까지 기다린다.
func (e *workerEnv) waitStatus(id, want string) map[string]string {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		r := e.row(id)
		active, _ := e.rdb.HExists(context.Background(), keyActive, id).Result()
		if r["status"] == want && !active && e.w.running.Load() == 0 {
			return r
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("%s: %v (원함 %s)", id, e.row(id), want)
	return nil
}

func TestWorkerPlanAwaitsApprovalThenSingleRunApply(t *testing.T) {
	e := newWorkerEnv(t)
	e.rt.lines = append(e.rt.lines[:2], `{"resource_changes":[{"address":"a.b","type":"a","name":"b","change":{"actions":["create"],"after":{"pw":"hunter2"},"after_sensitive":{"pw":true}}}],"variables":{"v":{"value":"secret"}}}`+"\n", "___PLAN_JSON_END___\n")
	e.submit("run_p1", "queued", "plan", "", "")
	r := e.waitStatus("run_p1", "needs_confirmation")
	if r["container_id"] != "ctr-1" || r["resources_to_add"] != "1" || r["plan_finished_at"] == "<null>" || r["started_at"] == "<null>" {
		t.Errorf("%v", r)
	}
	for _, col := range []string{"output", "plan_output"} {
		if strings.Contains(r[col], "hunter2") || strings.Contains(r[col], "secret") || !strings.Contains(r[col], sensitiveValue) {
			t.Errorf("%s 에 민감 값: %s", col, r[col])
		}
	}
	if pending, _ := e.rdb.HGet(context.Background(), keyPendingWS, "ws1").Result(); pending != "run_p1" {
		t.Errorf("승인 대기 표시 %q", pending)
	}
	if n, _ := e.rdb.Exists(context.Background(), metaKey("run_p1")).Result(); n != 0 {
		t.Error("완료 처리가 run_meta 를 지우지 않았다")
	}
	if len(e.rt.cleaned) != 0 || e.services.called("DELETE /api/v1/locks/ws1/lock") != 0 {
		t.Error("승인 대기 plan 의 컨테이너·잠금을 풀었다")
	}
	// 같은 메시지가 다시 와도 (메타데이터가 없어) 다시 돌지 않는다
	e.publish("run_p1")
	time.Sleep(500 * time.Millisecond)
	if len(e.rt.created) != 1 {
		t.Fatalf("중복 메시지로 다시 돌았다: %d", len(e.rt.created))
	}

	// 승인: workspace 서비스는 같은 run_id 로 plan_run_id=run_id, 상태 applying 으로 넣는다
	e.rt.execOut = "Apply complete! Resources: 1 added.\n"
	e.db.Exec("UPDATE runs SET status = 'applying' WHERE id = 'run_p1'")
	registerRunMeta(context.Background(), e.rdb, "run_p1", runMeta{WorkspaceID: "ws1", Operation: "apply", UserID: "u1", PlanRunID: "run_p1"})
	e.publish("run_p1")
	r = e.waitStatus("run_p1", "completed")
	if !strings.Contains(r["apply_output"], "Apply complete!") || r["completed_at"] == "<null>" {
		t.Errorf("%v", r)
	}
	if strings.Join(e.rt.cleaned, ",") != "ctr-1" || e.services.called("DELETE /api/v1/locks/ws1/lock") != 1 {
		t.Errorf("apply 뒤 정리 %v", e.rt.cleaned)
	}
	if !strings.Contains(e.services.bodies["PATCH /api/v1/runs/run_p1/status"], `"apply_output"`) {
		t.Errorf("workspace 동기화 %s", e.services.bodies["PATCH /api/v1/runs/run_p1/status"])
	}
}

func TestWorkerSkipsCancelledAndWaitsForLock(t *testing.T) {
	e := newWorkerEnv(t)
	e.rdb.Set(context.Background(), "run_cancelled:run_c", "1", time.Hour)
	e.submit("run_c", "cancelled", "plan", "", "")
	time.Sleep(500 * time.Millisecond)
	if len(e.rt.created) != 0 || e.row("run_c")["status"] != "cancelled" {
		t.Fatal("취소한 Run 을 돌렸다")
	}

	// 다른 Run 이 잠금을 쥐면 재시도 큐에서 기다렸다가, 풀리면 돈다
	e.services.set("GET /api/v1/locks/ws1", 200, `{"locked":true,"lock_info":{"run_id":"run_other"}}`)
	e.rt.lines = []string{"No changes. Your infrastructure matches the configuration.\n", "___PLAN_JSON_START___\n", `{"resource_changes":[]}` + "\n", "___PLAN_JSON_END___\n"}
	e.submit("run_w", "queued", "plan", "", "")
	time.Sleep(2 * time.Second)
	if e.row("run_w")["status"] != "queued" {
		t.Fatal("잠긴 워크스페이스의 Run 이 돌았다")
	}
	e.services.set("GET /api/v1/locks/ws1", 200, `{"locked":false}`)
	r := e.waitStatus("run_w", "completed")
	if r["output"] == "" || len(e.rt.cleaned) != 1 {
		t.Errorf("%v %v", r, e.rt.cleaned)
	}
}

func TestWorkerFailureAndRefusals(t *testing.T) {
	e := newWorkerEnv(t)
	e.services.set("POST /api/v1/locks/ws1/lock", 409, `{"detail":"busy"}`)
	e.submit("run_f", "queued", "plan", "", "")
	r := e.waitStatus("run_f", "failed")
	if r["error_message"] != "실행 오류 (step=lock_acquire): 워크스페이스 잠금 실패 (이미 잠금 상태): busy" {
		t.Errorf("%q", r["error_message"])
	}
	if b := e.services.bodies["PATCH /api/v1/runs/run_f/status"]; !strings.Contains(b, `"status":"failed"`) || !strings.Contains(b, `"plan_output"`) {
		t.Errorf("plan 실패 동기화 %s", b)
	}
	// 승인한 Plan 없이 apply 하지 않는다 / 보존된 Plan 컨테이너가 없으면 적용하지 않는다
	e.submit("run_a", "queued", "apply", "", "")
	if r := e.waitStatus("run_a", "failed"); r["error_message"] != "승인한 Plan 없이 Apply 를 실행하지 않습니다. Plan 을 실행한 뒤 승인하세요." {
		t.Errorf("%q", r["error_message"])
	}
	e.submit("run_lost", "applying", "apply", "run_lost", "")
	if r := e.waitStatus("run_lost", "failed"); r["error_message"] != "보존된 Plan Pod 가 없어 승인한 Plan 그대로 적용할 수 없습니다. Plan 을 다시 실행하세요." {
		t.Errorf("%q", r["error_message"])
	}
	if len(e.rt.created) != 0 && len(e.rt.execs) != 0 {
		t.Error("거부한 Run 을 돌렸다")
	}
}

func TestWorkerAutoApply(t *testing.T) {
	e := newWorkerEnv(t)
	e.services.set("GET /api/v1/workspaces/ws1", 200, `{"organization_id":"org_ws","project_id":"proj_ws","name":"w1","organization_name":"acme",`+
		`"opentofu_version":"1.13.1","auto_apply_mode":"all","approval_required":false}`)
	e.rt.execOut = "Apply complete!\n"
	e.submit("run_auto", "queued", "plan", "", "")
	e.waitStatus("run_auto", "completed")
	var applyID string
	if err := e.db.QueryRow("SELECT id FROM runs WHERE plan_run_id = 'run_auto'").Scan(&applyID); err != nil {
		t.Fatal("자동 적용 apply Run 이 없다", err)
	}
	r := e.waitStatus(applyID, "completed")
	if r["operation"] != "apply" || r["container_id"] != "ctr-1" || len(e.rt.execs) == 0 {
		t.Errorf("%v", r)
	}

}

// mandatory 정책 위반: policy_blocked, 잠금·컨테이너 정리 (가짜 opa 가 위반을 낸다)
func TestWorkerPolicyBlock(t *testing.T) {
	e2 := newWorkerEnv(t)
	e2.services.set("GET /api/v1/projects/proj_ws/effective-policies", 200, `{"policies":[{"id":"p1","name":"no","rego":"package osi.policy\n","enforcement_level":"mandatory"}]}`)
	e2.submit("run_pb", "queued", "plan", "", "")
	r := e2.waitStatus("run_pb", "policy_blocked")
	if r["policy_status"] != "blocked" || !strings.Contains(r["plan_output"], planJSONEnd) {
		t.Errorf("%v", r)
	}
	if strings.Join(e2.rt.cleaned, ",") != "ctr-1" || e2.services.called("DELETE /api/v1/locks/ws1/lock") != 1 {
		t.Errorf("차단 뒤 정리 %v", e2.rt.cleaned)
	}
}

// listingRuntime 은 남은 리소스 목록을 주는 가짜 런타임이다.
type listingRuntime struct {
	*planRuntime
	resources   map[string]RunResources
	cleanedRuns []string
}

func (l *listingRuntime) ListRunResources(context.Context) (map[string]RunResources, error) {
	return l.resources, nil
}
func (l *listingRuntime) CleanupRun(_ context.Context, id string) error {
	l.cleanedRuns = append(l.cleanedRuns, id)
	return nil
}

func TestReaperRecoversRunsOfDeadInstances(t *testing.T) {
	e := newWorkerEnv(t)
	ctx := context.Background()
	r := &reaper{w: e.w, grace: 300 * time.Second, confirm: 45 * time.Second, suspected: map[string]time.Time{}}
	insert := func(id, status, container string) {
		_, err := e.db.Exec("INSERT INTO runs (id, workspace_id, operation, status, triggered_by, is_speculative, user_id, queue_position, priority, "+
			"plan_ai_summary_status, policy_status, created_by, container_id, started_at, created_at) VALUES (?, 'ws1', 'plan', ?, 'api', 0, 'u1', 0, 0, "+
			"'none', 'none', 'u1', ?, UTC_TIMESTAMP(), UTC_TIMESTAMP())", id, status, container)
		if err != nil {
			t.Fatal(err)
		}
	}
	insert("run_dead", "running", "ctr-dead")
	insert("run_alive", "running", "ctr-alive")
	insert("run_notstarted", "queued", "")
	e.rdb.HSet(ctx, keyActive, "run_dead", "ws1", "run_alive", "ws1", "run_notstarted", "ws1")
	e.rdb.HSet(ctx, keyActiveOwners, "run_dead", "exec-dead", "run_alive", "exec-alive", "run_notstarted", "exec-dead")
	e.rdb.Set(ctx, instanceKeyPrefix+"exec-alive", "1", time.Minute)
	registerRunMeta(ctx, e.rdb, "run_notstarted", runMeta{WorkspaceID: "ws1", Operation: "plan", UserID: "u1"})
	e.services.set("GET /api/v1/locks/ws1", 200, `{"locked":true,"lock_info":{"run_id":"run_alive"}}`) // 다시 넣은 Run 은 잠금을 기다린다

	// 생존 신호가 처음 없을 때는 지켜보기만 한다 (잠자기 뒤 TTL 이 한꺼번에 만료돼도 살아 있는 인스턴스를 죽은 것으로 보지 않게)
	if n := r.recoverOrphans(ctx); n != 0 || e.row("run_dead")["status"] != "running" {
		t.Fatalf("처음 본 순간 정리했다: %d", n)
	}
	r.suspected["exec-dead"] = time.Now().Add(-time.Minute)
	if n := r.recoverOrphans(ctx); n != 2 {
		t.Errorf("정리한 Run %d", n)
	}
	if row := e.row("run_dead"); row["status"] != "failed" || row["error_message"] != interruptedMessage {
		t.Errorf("%v", row)
	}
	if e.row("run_alive")["status"] != "running" || !strings.Contains(strings.Join(e.rt.cleaned, ","), "ctr-dead") || strings.Contains(strings.Join(e.rt.cleaned, ","), "ctr-alive") {
		t.Errorf("살아 있는 인스턴스의 Run 을 건드렸다: %v", e.rt.cleaned)
	}
	if e.services.called("DELETE /api/v1/locks/ws1/lock") != 1 {
		t.Error("버려진 Run 의 잠금을 풀지 않았다")
	}
	if ok, _ := e.rdb.HExists(ctx, keyActive, "run_dead").Result(); ok {
		t.Error("활성 목록에 남았다")
	}
	if owner, _ := e.rdb.HGet(ctx, keyActiveOwners, "run_notstarted").Result(); owner == "exec-dead" {
		t.Error("시작 전 Run 을 다시 큐에 넣지 않았다")
	}
}

func TestReaperReleasesStaleLocksAndExpiredApprovals(t *testing.T) {
	e := newWorkerEnv(t)
	ctx := context.Background()
	r := &reaper{w: e.w, grace: 300 * time.Second, retentionTTL: time.Hour, sweepFinishedGrace: 2 * time.Minute, sweepOrphanGrace: 15 * time.Minute}
	for _, q := range []string{
		"INSERT INTO runs (id, workspace_id, operation, status, triggered_by, is_speculative, user_id, queue_position, priority, plan_ai_summary_status, policy_status, created_by, container_id, completed_at, created_at) VALUES ('run_done', 'ws2', 'plan', 'completed', 'api', 0, 'u2', 0, 0, 'none', 'none', 'u2', '', UTC_TIMESTAMP() - INTERVAL 1 HOUR, UTC_TIMESTAMP() - INTERVAL 1 HOUR)",
		"INSERT INTO runs (id, workspace_id, operation, status, triggered_by, is_speculative, user_id, queue_position, priority, plan_ai_summary_status, policy_status, created_by, container_id, created_at) VALUES ('run_wait', 'ws1', 'plan', 'needs_confirmation', 'api', 0, 'u1', 0, 0, 'none', 'none', 'u1', 'ctr-wait', UTC_TIMESTAMP() - INTERVAL 2 HOUR)",
		"INSERT INTO runs (id, workspace_id, operation, status, triggered_by, is_speculative, user_id, queue_position, priority, plan_ai_summary_status, policy_status, created_by, container_id, created_at) VALUES ('run_fresh', 'ws3', 'plan', 'needs_confirmation', 'api', 0, 'u1', 0, 0, 'none', 'none', 'u1', 'ctr-fresh', UTC_TIMESTAMP())",
	} {
		if _, err := e.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour).UTC().Format("2006-01-02T15:04:05.000000+00:00")
	e.services.set("GET /api/v1/locks", 200, `[{"workspace_id":"ws2","run_id":"run_done"},{"workspace_id":"ws4","run_id":"cli:alice","locked_at":"`+old+`"},`+
		`{"workspace_id":"ws5","run_id":"run_gone","locked_at":"`+old+`","locked_by":"u5"},{"workspace_id":"ws6","run_id":"run_gone_new","locked_at":"`+
		time.Now().UTC().Format(time.RFC3339)+`"},{"workspace_id":"ws1","run_id":"run_wait"}]`)
	e.services.set("DELETE /api/v1/locks/ws2/lock", 200, `{}`)
	e.services.set("DELETE /api/v1/locks/ws5/lock", 200, `{}`)
	if n := r.releaseStaleLocks(ctx); n != 2 {
		t.Errorf("푼 잠금 %d", n) // 끝난 Run, 오래된 기록 없는 잠금. CLI·새 잠금·승인 대기는 둔다
	}
	if e.services.called("DELETE /api/v1/locks/ws4/lock")+e.services.called("DELETE /api/v1/locks/ws6/lock")+e.services.called("DELETE /api/v1/locks/ws1/lock") != 0 {
		t.Error("풀면 안 되는 잠금을 풀었다")
	}

	e.rdb.HSet(ctx, keyPendingWS, "ws1", "run_wait")
	if n := r.cleanupExpiredApprovals(ctx); n != 1 {
		t.Errorf("TTL 정리 %d", n)
	}
	if e.row("run_wait")["status"] != "cancelled" || e.row("run_fresh")["status"] != "needs_confirmation" || strings.Join(e.rt.cleaned, ",") != "ctr-wait" {
		t.Errorf("%v %v", e.row("run_wait"), e.rt.cleaned)
	}
	if ok, _ := e.rdb.HExists(ctx, keyPendingWS, "ws1").Result(); ok {
		t.Error("승인 대기 표시가 남았다")
	}

	lister := &listingRuntime{planRuntime: e.rt, resources: map[string]RunResources{
		"run_done":    {CreatedAt: time.Now().Add(-time.Hour), Ours: true},
		"run_fresh":   {CreatedAt: time.Now().Add(-time.Hour), Ours: true},
		"run_unknown": {CreatedAt: time.Now().Add(-time.Hour), Ours: true},
		"run_other":   {CreatedAt: time.Now().Add(-time.Hour), Ours: false},
		"run_young":   {CreatedAt: time.Now(), Ours: true},
	}}
	e.w.exec.runtime = lister
	if n := r.sweep(ctx); n != 2 {
		t.Errorf("치운 Run %d: %v", n, lister.cleanedRuns)
	}
}
