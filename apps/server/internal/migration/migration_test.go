package migration

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestTFCWaitsOn429ThenGivesUp(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("인증 헤더: %q", r.Header.Get("Authorization"))
		}
		switch {
		case r.URL.Path == "/api/v2/organizations" && n <= 2:
			w.Header().Set("Retry-After", "0.25")
			w.WriteHeader(http.StatusTooManyRequests)
		case r.URL.Path == "/api/v2/organizations":
			w.Write([]byte(`{"data":[{"id":"o1","attributes":{"name":"org-a"}},{"id":"o2","attributes":{}}]}`))
		default:
			w.WriteHeader(http.StatusTooManyRequests) // Retry-After 없음 → 1초
		}
	}))
	defer srv.Close()
	var slept []time.Duration
	c := newTFC(srv.URL+"/", "k")
	c.sleep = func(d time.Duration) { slept = append(slept, d) }

	orgs, err := c.organizations(context.Background())
	if err != nil || !slices.Equal(orgs, []string{"org-a", "o2"}) {
		t.Fatalf("%v %v", orgs, err)
	}
	if !slices.Equal(slept, []time.Duration{250 * time.Millisecond, 250 * time.Millisecond}) {
		t.Errorf("기다린 시간: %v", slept)
	}

	slept = nil
	calls.Store(0)
	_, err = c.projects(context.Background(), "org-a")
	var te tfcError
	if !errors.As(err, &te) || te.status != 429 || te.msg != "TFC API 요청 한도 초과 (429)" {
		t.Fatalf("%v", err)
	}
	if !slices.Equal(slept, []time.Duration{time.Second, time.Second, time.Second}) || calls.Load() != 4 {
		t.Errorf("3번 기다려 4번 불러야 한다: %v, %d", slept, calls.Load())
	}
}

func TestTFCPagesMissingStateAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/organizations/o/workspaces":
			page := r.URL.Query().Get("page[number]")
			w.Write([]byte(`{"data":[{"id":"ws-` + page + `","attributes":{"name":"n` + page + `","vcs-repo":{"branch":"main"}}}],` +
				`"meta":{"pagination":{"current-page":` + page + `,"total-pages":3}}}`))
		case "/api/v2/workspaces/none/current-state-version":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte(strings.Repeat("가", 600)))
		}
	}))
	defer srv.Close()
	c := newTFC(srv.URL, "k")
	ctx := context.Background()

	all, err := c.workspaces(ctx, "o", "", 1, 0)
	if err != nil || len(all) != 3 || all[2].ID != "ws-3" || string(all[0].VCSRepo) != `{"branch":"main"}` {
		t.Fatalf("모든 페이지: %+v %v", all, err)
	}
	one, _ := c.workspaces(ctx, "o", "", 1, 2)
	if len(one) != 1 || one[0].Name != "n2" {
		t.Errorf("한 페이지: %+v", one)
	}
	if st, err := c.currentState(ctx, "none"); st != nil || err != nil {
		t.Errorf("상태 없음은 nil: %v %v", st, err)
	}
	_, err = c.currentState(ctx, "broken")
	var te tfcError
	if !errors.As(err, &te) || te.status != 500 || te.msg != "TFC API 오류: 500 - "+strings.Repeat("가", 500) {
		t.Errorf("본문은 500자까지: %v", err)
	}
}

type acks struct {
	mu  sync.Mutex
	got []string
}

func (a *acks) Ack(uint64, bool) error { a.add("ack"); return nil }
func (a *acks) Nack(_ uint64, _ bool, requeue bool) error {
	if requeue {
		a.add("requeue")
	} else {
		a.add("drop")
	}
	return nil
}
func (a *acks) Reject(uint64, bool) error { a.add("reject"); return nil }
func (a *acks) add(s string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.got = append(a.got, s)
}

