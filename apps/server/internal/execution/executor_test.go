package execution

import (
	"context"
	"encoding/json"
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
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/aws/smithy-go"
	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// fakeServices 는 실행 엔진이 부르는 lock·workspace·auth·secret 이다. 경로마다 (상태, 본문)을 바꿀 수 있다.
type fakeServices struct {
	mu        sync.Mutex
	responses map[string]response
	calls     []string
	bodies    map[string]string
}

type response struct {
	status int
	body   string
}

func newFakeServices(t *testing.T) (*fakeServices, *httptest.Server) {
	f := &fakeServices{bodies: map[string]string{}, responses: map[string]response{
		"POST /api/v1/locks/ws1/lock":                   {200, `{"locked":true}`},
		"DELETE /api/v1/locks/ws1/lock":                 {200, `{}`},
		"GET /api/v1/workspaces/ws1":                    {200, `{"organization_id":"org_ws","project_id":"proj_ws","name":"w1","organization_name":"acme","opentofu_version":"1.13.1 ","working_directory":"aws/ops"}`},
		"GET /api/v1/workspaces/ws1/effective-role-arn": {200, `{"effective_role_arn":"arn:aws:iam::123456789012:role/run"}`},
		"POST /api/v1/oidc/token":                       {200, `{"token":"jwt"}`},
		"POST /api/v1/secrets/resolve":                  {200, `{"SECRET":"s","SHARED":"secret","AWS_ACCESS_KEY_ID":"override-me"}`},
		"POST /internal/variables/inject":               {200, `{"env_vars":{"TF_VAR_x":"1","SHARED":"var","N":null}}`},
		"GET /api/v1/admin/backend-settings":            {200, `{"s3_bucket":"state","s3_region":"us-east-1","dynamodb_table":"locks","auth_mode":"assume_role","assume_role_arn":"arn:aws:iam::123456789012:role/state"}`},
		"GET /internal/workspaces/ws1/vcs-clone-info":   {200, `{"vcs_repo_url":"https://github.com/acme/infra.git","vcs_branch":"dev","vcs_token":"ghp_x"}`},
		"GET /api/v1/org/runtime-settings":              {200, `{"container_cpu_limit":1.5,"execution_timeout_seconds":3600}`},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := r.Method + " " + r.URL.Path
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.calls = append(f.calls, key)
		f.bodies[key] = string(body)
		res, ok := f.responses[key]
		f.mu.Unlock()
		if !ok {
			res = response{404, `{"detail":"Not Found"}`}
		}
		w.WriteHeader(res.status)
		io.WriteString(w, res.body)
	}))
	t.Cleanup(srv.Close)
	return f, srv
}

func (f *fakeServices) set(key string, status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[key] = response{status, body}
}

func (f *fakeServices) called(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == key {
			n++
		}
	}
	return n
}

type fakeSTS struct {
	expiration time.Time
	err        error
	got        *sts.AssumeRoleWithWebIdentityInput
}

func (f *fakeSTS) AssumeRoleWithWebIdentity(_ context.Context, in *sts.AssumeRoleWithWebIdentityInput, _ ...func(*sts.Options)) (*sts.AssumeRoleWithWebIdentityOutput, error) {
	f.got = in
	if f.err != nil {
		return nil, f.err
	}
	return &sts.AssumeRoleWithWebIdentityOutput{Credentials: &types.Credentials{AccessKeyId: aws.String("AKIA"),
		SecretAccessKey: aws.String("secret"), SessionToken: aws.String("token"), Expiration: aws.Time(f.expiration)}}, nil
}

// planRuntime 은 컨테이너를 만든 척하고, 정한 로그를 내고, exec 를 기록한다.
type planRuntime struct {
	mu        sync.Mutex
	created   []ContainerConfig
	createErr []error
	lines     []string
	streamLag time.Duration // 스트림이 줄을 내기 전 기다림 (폴링이 먼저 알게)
	exitCode  int
	execs     [][]string
	execEnv   map[string]string
	execOut   string
	execErr   error
	cleaned   []string
}

