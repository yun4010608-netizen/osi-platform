//go:build integration

package itest

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"osi/internal/migration"
	"osi/internal/pyjson"
	"osi/internal/pytime"
)

// migration 서비스 (parity/test_migration.py 를 옮긴 것). 가짜 TFC·workspace·state 서비스를 보고, 큐는 OSI_ITEST_MIGRATION_QUEUE.

var (
	migrationTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?Z$`)
	migrationJob  = regexp.MustCompile(`mig-[0-9a-f]{12}`)
)

const migrationJobs = "/api/v1/migration/jobs"

type migrationNorm struct {
	tag string
	ids map[string]string
}

func (n *migrationNorm) str(s string) string {
	if migrationTime.MatchString(s) {
		return "<time>"
	}
	s = migrationJob.ReplaceAllStringFunc(s, func(id string) string {
		if _, ok := n.ids[id]; !ok {
			n.ids[id] = "<job" + strconv.Itoa(len(n.ids)+1) + ">"
		}
		return n.ids[id]
	})
	return strings.ReplaceAll(s, n.tag, "<tag>")
}

func (n *migrationNorm) norm(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			out = append(out, pyjson.Field{Key: f.Key, Value: n.norm(f.Value)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = n.norm(e)
		}
		return out
	case string:
		return n.str(x)
	}
	return v
}

type migrationRun struct {
	calls []any
	jobs  map[string]string
	tag   string
}

var (
	migrationOnce   sync.Once
	migrationResult migrationRun
)

func waitJob(t *testing.T, base, id string) {
	t.Helper()
	for range 120 {
		if s := do(t, base, request{Method: "GET", Path: migrationJobs + "/" + id}).Decoded.(map[string]any)["status"]; s == "completed" || s == "failed" {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
	t.Fatalf("작업이 끝나지 않았다: %s", id)
}

// migrationScenario 는 parity 의 _scenario 다 (한 번만 돌리고 시험들이 나눠 본다).
func migrationScenario(t *testing.T) migrationRun {
	t.Helper()
	migrationOnce.Do(func() {
		mig := base(t, "migration")
		tag := randHex(8)
		n := &migrationNorm{tag: tag, ids: map[string]string{}}
		project := "proj-" + tag
		run := migrationRun{jobs: map[string]string{}, tag: tag}
		call := func(rq request) map[string]any {
			r := do(t, mig, rq)
			run.calls = append(run.calls, []any{rq.Method, n.str(rq.Path), r.Status, n.norm(r.Ordered)})
			m, _ := r.Decoded.(map[string]any)
			return m
		}
		key := func(extra ...string) url.Values {
			q := url.Values{"api_key": {"good-key"}, "organization": {"parity-org"}}
			for i := 0; i+1 < len(extra); i += 2 {
				q.Set(extra[i], extra[i+1])
			}
			return q
		}
		job := func(name string, body map[string]any) {
			body["tfc_api_key"], body["tfc_organization"] = "good-key", "parity-org"
			created := call(jsonReq("POST", migrationJobs, body))
			id := created["id"].(string)
			run.jobs[name] = id
			waitJob(t, mig, id) // 작업마다 차례로: 워크스페이스 재사용 순서를 고정한다
			call(request{Method: "GET", Path: migrationJobs + "/" + id})
			call(request{Method: "GET", Path: migrationJobs + "/" + id + "/report"})
		}
		call(request{Method: "GET", Path: "/health"})
		validate := "/api/v1/migration/validate-key"
		for _, b := range []any{map[string]any{"api_key": "good-key"}, map[string]any{"api_key": "bad-key"},
			map[string]any{"api_key": "good-key", "organization": "parity-org"}, map[string]any{"api_key": "good-key", "organization": "other-org"},
			map[string]any{"api_key": "good-key", "organization": ""}, map[string]any{"organization": "parity-org"}, []any{"good-key"}} {
			call(jsonReq("POST", validate, b))
		}
		ws := "/api/v1/migration/workspaces"
		call(request{Method: "GET", Path: ws, Params: key("page_size", "2")})
		call(request{Method: "GET", Path: ws, Params: key("page_size", "2", "page_number", "2")})
		call(request{Method: "GET", Path: ws, Params: url.Values{"api_key": {"bad-key"}, "organization": {"parity-org"}}})
		call(request{Method: "GET", Path: ws, Params: url.Values{"api_key": {"good-key"}}})
		call(request{Method: "GET", Path: ws, Params: key("page_size", "two")})
		// 프로젝트 목록은 가짜 TFC 가 한 번 429 를 준다 (Retry-After 를 지켜 다시 받는다)
		call(request{Method: "GET", Path: "/api/v1/migration/projects", Params: key()})
		call(request{Method: "GET", Path: "/api/v1/migration/projects", Params: url.Values{"api_key": {"bad-key"}, "organization": {"parity-org"}}})
		call(request{Method: "GET", Path: "/api/v1/migration/projects/prj-1/workspaces", Params: key("all", "true")})
		call(request{Method: "GET", Path: "/api/v1/migration/projects/prj-1/workspaces", Params: key("page_size", "500")})
		call(request{Method: "GET", Path: "/api/v1/migration/projects/prj-2/workspaces", Params: key("page_size", "1", "page_number", "0")})
		call(request{Method: "GET", Path: "/api/v1/migration/projects/prj-1/workspaces", Params: key("all", "maybe")})
		for _, prj := range []string{"prj-1", "prj-2", "prj-9"} {
			call(request{Method: "GET", Path: "/api/v1/migration/projects/" + prj + "/match", Params: key()})
		}
		call(request{Method: "GET", Path: migrationJobs + "/mig-000000000000"})
		call(request{Method: "GET", Path: migrationJobs + "/mig-000000000000/report"})
		call(request{Method: "POST", Path: migrationJobs + "/mig-000000000000/rollback"})
		call(jsonReq("POST", migrationJobs, map[string]any{"tfc_organization": "parity-org"}))
		call(jsonReq("POST", migrationJobs, map[string]any{"tfc_api_key": "good-key", "tfc_organization": "parity-org", "max_concurrent": "x"}))
		call(jsonReq("POST", migrationJobs, map[string]any{"tfc_api_key": "bad-key", "tfc_organization": "parity-org"}))
		call(jsonReq("POST", migrationJobs, map[string]any{"tfc_api_key": "good-key", "tfc_organization": "other-org"}))
		// 조직 전체: tws-a(상태·변수·트리거 prefix), tws-b(상태 없음 → skipped), tws-c(상태·트리거 pattern)
		job("full", map[string]any{"target_project_id": project, "include_run_history": true, "max_concurrent": 2})
		// 고른 것만: 없는 id 는 건너뛰고, 이미 만든 net-c 는 다시 만들지 않는다
		job("picked", map[string]any{"workspace_ids": []any{"tws-c", "tws-nope"}, "target_project_id": project})
		job("no-project", map[string]any{"workspace_ids": []any{"tws-a"}})
		job("missing-project", map[string]any{"workspace_ids": []any{"tws-a"}, "target_project_id": "missing-x"})
		full := run.jobs["full"]
		call(request{Method: "POST", Path: migrationJobs + "/" + full + "/rollback"})
		call(request{Method: "GET", Path: migrationJobs + "/" + full})
		call(request{Method: "POST", Path: migrationJobs + "/" + full + "/rollback"})
		migrationResult = run
	})
	if migrationResult.tag == "" {
		t.Fatal("시나리오가 끝나지 않았다 (앞 시험의 실패를 본다)")
	}
	return migrationResult
}

// writes 는 가짜 workspace·state 서비스가 받은 쓰기 가운데 이 실행의 것이다.
func migrationWrites(t *testing.T, tag string) []string {
	log, _ := do(t, base(t, "fake"), request{Method: "GET", Path: "/test/log"}).Decoded.([]any)
	var out []string
	for _, l := range log {
		if s, _ := l.(string); strings.Contains(s, tag) {
			out = append(out, strings.ReplaceAll(s, tag, "<tag>"))
		}
	}
	sort.Strings(out)
	return out
}

func TestMigrationScenario(t *testing.T) {
	run := migrationScenario(t)
	if len(run.calls) != 44 {
		t.Errorf("요청 %d 개", len(run.calls))
	}
	golden(t, "migration/scenario", run.calls)
}

// 가짜 workspace·state 서비스가 받은 쓰기 (net-c 는 두 작업에서 한 번만 만든다).
func TestMigrationWrites(t *testing.T) {
	run := migrationScenario(t)
	writes := migrationWrites(t, run.tag)
	creates := 0
	for _, w := range writes {
		if strings.HasPrefix(w, "create ") {
			creates++
		}
	}
	if creates != 2 {
		t.Errorf("워크스페이스 생성 %d 번", creates)
	}
	golden(t, "migration/writes", writes)
}

// 저장 행(migration_jobs)의 칸과 data JSON 의 키 순서가 Python 판이 쓴 것과 같다.
func TestMigrationStoredJob(t *testing.T) {
	run := migrationScenario(t)
	db := mysqlDB(t)
	var status, org string
	var noUpdate int // MySQL 의 IS NULL 은 0·1 (Python 이 기록한 값도 정수)
	var data []byte
	if err := db.QueryRow("SELECT status, tfc_organization, updated_at IS NULL, data FROM migration_jobs WHERE id = ?", run.jobs["full"]).
		Scan(&status, &org, &noUpdate, &data); err != nil {
		t.Fatal(err)
	}
	v, err := pyjson.Loads(data)
	if err != nil {
		t.Fatal(err)
	}
	var keys []any
	var results []any
	for _, f := range v.(pyjson.Object) {
		keys = append(keys, f.Key)
		if f.Key == "workspace_results" {
			for _, r := range f.Value.([]any) {
				var rk []any
				for _, rf := range r.(pyjson.Object) {
					rk = append(rk, rf.Key)
				}
				results = append(results, rk)
			}
		}
	}
	golden(t, "migration/stored_job", []any{[]any{status, org, noUpdate}, keys, results})
}

func amqpPublish(t *testing.T, queue string, bodies ...[]byte) {
	t.Helper()
	conn, err := amqp.Dial(base(t, "amqp"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, err := conn.Channel()
	if err != nil {
		t.Fatal(err)
	}
	defer ch.Close()
	for _, b := range bodies {
		if err := ch.PublishWithContext(context.Background(), "", queue, false, false,
			amqp.Publishing{Body: b, DeliveryMode: amqp.Persistent}); err != nil {
			t.Fatal(err)
		}
	}
}

func migrationMessage(jobID, tag string, workspaces []any) []byte {
	if workspaces == nil {
		workspaces = []any{}
	}
	b, _ := json.Marshal(map[string]any{"job_id": jobID, "tfc_api_key": "good-key", "tfc_organization": "parity-org",
		"workspace_ids": workspaces, "include_run_history": false, "target_project_id": "proj-" + tag, "max_concurrent": nil, "vcs_provider_id": nil})
	return b
}

func jobRow(t *testing.T, db *sql.DB, id string) []any {
	t.Helper()
	var status, org string
	var noUpdate int // MySQL 의 IS NULL 은 0·1 (Python 이 기록한 값도 정수)
	var data string
	if err := db.QueryRow("SELECT status, tfc_organization, updated_at IS NULL, data FROM migration_jobs WHERE id = ?", id).
		Scan(&status, &org, &noUpdate, &data); err != nil {
		t.Fatal(err)
	}
	return []any{status, org, noUpdate, data}
}

// 끝난 작업의 메시지가 다시 와도(재전송, 롤링 배포) 다시 실행하지 않는다.
func TestMigrationRedeliveredOnce(t *testing.T) {
	run := migrationScenario(t)
	queue, db := base(t, "migration_queue"), mysqlDB(t)
	before, row := migrationWrites(t, run.tag), jobRow(t, db, run.jobs["full"])
	amqpPublish(t, queue, migrationMessage(run.jobs["full"], run.tag, nil), migrationMessage(run.jobs["full"], run.tag, nil), []byte("not json"))
	time.Sleep(3 * time.Second)
	if after := migrationWrites(t, run.tag); !jsonEqual(t, after, before) {
		t.Errorf("다시 실행했다: %d → %d 쓰기", len(before), len(after))
	}
	if !jsonEqual(t, jobRow(t, db, run.jobs["full"]), row) {
		t.Error("끝난 작업의 행이 바뀌었다")
	}
}

// 실행하던 인스턴스가 죽어 갱신이 멈춘(10분 넘게) in_progress 작업은 넘겨받고, 갱신이 살아 있는 실행은 retry 큐에 둔다.
func TestMigrationTakesOverStalledJob(t *testing.T) {
	run := migrationScenario(t)
	mig, queue, db := base(t, "migration"), base(t, "migration_queue"), mysqlDB(t)
	tag := run.tag + "-takeover"
	now := time.Now().UTC()
	insert := func(updated time.Time, created time.Time) string {
		up := pytime.Time{Time: updated}
		j := migration.Job{ID: "mig-" + randHex(12), TFCOrganization: "parity-org", Status: "in_progress", CreatedAt: pytime.Time{Time: created},
			UpdatedAt: &up, WorkspaceResults: []migration.WorkspaceResult{}}
		data, err := json.Marshal(j)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec("INSERT INTO migration_jobs (id, tfc_organization, status, created_at, updated_at, data) VALUES (?, ?, ?, ?, ?, ?)",
			j.ID, j.TFCOrganization, j.Status, created.Truncate(time.Microsecond), updated.Truncate(time.Microsecond), string(data)); err != nil {
			t.Fatal(err)
		}
		return j.ID
	}
	stalled := insert(now.Add(-11*time.Minute), now.Add(-30*time.Minute))
	alive := insert(now, now)
	amqpPublish(t, queue, migrationMessage(stalled, tag, []any{"tws-a"}), migrationMessage(alive, tag, []any{"tws-a"}))
	waitJob(t, mig, stalled)
	done := do(t, mig, request{Method: "GET", Path: migrationJobs + "/" + stalled}).Decoded.(map[string]any)
	if done["status"] != "completed" || done["completed_workspaces"] != float64(1) {
		t.Fatalf("넘겨받은 작업 %v", done)
	}
	time.Sleep(2 * time.Second)
	if s := do(t, mig, request{Method: "GET", Path: migrationJobs + "/" + alive}).Decoded.(map[string]any)["status"]; s != "in_progress" {
		t.Fatalf("살아 있는 실행을 건드렸다: %v", s)
	}
	conn, err := amqp.Dial(base(t, "amqp"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ch, _ := conn.Channel()
	q, err := ch.QueueDeclarePassive(queue+".retry", true, false, false, false, nil)
	if err != nil || q.Messages != 1 {
		t.Fatalf("retry 큐 %d %v", q.Messages, err)
	}
	ch.Close()
	db.Exec("UPDATE migration_jobs SET status = 'completed' WHERE id = ?", alive) // 다음에 돌아온 메시지는 끝난 작업이라 버린다
}
