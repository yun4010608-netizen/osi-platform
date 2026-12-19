package execution

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// TestDockerRunEndToEnd 는 실제 Docker 로 Run 을 끝까지 돌린다: git 서버 컨테이너에서 저장소를 받고, OpenTofu 1.13.1 이
// moto S3 에 상태를 두고 plan → (승인) 보존된 Plan 컨테이너에서 apply → 전체 삭제 plan → apply.
// cloud 블록 지우기, 작업 디렉토리, for_each 키의 공백, 정리(컨테이너·볼륨)까지 본다.
// OSI_TEST_DOCKER_HOST(예: unix:///var/run/docker.sock)가 있을 때만 돈다.
func TestDockerRunEndToEnd(t *testing.T) {
	host := os.Getenv("OSI_TEST_DOCKER_HOST")
	if host == "" {
		t.Skip("OSI_TEST_DOCKER_HOST 가 없다")
	}
	ctx := context.Background()
	d, err := newDockerRuntime(host, "")
	if err != nil {
		t.Fatal(err)
	}
	d.installationID = "go-test"
	tag := fmt.Sprintf("%d", time.Now().UnixNano()%1_000_000)

	// moto (S3 상태) — 호스트에서 버킷을 만들려고 루프백 포트를 연다
	moto := startContainer(t, d, "osi-gotest-moto-"+tag, map[string]any{"Image": "motoserver/moto:5.0.28",
		"ExposedPorts": map[string]any{"5000/tcp": map[string]any{}},
		"HostConfig":   map[string]any{"PortBindings": map[string]any{"5000/tcp": []map[string]string{{"HostIp": "127.0.0.1", "HostPort": ""}}}}})
	motoIP, motoPort := inspectAddr(t, d, moto)
	waitHTTP(t, "http://127.0.0.1:"+motoPort+"/moto-api/")
	req, _ := http.NewRequest("PUT", "http://127.0.0.1:"+motoPort+"/state", nil)
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("버킷: %v %v", resp, err)
	}

	// git 서버: 저장소(aws/ops 에 tf, cloud 블록 포함)를 만들고 git 프로토콜로 연다. 이미지에 git daemon 이 없어
	// nc 가 연결마다 요청 머리(pkt-line 하나)를 버리고 git upload-pack 에 넘긴다
	repoScript := `set -e
mkdir -p /srv/repo/aws/ops && cd /srv/repo && git init -q -b main
cat > aws/ops/main.tf <<'TF'
terraform {
  cloud {
    organization = "acme"
    workspaces {
      name = "w1"
    }
  }
}
resource "terraform_data" "x" {
  for_each = toset(["k 1", "k2"])
  input    = each.key
}
output "keys" {
  value = sort([for k, v in terraform_data.x : v.input])
}
TF
git add . && git -c user.email=t@e -c user.name=t commit -qm init
printf '#!/bin/sh\nlen=$(dd bs=1 count=4 2>/dev/null)\ndd bs=1 count=$((0x$len - 4)) of=/dev/null 2>/dev/null\nexec git upload-pack --strict /srv/repo/.git\n' > /upload.sh
chmod +x /upload.sh
exec nc -lk -p 9418 -e /upload.sh`
	gitd := startContainer(t, d, "osi-gotest-git-"+tag, map[string]any{"Image": defaultGitImage, "Entrypoint": []string{"sh", "-c", repoScript}})
	gitIP, _ := inspectAddr(t, d, gitd)
	for i := 0; ; i++ {
		if r, err := d.ExecCommand(ctx, gitd, []string{"git", "ls-remote", "git://127.0.0.1/repo"}, 10*time.Second, nil, nil); err == nil && r.ExitCode == 0 {
			break
		}
		if i == 30 {
			t.Fatal("git 서버가 뜨지 않았다")
		}
		time.Sleep(time.Second)
	}
	repoURL := "git://" + gitIP + "/repo"

	services, srv := newFakeServices(t)
	services.set("GET /api/v1/workspaces/ws1", 200, `{"organization_id":"o","project_id":"p","name":"w1","organization_name":"acme","opentofu_version":"1.13.1","working_directory":"aws/ops"}`)
	services.set("GET /api/v1/admin/backend-settings", 200, `{"s3_bucket":"state","s3_region":"us-east-1","s3_endpoint_url":"http://`+motoIP+`:5000"}`)
	services.set("GET /internal/workspaces/ws1/vcs-clone-info", 200, `{"vcs_repo_url":"`+repoURL+`","vcs_branch":"main"}`)
	services.set("GET /api/v1/org/runtime-settings", 200, `{"execution_timeout_seconds":600,"container_memory_limit_mb":512}`)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	store := &fakeStore{runs: map[string]*runRecord{}}
	x := &executor{http: newServiceClient(), retryBackoff: time.Millisecond, lockManagerURL: srv.URL, workspaceURL: srv.URL,
		opentofuImage: "ghcr.io/opentofu/opentofu", cpuLimit: 1, memoryLimitMB: 512, timeoutSeconds: 600, awsMarginSeconds: 600,
		creationRetries: 1, creationRetryDelay: time.Second, planPollInterval: 5 * time.Second,
		cache: &settingsCache{ttl: time.Minute, store: map[string]cached{}},
		creds: &credentials{workspaceURL: srv.URL, oidcURL: srv.URL, secretURL: srv.URL, http: &http.Client{Timeout: 10 * time.Second},
			sts: &fakeSTS{expiration: time.Now().Add(3 * time.Hour)}, now: time.Now},
		runtime: d, redis: rdb, store: store, log: slog.New(slog.NewTextHandler(io.Discard, nil)), now: time.Now}
	services.set("POST /api/v1/secrets/resolve", 200, `{}`)
	services.set("POST /internal/variables/inject", 200, `{"env_vars":{}}`)

	run := func(id, op, container string) RunResult {
		store.runs[id] = &runRecord{Status: "running"}
		t.Cleanup(func() { d.CleanupRun(context.Background(), id) })
		r := x.Execute(ctx, RunRequest{RunID: id, WorkspaceID: "ws1", Operation: op, RetainedContainerID: container})
		t.Logf("%s %s: success=%v keep=%v error=%q\n%s", id, op, r.Success, r.KeepLock, r.ErrorMessage, tail(r.Stdout, 1500))
		return r
	}

	planID := "run_plan_" + tag
	p := run(planID, "plan", "")
	if !p.Success || !p.KeepLock || !strings.Contains(p.Stdout, "Plan: 2 to add") || !strings.Contains(p.Stdout, planJSONEnd) {
		t.Fatal("plan")
	}
	planContainer := store.runs[planID].ContainerID
	if running(t, d, planContainer) != "running" {
		t.Fatal("승인을 기다리는 Plan 컨테이너가 살아 있지 않다")
	}
	if sum, err := ParsePlan(p.Stdout); err != nil || sum.Additions != 2 {
		t.Fatalf("plan 요약 %+v %v", sum, err)
	}
	a := run(planID, "apply", planContainer)
	if !a.Success || !strings.Contains(a.Stdout, "Apply complete! Resources: 2 added") {
		t.Fatal("apply")
	}
	if status := running(t, d, planContainer); status != "gone" {
		t.Errorf("apply 뒤 Plan 컨테이너: %s", status)
	}
	if volumeExists(t, d, volumeName(planID)) {
		t.Error("apply 뒤 볼륨이 남았다")
	}
	readState := func() string { // moto 안의 boto3 로 읽는다 (서명 없는 GET 은 빈 본문)
		r, err := d.ExecCommand(ctx, moto, []string{"python3", "-c", "import boto3; print(boto3.client('s3', endpoint_url='http://127.0.0.1:5000', " +
			"region_name='us-east-1', aws_access_key_id='t', aws_secret_access_key='t').get_object(Bucket='state', " +
			"Key='organizations/acme/workspaces/w1/state.tfstate')['Body'].read().decode())"}, 30*time.Second, nil, nil)
		if err != nil || r.ExitCode != 0 {
			t.Fatalf("상태 읽기 %v %s", err, r.ExecStdout)
		}
		return r.ExecStdout
	}
	if state := readState(); !strings.Contains(state, `"k 1"`) {
		t.Fatalf("상태 %s", tail(state, 500))
	}

	// 바뀐 것이 없는 plan 은 컨테이너·볼륨을 바로 지운다
	noop := run("run_noop_"+tag, "plan", "")
	if !noop.Success || noop.KeepLock || running(t, d, store.runs["run_noop_"+tag].ContainerID) != "gone" || volumeExists(t, d, volumeName("run_noop_"+tag)) {
		t.Error("바뀐 것 없는 plan 의 정리")
	}
	destroyID := "run_destroy_" + tag
	dp := run(destroyID, "destroy_plan", "")
	if !dp.Success || !dp.KeepLock || !strings.Contains(dp.Stdout, "Plan: 0 to add, 0 to change, 2 to destroy") {
		t.Fatal("destroy plan")
	}
	destroyContainer := store.runs[destroyID].ContainerID
	da := run(destroyID, "destroy", destroyContainer)
	if !da.Success || !strings.Contains(da.Stdout, "2 destroyed") {
		t.Fatal("destroy")
	}
	// 대상 지정 삭제는 output 을 남긴다 (Python 과 같다): 리소스만 본다
	if state := readState(); !strings.Contains(state, `"resources":[]`) {
		t.Errorf("삭제 뒤 상태 %s", tail(state, 500))
	}

	// 받을 수 없는 저장소: clone 실패 메시지, 볼륨 남지 않음
	services.set("GET /internal/workspaces/ws1/vcs-clone-info", 200, `{"vcs_repo_url":"git://`+gitIP+`:1/repo","vcs_branch":"main"}`)
	bad := run("run_bad_"+tag, "plan", "")
	if !strings.HasPrefix(bad.ErrorMessage, "컨테이너 실행 오류: 저장소를 받지 못했습니다 (git exit 128): Cloning into '/workspace'...") ||
		volumeExists(t, d, volumeName("run_bad_"+tag)) {
		t.Errorf("clone 실패: %q", bad.ErrorMessage)
	}
}