func (p *planRuntime) Create(_ context.Context, c ContainerConfig) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.createErr) > 0 {
		err := p.createErr[0]
		p.createErr = p.createErr[1:]
		return "", err
	}
	p.created = append(p.created, c)
	return "ctr-1", nil
}
func (p *planRuntime) WaitForCompletion(context.Context, string, any) (WaitResult, error) {
	return WaitResult{ExitCode: p.exitCode}, nil
}
func (p *planRuntime) CollectLogs(context.Context, string) (string, string) {
	return strings.Join(p.lines, ""), "stderr text"
}
func (p *planRuntime) ExecCommand(_ context.Context, _ string, command []string, _ time.Duration, onStdout func(string), env map[string]string) (WaitResult, error) {
	p.mu.Lock()
	p.execs = append(p.execs, command)
	if env != nil {
		p.execEnv = env
	}
	p.mu.Unlock()
	if strings.Contains(strings.Join(command, " "), "test -f") {
		return WaitResult{ExitCode: 1}, nil
	}
	if p.execErr != nil {
		return WaitResult{}, p.execErr
	}
	if onStdout != nil {
		onStdout(p.execOut)
	}
	return WaitResult{ExitCode: 0, ExecStdout: p.execOut}, nil
}
func (p *planRuntime) GetLogs(context.Context, string) (string, error) { return "", nil }
func (p *planRuntime) StreamLogs(ctx context.Context, _ string, line func(string) bool) error {
	if p.streamLag > 0 && !sleep(ctx, p.streamLag) {
		return nil
	}
	for _, l := range p.lines {
		if !line(l) {
			return nil
		}
	}
	return nil
}
func (p *planRuntime) Cleanup(_ context.Context, id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cleaned = append(p.cleaned, id)
	return nil
}
func (p *planRuntime) CleanupRun(context.Context, string) error { return nil }

const planWithChanges = "Plan: 1 to add, 0 to change, 0 to destroy.\n___PLAN_JSON_START___\n" +
	`{"resource_changes":[{"address":"a.b","type":"a","name":"b","change":{"actions":["create"],"after":{"x":1}}}]}` + "\n___PLAN_JSON_END___\n"

func newTestExecutor(t *testing.T) (*executor, *fakeServices, *planRuntime, *fakeSTS, *fakeStore, *miniredis.Miniredis) {
	t.Helper()
	services, srv := newFakeServices(t)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { rdb.Close() })
	rt := &planRuntime{lines: strings.SplitAfter(strings.TrimSuffix(planWithChanges, "\n"), "\n")}
	stsFake := &fakeSTS{expiration: time.Now().Add(3 * time.Hour)}
	store := &fakeStore{runs: map[string]*runRecord{"run_1": {Status: "running"}}}
	x := &executor{http: newServiceClient(), retryBackoff: time.Millisecond, lockManagerURL: srv.URL, workspaceURL: srv.URL,
		opentofuImage: "ghcr.io/opentofu/opentofu:ignored", cpuLimit: 2, memoryLimitMB: 4096, timeoutSeconds: 7200, awsMarginSeconds: 600,
		creationRetries: 3, creationRetryDelay: time.Millisecond, planPollInterval: 10 * time.Millisecond,
		cache:   &settingsCache{ttl: 300 * time.Second, store: map[string]cached{}},
		creds:   &credentials{workspaceURL: srv.URL, oidcURL: srv.URL, secretURL: srv.URL, http: &http.Client{Timeout: 10 * time.Second}, sts: stsFake, now: time.Now},
		runtime: rt, redis: rdb, store: store, log: slog.New(slog.NewTextHandler(io.Discard, nil)), now: time.Now}
	return x, services, rt, stsFake, store, mr
}

func plan(x *executor) RunResult {
	return x.Execute(context.Background(), RunRequest{RunID: "run_1", WorkspaceID: "ws1", Operation: "plan", OrganizationID: "org_req", ProjectID: "proj_req", UserID: "u1"})
}