func TestDeliverAcksDropsUnreadableAndRequeuesTransient(t *testing.T) {
	defer func(d time.Duration) { requeueDelay = d }(requeueDelay)
	requeueDelay = 0
	results := map[string]error{"ok": nil, "bad": badMessage{errors.New("x")}, "db down": errors.New("connection refused"),
		"busy": errBusy}
	a := &acks{}
	q := &queue{log: quiet, ctx: context.Background(), handle: func(_ context.Context, body []byte) error { return results[string(body)] }}
	// busy 는 retry 큐로 보내는데, 연결이 없으면(발행 채널 없음) 잠시 뒤 원래 큐에 다시 넣는다
	for _, body := range []string{"ok", "bad", "db down", "busy"} {
		q.deliver(amqp.Delivery{Acknowledger: a, Body: []byte(body)})
	}
	if !slices.Equal(a.got, []string{"ack", "drop", "requeue", "requeue"}) {
		t.Errorf("%v", a.got)
	}
}

func TestConsumeRejectsMessagesWithoutJob(t *testing.T) {
	s := &service{log: quiet}
	for _, body := range []string{"not json", `{"tfc_api_key":"k"}`, `[1]`} {
		var bad badMessage
		if err := s.consume(context.Background(), []byte(body)); !errors.As(err, &bad) {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestMaskKeyMatchesPython(t *testing.T) {
	// Python mask_api_key 의 doctest 와 경계값
	for in, want := range map[string]string{"atlas-xxxx-yyyy-zzzz": "atla************zzzz", "short": "sh***", "": "***",
		"12345678": "12******", "123456789": "1234*6789", "가나다라마바사아자": "가나다라*바사아자"} {
		if got := maskKey(in); got != want {
			t.Errorf("%q: %q, 기대 %q", in, got, want)
		}
	}
}

func TestNewRefusesUnsafeSettings(t *testing.T) {
	fernet := "MDAxMTIyMzM0NDU1NjY3Nzg4OTlhYWJiY2NkZGVlZmY="
	for name, env := range map[string]map[string]string{
		"Fernet 키 아님":          {"OSI_ENV": "local", "ENCRYPTION_KEY": "short"},
		"운영 guest":             {"ENCRYPTION_KEY": fernet, "RABBITMQ_USE_SSL": "true"},
		"운영 평문 AMQP":           {"ENCRYPTION_KEY": fernet, "RABBITMQ_PASSWORD": "p"},
		"DynamoDB 저장소":         {"OSI_ENV": "local", "ENCRYPTION_KEY": fernet, "RABBITMQ_PASSWORD": "p", "JOB_STORE": "dynamodb"},
		"MAX_CONCURRENT 숫자 아님": {"OSI_ENV": "local", "ENCRYPTION_KEY": fernet, "RABBITMQ_PASSWORD": "p", "MAX_CONCURRENT_MIGRATIONS": "many"},
	} {
		if _, err := New(func(k string) string { return env[k] }); err == nil {
			t.Errorf("%s: 거부해야 한다", name)
		}
	}
}

// platform 은 가짜 TFC(/api/v2) · workspace · state 서비스다. 받은 쓰기를 남긴다.
type platform struct {
	mu       sync.Mutex
	writes   []string
	created  map[string]string // 이름 → id
	inflight atomic.Int32
	peak     atomic.Int32
}

func (p *platform) record(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.writes = append(p.writes, s)
}

func (p *platform) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	path := r.URL.Path
	switch {
	case path == "/api/v2/organizations/o/workspaces":
		w.Write([]byte(`{"data":[
			{"id":"tws-a","attributes":{"name":"a","working-directory":"infra","file-triggers-enabled":true,"trigger-prefixes":["modules/"],"trigger-patterns":[],
			 "vcs-repo":{"repository-http-url":"https://example.com/r","branch":"main"}}},
			{"id":"tws-b","attributes":{"name":"b"}},
			{"id":"tws-c","attributes":{"name":"c","description":"설명","file-triggers-enabled":true,"trigger-patterns":["**/*.tf"]}}]}`))
	case path == "/api/v2/workspaces/tws-a":
		w.Write([]byte(`{"data":{"id":"tws-a","attributes":{"name":"a"}}}`))
	case strings.HasSuffix(path, "/current-state-version"):
		n := p.inflight.Add(1)
		for old := p.peak.Load(); n > old && !p.peak.CompareAndSwap(old, n); old = p.peak.Load() {
		}
		time.Sleep(20 * time.Millisecond)
		p.inflight.Add(-1)
		if strings.Contains(path, "tws-b") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write([]byte(`{"data":{"id":"sv","attributes":{"serial":3,"hosted-state-download-url":"http://` + r.Host + `/state-file"}}}`))
	case path == "/state-file":
		w.Write([]byte(`{"serial":3}`))
	case strings.HasSuffix(path, "/vars") && strings.Contains(path, "tws-a"):
		w.Write([]byte(`{"data":[{"id":"v1","attributes":{"key":"k","value":"v","category":"env"}},
			{"id":"v2","attributes":{"key":"s","value":null,"sensitive":true}}]}`))
	case strings.HasSuffix(path, "/runs"):
		w.Write([]byte(`{"data":[{"id":"r1"}]}`))
	case path == "/api/v1/projects/p1":
		w.Write([]byte(`{"id":"p1","organization_id":"org-1"}`))
	case path == "/api/v1/workspaces" && r.Method == http.MethodGet:
		http.Redirect(w, r, "/api/v1/workspaces/?"+r.URL.RawQuery, http.StatusTemporaryRedirect)
	case path == "/api/v1/workspaces/" && r.Method == http.MethodGet:
		p.mu.Lock()
		id, ok := p.created[r.URL.Query().Get("name")]
		p.mu.Unlock()
		// 진짜 workspace 서비스의 WorkspaceListResponse 모양
		if ok {
			w.Write([]byte(`{"workspaces":[{"id":"` + id + `","name":"` + r.URL.Query().Get("name") + `"}],"total":1,"status_counts":{}}`))
			return
		}
		w.Write([]byte(`{"workspaces":[],"total":0,"status_counts":{}}`))
	case path == "/api/v1/workspaces" && r.Method == http.MethodPost:
		http.Redirect(w, r, "/api/v1/workspaces/", http.StatusTemporaryRedirect)
	case path == "/api/v1/workspaces/" && r.Method == http.MethodPost:
		var in map[string]any
		json.Unmarshal(body, &in)
		id := "pws-" + in["name"].(string)
		p.mu.Lock()
		p.created[in["name"].(string)] = id
		p.mu.Unlock()
		p.record("create " + string(body))
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":"` + id + `"}`))
	case r.Method == http.MethodDelete:
		p.record("delete " + path)
		w.WriteHeader(http.StatusNoContent)
	default:
		if r.Method != http.MethodGet {
			p.record(r.Method + " " + path + " " + string(body))
		}
		w.Write([]byte(`{}`))
	}
}

func TestExecuteMigratesOnceAndRollsBack(t *testing.T) {
	p := &platform{created: map[string]string{}}
	srv := httptest.NewServer(p)
	defer srv.Close()
	o := orchestrator{tfc: newTFC(srv.URL, "k"), workspaceURL: srv.URL, stateURL: srv.URL, maxConcurrent: 5,
		http: &http.Client{}, log: quiet, now: time.Now}
	ctx := context.Background()
	project, one := "p1", int64(1)
	req := JobCreate{TFCOrganization: "o", TargetProjectID: &project, IncludeRunHistory: true, MaxConcurrent: &one}

	job := Job{ID: "mig-1", Status: statusPending}
	if err := o.execute(ctx, &job, req); err != nil {
		t.Fatal(err)
	}
	if p.peak.Load() != 1 {
		t.Errorf("max_concurrent 1 인데 동시에 %d 개", p.peak.Load())
	}
	var got []string
	for _, r := range job.WorkspaceResults {
		got = append(got, r.WorkspaceName+" "+r.Status)
	}
	if !slices.Equal(got, []string{"a completed", "b skipped", "c completed"}) || job.Status != statusCompleted ||
		job.TotalWorkspaces != 3 || job.CompletedWorkspaces != 2 || job.SkippedWorkspaces != 1 {
		t.Fatalf("%v %+v", got, job)
	}
	a := job.WorkspaceResults[0]
	if *a.TargetWorkspaceID != "pws-a" || a.StateVersionsMigrated != 1 || a.VariablesMigrated != 2 || a.RunsMigrated != 1 {
		t.Errorf("%+v", a)
	}
	want := []string{
		`create {"description":"Migrated from TFC (o)","name":"a","opentofu_version":"1.11.5","organization_id":"org-1","project_id":"p1","vcs_branch":"main","vcs_repo_url":"https://example.com/r","working_directory":"infra"}`,
		`PATCH /api/v1/workspaces/pws-a/vcs-trigger {"file_trigger_enabled":true,"file_trigger_patterns":["modules/"]}`,
		`PUT /api/v1/state/pws-a {"serial":3}`,
		`POST /api/v1/workspaces/pws-a/variables {"category":"env","description":"","hcl":false,"key":"k","sensitive":false,"value":"v"}`,
		`POST /api/v1/workspaces/pws-a/variables {"category":"terraform","description":"","hcl":false,"key":"s","sensitive":true,"value":""}`,
		`create {"description":"설명","name":"c","opentofu_version":"1.11.5","organization_id":"org-1","project_id":"p1","vcs_branch":"","vcs_repo_url":"","working_directory":""}`,
		`PATCH /api/v1/workspaces/pws-c/vcs-trigger {"file_trigger_enabled":true,"file_trigger_patterns":["**/*.tf"]}`,
		`PUT /api/v1/state/pws-c {"serial":3}`,
	}
	// 워크스페이스끼리는 함께 돌아 순서가 정해지지 않는다
	slices.Sort(want)
	slices.Sort(p.writes)
	if !slices.Equal(p.writes, want) {
		t.Errorf("쓰기:\n%s", strings.Join(p.writes, "\n"))
	}

	// 다시 돌리면 워크스페이스는 새로 만들지 않는다 (같은 이름을 찾아 쓴다, 트리거도 다시 걸지 않는다)
	p.writes = nil
	again := Job{ID: "mig-2"}
	o.execute(ctx, &again, req)
	for _, w := range p.writes {
		if strings.HasPrefix(w, "create ") || strings.Contains(w, "vcs-trigger") {
			t.Errorf("다시 만들었다: %s", w)
		}
	}

	p.writes = nil
	o.rollback(ctx, &job)
	slices.Sort(p.writes)
	if !slices.Equal(p.writes, []string{"delete /api/v1/workspaces/pws-a", "delete /api/v1/workspaces/pws-c"}) ||
		job.Status != statusFailed || job.WorkspaceResults[0].Status != statusSkipped || job.WorkspaceResults[1].Status != statusSkipped {
		t.Errorf("롤백: %v %+v", p.writes, job)
	}

	// 대상 프로젝트가 없으면 상태가 있는 워크스페이스는 실패. 일부만 실패하면 작업은 completed, 모두 실패하면 failed (Python 과 같다)
	partial := Job{ID: "mig-3"}
	o.execute(ctx, &partial, JobCreate{TFCOrganization: "o"})
	if partial.Status != statusCompleted || partial.FailedWorkspaces != 2 || partial.SkippedWorkspaces != 1 ||
		*partial.WorkspaceResults[0].Error != "target_project_id가 필요합니다." {
		t.Errorf("%+v", partial)
	}
	failed := Job{ID: "mig-4"}
	o.execute(ctx, &failed, JobCreate{TFCOrganization: "o", WorkspaceIDs: []string{"tws-a", "tws-gone"}})
	if failed.Status != statusFailed || failed.TotalWorkspaces != 1 || failed.FailedWorkspaces != 1 {
		t.Errorf("%+v", failed)
	}
}