func startContainer(t *testing.T, d *dockerRuntime, name string, spec map[string]any) string {
	t.Helper()
	ctx := context.Background()
	if _, ok := spec["Labels"]; !ok {
		spec["Labels"] = map[string]string{"osi-gotest": "true"}
	}
	id, err := d.run(ctx, name, spec)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.removeContainer(context.Background(), id) })
	return id
}

func inspectAddr(t *testing.T, d *dockerRuntime, id string) (ip, hostPort string) {
	t.Helper()
	var info struct {
		NetworkSettings struct {
			IPAddress string
			Ports     map[string][]struct{ HostPort string }
			Networks  map[string]struct{ IPAddress string }
		}
	}
	if err := d.do(context.Background(), "GET", "/containers/"+id+"/json", nil, nil, &info); err != nil {
		t.Fatal(err)
	}
	ip = info.NetworkSettings.IPAddress
	if ip == "" {
		ip = info.NetworkSettings.Networks["bridge"].IPAddress
	}
	if p := info.NetworkSettings.Ports["5000/tcp"]; len(p) > 0 {
		hostPort = p[0].HostPort
	}
	return ip, hostPort
}

func running(t *testing.T, d *dockerRuntime, id string) string {
	var info struct{ State struct{ Status string } }
	if err := d.do(context.Background(), "GET", "/containers/"+id+"/json", nil, nil, &info); err != nil {
		if notFound(err) {
			return "gone"
		}
		t.Fatal(err)
	}
	return info.State.Status
}

func volumeExists(t *testing.T, d *dockerRuntime, name string) bool {
	err := d.do(context.Background(), "GET", "/volumes/"+url.PathEscape(name), nil, nil, nil)
	if notFound(err) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	return true
}

func waitHTTP(t *testing.T, target string) {
	for range 60 {
		if resp, err := http.Get(target); err == nil {
			resp.Body.Close()
			return
		}
		time.Sleep(time.Second)
	}
	t.Fatalf("뜨지 않았다: %s", target)
}

func get(t *testing.T, target string) string {
	resp, err := http.Get(target)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return string(data)
}

func tail(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