// 어느 쪽이 먼저 plan 완료를 알아도 출력은 Redis 로그(스트림이 쓴 것)이고 Redis 로그가 끝까지 찬다 (SSE 가 읽는다).
// 예전에는 폴링(로그 스냅샷)이 스트림보다 먼저 알면 출력이 스냅샷 형식으로 바뀌고 스트림이 끊겨, 아래 시험이
// CI 에서 가끔 실패했다 (main CI 127).
func TestPlanOutputDoesNotDependOnWhoSeesTheMarkerFirst(t *testing.T) {
	for name, setup := range map[string]func(*executor, *planRuntime){
		"스트림이 먼저": func(x *executor, _ *planRuntime) { x.planPollInterval = time.Hour },
		"폴링이 먼저": func(x *executor, rt *planRuntime) {
			x.planPollInterval = time.Millisecond
			rt.streamLag = 50 * time.Millisecond
		},
	} {
		x, _, rt, _, _, mr := newTestExecutor(t)
		setup(x, rt)
		if r := plan(x); !r.Success || !r.KeepLock || r.Stdout != planWithChanges {
			t.Fatalf("%s: %+v", name, r)
		}
		if got, _ := mr.Get("run_logs:run_1"); got != planWithChanges {
			t.Errorf("%s: Redis 로그 %q", name, got)
		}
	}
}

func TestPlanWithChangesKeepsContainerAndLock(t *testing.T) {
	x, services, rt, stsFake, store, mr := newTestExecutor(t)
	r := plan(x)
	if !r.Success || !r.KeepLock || r.ExitCode != 0 || r.Stdout != planWithChanges {
		t.Fatalf("%+v", r)
	}
	if len(rt.cleaned) != 0 || services.called("DELETE /api/v1/locks/ws1/lock") != 0 {
		t.Errorf("승인을 기다리는 plan 의 컨테이너·잠금을 지웠다: %v", rt.cleaned)
	}
	if store.runs["run_1"].ContainerID != "ctr-1" {
		t.Error("container_id 를 저장하지 않았다")
	}
	if got, _ := mr.Get("run_logs:run_1"); got != planWithChanges {
		t.Errorf("Redis 로그 %q", got)
	}
	c := rt.created[0]
	want, _ := BuildCommand(CommandOptions{Operation: "plan", WorkspaceName: "w1", S3Bucket: "state", S3Region: "us-east-1",
		OrganizationName: "acme", BackendAssumeRoleARN: "arn:aws:iam::123456789012:role/state", DynamoDBTable: "locks", VCSToken: "ghp_x", UseLockfile: true})
	if strings.Join(c.Command, "\x00") != strings.Join(want, "\x00") {
		t.Errorf("명령이 다르다")
	}
	if c.Image != "ghcr.io/opentofu/opentofu:1.13.1" || c.WorkspacePath != "aws/ops" || c.VCSBranch != "dev" || c.VCSToken != "ghp_x" ||
		c.CPULimit != 1.5 || pyStr(c.TimeoutSeconds) != "3600" || pyStr(c.MemoryLimitMB) != "4096" {
		t.Errorf("%+v", c)
	}
	env := map[string]any{}
	for k, v := range c.Env {
		if v == nil {
			env[k] = nil
		} else {
			env[k] = *v
		}
	}
	wantEnv := map[string]any{"TF_VAR_x": "1", "N": nil, "SHARED": "secret", "SECRET": "s", "AWS_ACCESS_KEY_ID": "AKIA",
		"AWS_SECRET_ACCESS_KEY": "secret", "AWS_SESSION_TOKEN": "token", "OSI_VCS_TOKEN": "ghp_x"}
	if js, _ := json.Marshal(env); string(js) != func() string { b, _ := json.Marshal(wantEnv); return string(b) }() {
		t.Errorf("환경 변수 %s", js)
	}
	// 시크릿·변수·토큰 범위는 워크스페이스의 조직·프로젝트 (Run 요청의 값이 아니다)
	for _, key := range []string{"POST /api/v1/secrets/resolve", "POST /internal/variables/inject", "POST /api/v1/oidc/token"} {
		if b := services.bodies[key]; !strings.Contains(b, `"organization_id":"org_ws"`) || !strings.Contains(b, `"project_id":"proj_ws"`) {
			t.Errorf("%s: %s", key, b)
		}
	}
	if !strings.Contains(services.bodies["POST /api/v1/oidc/token"], `"state_key":"organizations/acme/workspaces/w1/state.tfstate"`) {
		t.Errorf("상태 키 세션 태그: %s", services.bodies["POST /api/v1/oidc/token"])
	}
	if *stsFake.got.DurationSeconds != 4200 || *stsFake.got.RoleSessionName != "osi-run-run_1" {
		t.Errorf("STS %+v", stsFake.got)
	}
}

