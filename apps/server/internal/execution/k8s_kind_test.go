package execution

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/yaml"
)

// TestK8sRunEndToEnd 는 실제 Kubernetes(kind)로 Run 을 끝까지 돌린다: 클러스터 안의 시험용 git 서버에서 저장소를 받는 init 컨테이너,
// root 가 아닌 읽기 전용 Pod 에서 OpenTofu 1.13.1, 클러스터 안의 moto S3 상태로 plan → 승인 뒤 보존된 Pod 에 exec 로 apply(자격 증명은 stdin)
// → 전체 삭제 plan → apply. Job·환경 Secret 정리, 남은 리소스 목록, run-id 로 지우기까지 본다. 시험마다 네임스페이스를 만들고 지운다.
// OSI_TEST_KUBE_CONTEXT(kubeconfig 의 컨텍스트, 예: kind-osi-verify)가 있을 때만 돈다.
func TestK8sRunEndToEnd(t *testing.T) {
	kubeContext := os.Getenv("OSI_TEST_KUBE_CONTEXT")
	if kubeContext == "" {
		t.Skip("OSI_TEST_KUBE_CONTEXT 가 없다")
	}
	ctx := context.Background()
	cfg, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(clientcmd.NewDefaultClientConfigLoadingRules(),
		&clientcmd.ConfigOverrides{CurrentContext: kubeContext}).ClientConfig()
	if err != nil {
		t.Fatal(err)
	}
	client, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ns := fmt.Sprintf("osi-gotest-%d", time.Now().Unix()%1_000_000)
	if _, err := client.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("실패해서 네임스페이스를 남긴다: %s", ns)
			return
		}
		client.CoreV1().Namespaces().Delete(context.Background(), ns, metav1.DeleteOptions{})
	})
	// 실행 엔진은 저장소의 Role(deploy/k8s/base/runs-rbac.yaml) 권한으로만 다룬다: 그 Role 을 이 네임스페이스에 두고 서비스 계정으로 행세한다
	manifest, err := os.ReadFile("../../../../deploy/k8s/base/runs-rbac.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var role rbacv1.Role
	if err := yaml.Unmarshal([]byte(strings.Split(string(manifest), "\n---\n")[0]), &role); err != nil || role.Name != "osi-run-launcher" {
		t.Fatalf("Role 을 읽지 못했다: %v", err)
	}
	role.Namespace, role.ResourceVersion = ns, ""
	if _, err := client.RbacV1().Roles(ns).Create(ctx, &role, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CoreV1().ServiceAccounts(ns).Create(ctx, &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Name: "osi-server"}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	if _, err := client.RbacV1().RoleBindings(ns).Create(ctx, &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "osi-run-launcher"},
		RoleRef:  rbacv1.RoleRef{APIGroup: "rbac.authorization.k8s.io", Kind: "Role", Name: "osi-run-launcher"},
		Subjects: []rbacv1.Subject{{Kind: "ServiceAccount", Name: "osi-server", Namespace: ns}}}, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	limited := rest.CopyConfig(cfg)
	limited.Impersonate = rest.ImpersonationConfig{UserName: "system:serviceaccount:" + ns + ":osi-server"}
	limitedClient, err := kubernetes.NewForConfig(limited)
	if err != nil {
		t.Fatal(err)
	}
	r := &k8sRuntime{client: limitedClient, config: limited, namespace: ns, gitImage: defaultGitImage, installationID: "go-test", pollInterval: 2 * time.Second}
	admin := &k8sRuntime{client: client, config: cfg, namespace: ns}

	service := func(name string, port int32, container corev1.Container) {
		labels := map[string]string{"app": name}
		if _, err := client.CoreV1().Pods(ns).Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels},
			// Service 이름으로 들어가는 환경 변수(MOTO_PORT=tcp://…)가 moto 설정과 겹치지 않게 (Run Pod 도 끈다)
			Spec: corev1.PodSpec{Containers: []corev1.Container{container}, EnableServiceLinks: new(bool)}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
		if _, err := client.CoreV1().Services(ns).Create(ctx, &corev1.Service{ObjectMeta: metav1.ObjectMeta{Name: name},
			Spec: corev1.ServiceSpec{Selector: labels, Ports: []corev1.ServicePort{{Port: port, TargetPort: intstr.FromInt32(port)}}}}, metav1.CreateOptions{}); err != nil {
			t.Fatal(err)
		}
	}
	// Host 가 moto.<ns>.svc 이면 moto 는 첫 부분을 버킷 이름으로 읽는다 (virtual-host): 경로 방식만 쓰게 한다
	service("moto", 5000, corev1.Container{Name: "opentofu", Image: "motoserver/moto:5.0.28",
		Env: []corev1.EnvVar{{Name: "S3_IGNORE_SUBDOMAIN_BUCKETNAME", Value: "true"}}})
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
TF
git add . && git -c user.email=t@e -c user.name=t commit -qm init
printf '#!/bin/sh\nlen=$(dd bs=1 count=4 2>/dev/null)\ndd bs=1 count=$((0x$len - 4)) of=/dev/null 2>/dev/null\nexec git upload-pack --strict /srv/repo/.git\n' > /upload.sh
chmod +x /upload.sh
exec nc -lk -p 9418 -e /upload.sh`
	service("git", 9418, corev1.Container{Name: "opentofu", Image: defaultGitImage, Command: []string{"sh", "-c", repoScript}})
	waitRunning := func(pod string) {
		for i := 0; i < 180; i++ {
			p, err := client.CoreV1().Pods(ns).Get(ctx, pod, metav1.GetOptions{})
			if err == nil && p.Status.Phase == corev1.PodRunning {
				return
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("%s 가 뜨지 않았다", pod)
	}
	waitRunning("moto")
	waitRunning("git")
	run := func(pod string, command ...string) string {
		var out, errOut bytes.Buffer
		var code int
		var err error
		for i := 0; i < 30; i++ {
			out.Reset()
			errOut.Reset()
			code, err = admin.exec(ctx, pod, "opentofu", command, "", &out, &errOut, time.Minute)
			if err == nil && code == 0 {
				return out.String()
			}
			time.Sleep(time.Second)
		}
		t.Fatalf("%s %v: code=%d err=%v %s %s", pod, command, code, err, out.String(), errOut.String())
		return ""
	}
	boto := "import boto3; s3 = boto3.client('s3', endpoint_url='http://127.0.0.1:5000', region_name='us-east-1', aws_access_key_id='t', aws_secret_access_key='t'); "
	run("moto", "python3", "-c", boto+"s3.create_bucket(Bucket='state')")
	run("git", "git", "ls-remote", "git://127.0.0.1/repo")

	services, srv := newFakeServices(t)
	services.set("GET /api/v1/workspaces/ws1", 200, `{"organization_id":"o","project_id":"p","name":"w1","organization_name":"acme","opentofu_version":"1.13.1","working_directory":"aws/ops"}`)
	services.set("GET /api/v1/admin/backend-settings", 200, `{"s3_bucket":"state","s3_region":"us-east-1","s3_endpoint_url":"http://moto.`+ns+`.svc:5000"}`)
	services.set("GET /internal/workspaces/ws1/vcs-clone-info", 200, `{"vcs_repo_url":"git://git.`+ns+`.svc/repo","vcs_branch":"main"}`)
	services.set("GET /api/v1/org/runtime-settings", 200, `{"execution_timeout_seconds":900,"container_memory_limit_mb":512,"container_cpu_limit":1}`)
	services.set("POST /api/v1/secrets/resolve", 200, `{"TF_VAR_unused":"s"}`)
	services.set("POST /internal/variables/inject", 200, `{"env_vars":{}}`)
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()
	store := &fakeStore{runs: map[string]*runRecord{}}
	x := &executor{http: newServiceClient(), retryBackoff: time.Millisecond, lockManagerURL: srv.URL, workspaceURL: srv.URL,
		opentofuImage: "ghcr.io/opentofu/opentofu", cpuLimit: 1, memoryLimitMB: 512, timeoutSeconds: 900, awsMarginSeconds: 600,
		creationRetries: 1, creationRetryDelay: time.Second, planPollInterval: 5 * time.Second,
		cache: &settingsCache{ttl: time.Minute, store: map[string]cached{}},
		creds: &credentials{workspaceURL: srv.URL, oidcURL: srv.URL, secretURL: srv.URL, http: &http.Client{Timeout: 10 * time.Second},
			sts: &fakeSTS{expiration: time.Now().Add(3 * time.Hour)}, now: time.Now},
		runtime: r, redis: rdb, store: store, log: slog.New(slog.NewTextHandler(io.Discard, nil)), now: time.Now}
	execute := func(id, op, container string) RunResult {
		store.runs[id] = &runRecord{Status: "running"}
		res := x.Execute(ctx, RunRequest{RunID: id, WorkspaceID: "ws1", Operation: op, RetainedContainerID: container})
		t.Logf("%s %s: success=%v keep=%v error=%q\n%s", id, op, res.Success, res.KeepLock, res.ErrorMessage, tail(res.Stdout, 1200))
		return res
	}
	jobs := func() int {
		list, _ := client.BatchV1().Jobs(ns).List(ctx, metav1.ListOptions{LabelSelector: "app=osi-platform"})
		running := 0
		for _, j := range list.Items {
			if j.DeletionTimestamp == nil {
				running++
			}
		}
		return running
	}
	secretExists := func(job string) bool {
		_, err := client.CoreV1().Secrets(ns).Get(ctx, envSecretName(job), metav1.GetOptions{})
		return err == nil
	}

	p := execute("run_plan_1", "plan", "")
	planJob := store.runs["run_plan_1"].ContainerID
	if !p.Success || !p.KeepLock || !strings.Contains(p.Stdout, "Plan: 2 to add") || planJob != "osi-run-run-plan-1" {
		t.Fatal("plan")
	}
	if !secretExists(planJob) {
		t.Error("승인을 기다리는 Job 의 환경 Secret 이 없다")
	}
	if found, err := r.ListRunResources(ctx); err != nil || !found["run_plan_1"].Ours {
		t.Errorf("남은 리소스 목록 %v %v", found, err)
	}
	a := execute("run_plan_1", "apply", planJob)
	if !a.Success || !strings.Contains(a.Stdout, "Apply complete! Resources: 2 added") {
		t.Fatal("apply")
	}
	state := run("moto", "python3", "-c", boto+"print(s3.get_object(Bucket='state', Key='organizations/acme/workspaces/w1/state.tfstate')['Body'].read().decode())")
	if !strings.Contains(state, `"k 1"`) {
		t.Fatalf("상태 %s", tail(state, 400))
	}
	d := execute("run_destroy_1", "destroy_plan", "")
	if !d.Success || !strings.Contains(d.Stdout, "2 to destroy") {
		t.Fatal("destroy plan")
	}
	da := execute("run_destroy_1", "destroy", store.runs["run_destroy_1"].ContainerID)
	if !da.Success || !strings.Contains(da.Stdout, "2 destroyed") {
		t.Fatal("destroy")
	}
	time.Sleep(3 * time.Second)
	if n := jobs(); n != 0 {
		t.Errorf("끝난 뒤 Job %d개가 남았다", n)
	}
	if secretExists(planJob) || secretExists("osi-run-run-destroy-1") {
		t.Error("끝난 뒤 환경 Secret 이 남았다")
	}

	// Job 만들기 직전에 죽은 것처럼 Secret 만 남기고 run-id 로 지운다
	if err := r.replaceSecret(ctx, r.buildSecret(ContainerConfig{RunID: "run_left", Env: map[string]*string{}}, "osi-run-run-left")); err != nil {
		t.Fatal(err)
	}
	if found, _ := r.ListRunResources(ctx); !found["run_left"].Ours {
		t.Error("Secret 만 남은 Run 이 목록에 없다")
	}
	if err := r.CleanupRun(ctx, "run_left"); err != nil || secretExists("osi-run-run-left") {
		t.Errorf("run-id 로 지우기 %v", err)
	}
}