func TestPlanWithoutChangesReleasesEverything(t *testing.T) {
	x, services, rt, _, _, _ := newTestExecutor(t)
	rt.lines = []string{"No changes. Your infrastructure matches the configuration.\n", "___PLAN_JSON_START___\n", `{"resource_changes":[]}` + "\n", "___PLAN_JSON_END___\n"}
	r := plan(x)
	if !r.Success || r.KeepLock {
		t.Fatalf("%+v", r)
	}
	if len(rt.cleaned) != 1 || services.called("DELETE /api/v1/locks/ws1/lock") != 1 {
		t.Errorf("정리 %v, 잠금 해제 %d", rt.cleaned, services.called("DELETE /api/v1/locks/ws1/lock"))
	}
}

func TestPlanWithoutMarkerFails(t *testing.T) {
	x, services, rt, _, _, _ := newTestExecutor(t)
	rt.lines = []string{"Error: boom\n"}
	r := plan(x)
	if r.Success || r.ExitCode != 1 || r.Stderr != "stderr text" || r.Stdout != "Error: boom\n" {
		t.Fatalf("%+v", r)
	}
	if len(rt.cleaned) != 1 || services.called("DELETE /api/v1/locks/ws1/lock") != 1 {
		t.Error("실패한 plan 을 정리하지 않았다")
	}
}

func TestRunFailureMessages(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(*fakeServices, *planRuntime, *fakeSTS)
		want  string
		lock  bool // 잠금을 잡았으니 풀어야 한다
	}{
		{"잠금 충돌", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("POST /api/v1/locks/ws1/lock", 409, `{"detail":"run_other 이 잠금"}`)
		}, "실행 오류 (step=lock_acquire): 워크스페이스 잠금 실패 (이미 잠금 상태): run_other 이 잠금", false},
		{"잠금 오류", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("POST /api/v1/locks/ws1/lock", 503, `{}`)
		}, "실행 오류 (step=lock_acquire): Lock 획득 실패: HTTP 503", false},
		{"워크스페이스 없음", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("GET /api/v1/workspaces/ws1", 404, `{}`)
		}, "실행 오류 (step=fetch_workspace_config): 워크스페이스를 찾을 수 없습니다: ws1", true},
		{"역할 없음", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("GET /api/v1/workspaces/ws1/effective-role-arn", 200, `{"effective_role_arn":null}`)
		}, "실행 오류 (step=credentials): AWS 자격 증명을 받지 못했습니다 (iam_resolution): IAM Role ARN 해석 실패: 워크스페이스 ws1에 IAM Role ARN이 설정되지 않았습니다 (워크스페이스 oidc_role_arn 및 프로젝트 default_role_arn 모두 미설정)", true},
		{"STS 거부", func(_ *fakeServices, _ *planRuntime, f *fakeSTS) {
			f.err = &smithy.GenericAPIError{Code: "AccessDenied", Message: "Not authorized"}
		}, "실행 오류 (step=credentials): AWS 자격 증명을 받지 못했습니다 (sts_assume_role): STS 자격 증명 획득 실패: STS 자격 증명 획득 실패: AccessDenied - Not authorized", true},
		{"세션 길이", func(_ *fakeServices, _ *planRuntime, f *fakeSTS) {
			f.err = &smithy.GenericAPIError{Code: "ValidationError", Message: "The requested DurationSeconds exceeds the MaxSessionDuration set for this role."}
		}, "실행 오류 (step=credentials): AWS 자격 증명을 받지 못했습니다 (sts_assume_role): STS 자격 증명 획득 실패: IAM Role 최대 세션 시간(MaxSessionDuration)이 요청한 4200초보다 짧습니다. role arn:aws:iam::123456789012:role/run 의 MaxSessionDuration 을 4200초 이상으로 올리거나 실행 제한 시간을 줄이세요.", true},
		{"곧 만료", func(_ *fakeServices, _ *planRuntime, f *fakeSTS) {
			f.expiration = time.Now().Add(1000 * time.Second)
		}, "실행 오류 (step=credentials): AWS 자격 증명을 받지 못했습니다 (credential_preflight): AWS 자격 증명이 999초 뒤 만료되어 실행 제한 시간 3600초를 덮지 못합니다. 실행 도중 만료되지 않도록 시작하지 않습니다.", true},
		{"시크릿", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("POST /api/v1/secrets/resolve", 500, `{}`)
		}, "실행 오류 (step=environment): 시크릿·변수를 받지 못했습니다: 시크릿 해석 실패: HTTP 500", true},
		{"변수", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("POST /internal/variables/inject", 404, `{}`)
		}, "실행 오류 (step=environment): 시크릿·변수를 받지 못했습니다: 변수 주입 실패: HTTP 404", true},
		{"백엔드", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("GET /api/v1/admin/backend-settings", 403, `{}`)
		}, "실행 오류 (step=backend): 상태 백엔드 설정을 받지 못했습니다: HTTP 403", true},
		{"저장소 없음", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("GET /internal/workspaces/ws1/vcs-clone-info", 200, `{"vcs_repo_url":""}`)
		}, "실행 오류 (step=vcs): VCS 저장소가 연결되지 않은 워크스페이스는 Run 을 돌릴 수 없습니다. 워크스페이스에 저장소를 연결하세요.", true},
		{"VCS 정보", func(s *fakeServices, _ *planRuntime, _ *fakeSTS) {
			s.set("GET /internal/workspaces/ws1/vcs-clone-info", 200, `[1]`)
		}, "실행 오류 (step=vcs): VCS 정보를 받지 못했습니다: HTTP 200", true},
		{"컨테이너", func(_ *fakeServices, p *planRuntime, _ *fakeSTS) {
			p.createErr = []error{&ContainerError{Msg: "a"}, &ContainerError{Msg: "b"}, &ContainerError{Msg: "Docker 이미지를 찾을 수 없습니다: x"}}
		}, "컨테이너 실행 오류: Docker 이미지를 찾을 수 없습니다: x", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			x, services, rt, stsFake, _, _ := newTestExecutor(t)
			c.setup(services, rt, stsFake)
			r := plan(x)
			if r.Success || r.ErrorMessage != c.want || r.ExitCode != -1 {
				t.Errorf("%q\n원함 %q", r.ErrorMessage, c.want)
			}
			if released := services.called("DELETE /api/v1/locks/ws1/lock"); (released == 1) != c.lock {
				t.Errorf("잠금 해제 %d번", released)
			}
		})
	}
}

func TestCreateRetriesContainerErrors(t *testing.T) {
	x, _, rt, _, _, _ := newTestExecutor(t)
	rt.createErr = []error{&ContainerError{Msg: "a"}, &ContainerError{Msg: "b"}}
	if r := plan(x); !r.Success || len(rt.created) != 1 {
		t.Fatalf("%+v", r)
	}
	x2, _, rt2, _, _, _ := newTestExecutor(t)
	rt2.createErr = []error{errors.New("docker down")}
	if r := plan(x2); r.ErrorMessage != "예기치 않은 오류: docker down" {
		t.Errorf("ContainerError 가 아니면 다시 하지 않는다: %q", r.ErrorMessage)
	}
}

func TestRetainedApply(t *testing.T) {
	x, services, rt, _, _, mr := newTestExecutor(t)
	mr.Set("run_logs:run_1", "plan log\n")
	rt.execOut = "Apply complete! Resources: 1 added.\n"
	r := x.Execute(context.Background(), RunRequest{RunID: "run_1", WorkspaceID: "ws1", Operation: "apply", UserID: "u1", RetainedContainerID: "ctr-plan"})
	if !r.Success || r.Stdout != rt.execOut {
		t.Fatalf("%+v", r)
	}
	if strings.Join(rt.execs[0], " ") != "sh -c tofu apply -no-color -input=false tfplan 2>&1" || rt.execEnv["AWS_SESSION_TOKEN"] != "token" || len(rt.execEnv) != 3 {
		t.Errorf("exec %v %v", rt.execs, rt.execEnv)
	}
	if got, _ := mr.Get("run_logs:run_1"); got != rt.execOut {
		t.Errorf("plan 로그를 지우고 apply 로그만: %q", got)
	}
	if strings.Join(rt.cleaned, ",") != "ctr-plan" || services.called("POST /api/v1/locks/ws1/lock") != 1 || services.called("DELETE /api/v1/locks/ws1/lock") != 1 {
		t.Errorf("정리 %v", rt.cleaned)
	}

	x, services, rt, _, _, _ = newTestExecutor(t)
	rt.execErr = &ContainerError{Msg: "컨테이너가 실행 중이 아님: ctr-plan, status=exited"}
	r = x.Execute(context.Background(), RunRequest{RunID: "run_1", WorkspaceID: "ws1", Operation: "apply", RetainedContainerID: "ctr-plan"})
	if r.Success || r.ErrorMessage != blockedApplyMessage || len(rt.cleaned) != 1 || services.called("DELETE /api/v1/locks/ws1/lock") != 1 {
		t.Errorf("Plan 컨테이너가 없으면 막는다: %+v", r)
	}

	x, services, rt, _, _, _ = newTestExecutor(t)
	services.set("POST /api/v1/locks/ws1/lock", 409, `{"detail":"다른 Run"}`)
	r = x.Execute(context.Background(), RunRequest{RunID: "run_1", WorkspaceID: "ws1", Operation: "apply", RetainedContainerID: "ctr-plan"})
	if r.ErrorMessage != "Retained Pod apply 오류: 워크스페이스 잠금 실패 (이미 잠금 상태): 다른 Run" || services.called("DELETE /api/v1/locks/ws1/lock") != 0 || len(rt.execs) != 0 {
		t.Errorf("다른 Run 이 잠금을 쥐면 적용하지 않는다: %+v", r)
	}
}

func TestPlanTimeout(t *testing.T) {
	x, _, rt, _, _, _ := newTestExecutor(t)
	rt.lines = nil
	block := make(chan struct{})
	t.Cleanup(func() { close(block) })
	x.runtime = &blockingStream{planRuntime: rt, block: block}
	x.cache.set("org_runtime_settings", mustObject(`{"execution_timeout_seconds":0.05}`))
	r := plan(x)
	if r.ErrorMessage != "실행 타임아웃: Plan 실행 타임아웃 (0.05초 초과): ctr-1" {
		t.Errorf("%q", r.ErrorMessage)
	}
}

type blockingStream struct {
	*planRuntime
	block chan struct{}
}

func (b *blockingStream) StreamLogs(ctx context.Context, _ string, _ func(string) bool) error {
	select {
	case <-b.block:
	case <-ctx.Done():
	}
	return nil
}

func mustObject(s string) pyjson.Object {
	v, err := pyjson.Loads([]byte(s))
	if err != nil {
		panic(err)
	}
	return v.(pyjson.Object)
}
