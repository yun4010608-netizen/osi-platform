package execution

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/tools/remotecommand"
	"k8s.io/client-go/util/exec"
)

// Kubernetes 런타임 (Python execution/services/k8s_client.py, 운영). Run 마다 Job 하나(init 컨테이너가 저장소를 받고
// opentofu 컨테이너가 돈다)와 환경 Secret 하나를 만든다. Run Pod 는 사용자 코드를 돌리므로 root 가 아니고, 권한 상승·capability 가
// 없고, 서비스 계정 토큰을 받지 않는다. 쓰는 곳은 /workspace(저장소)·/tmp(HOME) 두 emptyDir 뿐이다.

const (
	runUID             = 65532
	k8sTTLAfterFinish  = 120
	k8sPollInterval    = 5 * time.Second
	k8sDeleteWaitLimit = 30 * time.Second
)

var envNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func envSecretName(jobName string) string { return jobName + "-env" }

type k8sRuntime struct {
	client         kubernetes.Interface
	config         *rest.Config
	initErr        error // 클라이언트를 만들지 못했으면 모든 호출이 ContainerError (Python 은 첫 호출에서 만든다)
	namespace      string
	gitImage       string
	installationID string
	pollInterval   time.Duration
}

// newK8sRuntime 은 클러스터 안이면 서비스 계정으로, 밖이면 kubeconfig(KUBECONFIG·~/.kube/config)로 붙는다.
func newK8sRuntime(namespace, gitImage string) *k8sRuntime {
	r := &k8sRuntime{namespace: namespace, gitImage: gitImage, pollInterval: k8sPollInterval}
	if r.gitImage == "" {
		r.gitImage = defaultGitImage
	}
	cfg, err := rest.InClusterConfig()
	if err != nil {
		cfg, err = clientcmd.NewNonInteractiveDeferredLoadingClientConfig(clientcmd.NewDefaultClientConfigLoadingRules(), nil).ClientConfig()
	}
	if err == nil {
		r.config = cfg
		r.client, err = kubernetes.NewForConfig(cfg)
	}
	if err != nil {
		r.initErr = &ContainerError{Msg: "Kubernetes 클라이언트 초기화 실패: " + err.Error()}
	}
	return r
}

func (r *k8sRuntime) labels(c ContainerConfig) map[string]string {
	or := func(v string) string {
		if v == "" {
			return "unknown"
		}
		return v
	}
	l := map[string]string{"app": "osi-platform", "component": "execution-engine", "run-id": or(c.RunID), "workspace-id": or(c.WorkspaceID)}
	if r.installationID != "" {
		l[installationLabel] = r.installationID
	}
	return l
}

func k8sJobName(runID string) string {
	name := containerPrefix + "-" + runID
	if runID == "" {
		name = fmt.Sprintf("%s-%d", containerPrefix, time.Now().Unix())
	}
	if len(name) > 63 {
		name = name[:63]
	}
	return strings.ReplaceAll(strings.ToLower(name), "_", "-")
}

func quantity(v any, suffix string) resource.Quantity {
	q, err := resource.ParseQuantity(pyStr(v) + suffix)
	if err != nil {
		return resource.Quantity{}
	}
	return q
}

// buildJob 은 Run Job 이다 (Python _build_job_manifest).
func (r *k8sRuntime) buildJob(c ContainerConfig) *batchv1.Job {
	name := k8sJobName(c.RunID)
	labels := r.labels(c)
	secret := envSecretName(name)
	plainEnv := []corev1.EnvVar{{Name: "HOME", Value: "/tmp"}, {Name: "TMPDIR", Value: "/tmp"},
		{Name: "GIT_CONFIG_COUNT", Value: "1"}, {Name: "GIT_CONFIG_KEY_0", Value: "safe.directory"}, {Name: "GIT_CONFIG_VALUE_0", Value: "/workspace"}}
	mounts := []corev1.VolumeMount{{Name: "workspace", MountPath: "/workspace"}, {Name: "tmp", MountPath: "/tmp"}}
	f, t := false, true
	security := &corev1.SecurityContext{AllowPrivilegeEscalation: &f, ReadOnlyRootFilesystem: &t,
		Capabilities: &corev1.Capabilities{Drop: []corev1.Capability{"ALL"}}}
	var initContainers []corev1.Container
	if c.VCSRepoURL != "" {
		command, cloneEnv := gitCloneSpec(c)
		var env []corev1.EnvVar
		for _, k := range []string{"GIT_URL", "GIT_BRANCH", "GIT_TERMINAL_PROMPT", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0"} {
			env = append(env, corev1.EnvVar{Name: k, Value: *cloneEnv[k]})
		}
		if _, ok := cloneEnv["GIT_TOKEN"]; ok { // 토큰은 Secret 에서
			env = append(env, corev1.EnvVar{Name: "GIT_TOKEN", ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: secret}, Key: vcsTokenEnv}}})
		}
		for _, e := range plainEnv {
			if _, ok := cloneEnv[e.Name]; !ok {
				env = append(env, e)
			}
		}
		initContainers = append(initContainers, corev1.Container{Name: "git-clone", Image: r.gitImage, Command: command, Env: env,
			VolumeMounts: mounts, SecurityContext: security, Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("128Mi")},
				Limits:   corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("500m"), corev1.ResourceMemory: resource.MustParse("512Mi")}}})
	}
	deadline, _ := pyIntValue(c.TimeoutSeconds)
	deadline64 := int64(deadline)
	ttl, backoff, grace := int32(k8sTTLAfterFinish), int32(0), int64(60)
	uid := int64(runUID)
	return &batchv1.Job{
		TypeMeta:   metav1.TypeMeta{APIVersion: "batch/v1", Kind: "Job"},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: r.namespace, Labels: labels},
		Spec: batchv1.JobSpec{BackoffLimit: &backoff, ActiveDeadlineSeconds: &deadline64, TTLSecondsAfterFinished: &ttl,
			Template: corev1.PodTemplateSpec{
				// Karpenter·EKS Auto Mode 가 실행 중(또는 승인을 기다리며 sleep 중)인 Pod 의 노드를 정리하지 못하게 한다
				ObjectMeta: metav1.ObjectMeta{Labels: labels, Annotations: map[string]string{"karpenter.sh/do-not-disrupt": "true"}},
				Spec: corev1.PodSpec{InitContainers: initContainers,
					Containers: []corev1.Container{{Name: "opentofu", Image: c.Image, Command: c.Command, Env: plainEnv,
						EnvFrom: []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: secret}}}},
						Resources: corev1.ResourceRequirements{
							Limits:   corev1.ResourceList{corev1.ResourceCPU: quantity(c.CPULimit, ""), corev1.ResourceMemory: quantity(c.MemoryLimitMB, "Mi")},
							Requests: corev1.ResourceList{corev1.ResourceCPU: quantity(c.CPURequest, ""), corev1.ResourceMemory: quantity(c.MemoryRequestMB, "Mi")}},
						VolumeMounts: mounts, WorkingDir: workspaceDir(c.WorkspacePath), SecurityContext: security}},
					Volumes: []corev1.Volume{{Name: "workspace", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}},
						{Name: "tmp", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}},
					RestartPolicy: corev1.RestartPolicyNever, TerminationGracePeriodSeconds: &grace,
					AutomountServiceAccountToken: &f, EnableServiceLinks: &f,
					SecurityContext: &corev1.PodSecurityContext{RunAsNonRoot: &t, RunAsUser: &uid, RunAsGroup: &uid, FSGroup: &uid,
						SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}}}}}}
}

// buildSecret 은 Run 환경 변수(AWS 임시 자격 증명·시크릿·변수)와 저장소 토큰을 담는 Secret 이다 (Pod spec 의 env 는 읽을 수 있으면 보인다).
// 라벨은 Job 과 같다: Job 을 만들기 전에 죽어 Secret 만 남아도 남은 리소스 정리가 run-id 로 찾는다.
// shortcut: 값이 없는(null) 변수는 넣지 않는다 (Python 은 Secret 을 만들지 못해 Run 이 실패한다).
func (r *k8sRuntime) buildSecret(c ContainerConfig, jobName string) *corev1.Secret {
	data := map[string]string{}
	for k, v := range c.Env {
		if v != nil {
			data[k] = *v
		}
	}
	if _, ok := data[vcsTokenEnv]; !ok && c.VCSToken != "" {
		data[vcsTokenEnv] = c.VCSToken
	}
	return &corev1.Secret{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "Secret"},
		ObjectMeta: metav1.ObjectMeta{Name: envSecretName(jobName), Namespace: r.namespace, Labels: r.labels(c)},
		Type:       corev1.SecretTypeOpaque, StringData: data}
}

// Create 는 환경 Secret 과 Job 을 만들고 Job 이름을 준다. 같은 이름이 남아 있으면 지우고 한 번 다시 만든다.
func (r *k8sRuntime) Create(ctx context.Context, c ContainerConfig) (string, error) {
	if r.initErr != nil {
		return "", r.initErr
	}
	job := r.buildJob(c)
	secretName := envSecretName(job.Name)
	// Secret 이 먼저 있어야 Pod 가 바로 뜬다
	if err := r.replaceSecret(ctx, r.buildSecret(c, job.Name)); err != nil {
		return "", err
	}
	created, err := r.createJob(ctx, job)
	if err != nil {
		if derr := r.deleteSecret(context.WithoutCancel(ctx), secretName); derr != nil {
			r.warn("Job 생성 실패 뒤 Secret 정리 실패: name=%s, error=%v", secretName, derr)
		}
		return "", err
	}
	// Secret 의 owner 를 Job 으로: Job 이 TTL·삭제로 사라지면 Secret 도 지워진다 (실패해도 정리 때 이름·라벨로 지운다)
	patch := fmt.Sprintf(`{"metadata":{"ownerReferences":[{"apiVersion":"batch/v1","kind":"Job","name":%q,"uid":%q}]}}`, created.Name, created.UID)
	if _, err := r.client.CoreV1().Secrets(r.namespace).Patch(ctx, secretName, types.StrategicMergePatchType, []byte(patch), metav1.PatchOptions{}); err != nil {
		r.warn("Run 환경 Secret owner 지정 실패 (정리 때 지운다): name=%s, error=%v", secretName, err)
	}
	return job.Name, nil
}

func (r *k8sRuntime) warn(format string, args ...any) {
	_ = fmt.Sprintf(format, args...) // shortcut: 런타임은 로거를 받지 않는다. 실패는 부르는 쪽 결과로 드러난다
}

// replaceSecret 은 Secret 을 만든다. 남아 있으면(같은 Run 의 재생성) 덮지 않고 지우고 만든다: 남은 것은 옛 Job 을 owner 로
// 가리켜 옛 Job 을 지울 때 새 값까지 지워진다.
func (r *k8sRuntime) replaceSecret(ctx context.Context, s *corev1.Secret) error {
	secrets := r.client.CoreV1().Secrets(r.namespace)
	_, err := secrets.Create(ctx, s, metav1.CreateOptions{})
	if err == nil {
		return nil
	}
	if !apierrors.IsAlreadyExists(err) {
		return &ContainerError{Msg: "Run 환경 Secret 생성 실패: " + err.Error()}
	}
	if err := r.deleteSecret(ctx, s.Name); err != nil {
		return &ContainerError{Msg: "Run 환경 Secret 생성 실패: " + err.Error()}
	}
	if _, err := secrets.Create(ctx, s, metav1.CreateOptions{}); err != nil {
		return &ContainerError{Msg: "Run 환경 Secret 생성 실패(남은 Secret 정리 후): " + err.Error()}
	}
	return nil
}

func (r *k8sRuntime) deleteSecret(ctx context.Context, name string) error {
	err := r.client.CoreV1().Secrets(r.namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if apierrors.IsNotFound(err) {
		return nil
	}
	return err
}

// createJob 은 Job 을 만든다. 같은 이름이 있으면(retained Plan Pod 가 남은 채 다시 만들 때) Foreground 로 지워 사라질 때까지 기다린 뒤 한 번 다시.
func (r *k8sRuntime) createJob(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error) {
	jobs := r.client.BatchV1().Jobs(r.namespace)
	created, err := jobs.Create(ctx, job, metav1.CreateOptions{})
	if err == nil {
		return created, nil
	}
	if !apierrors.IsAlreadyExists(err) {
		return nil, &ContainerError{Msg: "K8s Job 생성 실패: " + err.Error()}
	}
	foreground, zero := metav1.DeletePropagationForeground, int64(0)
	if err := jobs.Delete(ctx, job.Name, metav1.DeleteOptions{PropagationPolicy: &foreground, GracePeriodSeconds: &zero}); err == nil || apierrors.IsNotFound(err) {
		deadline := time.Now().Add(k8sDeleteWaitLimit)
		for time.Now().Before(deadline) {
			if _, err := jobs.Get(ctx, job.Name, metav1.GetOptions{}); apierrors.IsNotFound(err) || (err != nil && !apierrors.IsNotFound(err)) {
				break
			}
			if !sleep(ctx, 2*time.Second) {
				break
			}
		}
	}
	created, err = jobs.Create(ctx, job, metav1.CreateOptions{})
	if err != nil {
		return nil, &ContainerError{Msg: "K8s Job 생성 실패(잔존 Job 정리 후 재시도): " + err.Error()}
	}
	return created, nil
}

// WaitForCompletion 은 Job 이 끝나기를 5초마다 본다. Job 이 사라졌으면(EKS Auto Mode 는 완료 직후 지울 수 있다) 끝난 것으로 본다.
func (r *k8sRuntime) WaitForCompletion(ctx context.Context, id string, timeout any) (WaitResult, error) {
	if r.initErr != nil {
		return WaitResult{}, r.initErr
	}
	jobs := r.client.BatchV1().Jobs(r.namespace)
	started := time.Now()
	limit := seconds(timeout)
	fail := func(err error) (WaitResult, error) {
		return WaitResult{}, &ContainerError{Msg: "K8s Job 상태 조회 실패: " + err.Error()}
	}
	for {
		if time.Since(started) > limit {
			return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("K8s Job 실행 타임아웃 (%s초 초과): %s", pyStr(timeout), id), Timeout: true}
		}
		job, err := jobs.Get(ctx, id, metav1.GetOptions{})
		if apierrors.IsNotFound(err) {
			return WaitResult{ExitCode: 0, JobVanished: true}, nil
		}
		if err != nil {
			return fail(err)
		}
		for _, c := range job.Status.Conditions {
			if c.Type == batchv1.JobComplete && c.Status == corev1.ConditionTrue {
				return WaitResult{ExitCode: 0}, nil
			}
			if c.Type == batchv1.JobFailed && c.Status == corev1.ConditionTrue {
				if c.Reason == "DeadlineExceeded" {
					return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("K8s Job 실행 타임아웃 (%s초 초과): %s", pyStr(timeout), id), Timeout: true}
				}
				return WaitResult{ExitCode: 1}, nil
			}
		}
		if len(job.Status.Conditions) == 0 || !anyTerminal(job.Status.Conditions) {
			s := job.Status
			switch {
			case s.Succeeded > 0:
				return WaitResult{ExitCode: 0}, nil
			case s.Failed > 0 && s.Active == 0:
				return WaitResult{ExitCode: 1}, nil
			case s.Active == 0 && s.Succeeded == 0 && s.Failed == 0:
				// Pod 가 아직 없거나 사라졌다: 잠시 뒤 다시 본다
				if !sleep(ctx, r.pollInterval) {
					return fail(ctx.Err())
				}
				again, err := jobs.Get(ctx, id, metav1.GetOptions{})
				if apierrors.IsNotFound(err) {
					return WaitResult{ExitCode: 0, JobVanished: true}, nil
				}
				if err != nil {
					return fail(err)
				}
				if again.Status.Succeeded > 0 || (again.Status.Active == 0 && again.Status.Failed == 0) {
					return WaitResult{ExitCode: 0}, nil // EKS Auto Mode 에서 완료 직전 카운터가 모두 0 일 수 있다
				}
			}
		}
		if !sleep(ctx, r.pollInterval) {
			return fail(ctx.Err())
		}
	}
}

func anyTerminal(conds []batchv1.JobCondition) bool {
	for _, c := range conds {
		if (c.Type == batchv1.JobComplete || c.Type == batchv1.JobFailed) && c.Status == corev1.ConditionTrue {
			return true
		}
	}
	return false
}

func (r *k8sRuntime) jobPods(ctx context.Context, job string) ([]corev1.Pod, error) {
	pods, err := r.client.CoreV1().Pods(r.namespace).List(ctx, metav1.ListOptions{LabelSelector: "job-name=" + job})
	if err != nil {
		return nil, err
	}
	return pods.Items, nil
}

func (r *k8sRuntime) containerLog(ctx context.Context, pod, container string) string {
	data, err := r.client.CoreV1().Pods(r.namespace).GetLogs(pod, &corev1.PodLogOptions{Container: container}).DoRaw(ctx)
	if err != nil {
		return ""
	}
	return strings.ToValidUTF8(string(data), "�")
}

// podLogs 는 Job Pod 의 (전체 로그, opentofu 로그)다. init 컨테이너 로그는 "--- [이름] ---" 머리를 붙인다.
func (r *k8sRuntime) podLogs(ctx context.Context, job string) (string, string) {
	pods, err := r.jobPods(ctx, job)
	if err != nil || len(pods) == 0 {
		return "", ""
	}
	pod := pods[0]
	var parts []string
	main := ""
	for _, s := range pod.Status.InitContainerStatuses {
		if l := r.containerLog(ctx, pod.Name, s.Name); l != "" {
			parts = append(parts, "--- ["+s.Name+"] ---\n"+l)
		}
	}
	for _, c := range pod.Spec.Containers {
		if l := r.containerLog(ctx, pod.Name, c.Name); l != "" {
			parts = append(parts, l)
			if main == "" {
				main = l
			}
		}
	}
	return strings.Join(parts, "\n"), main
}

// CollectLogs 는 끝난 Job 의 로그다. 컨테이너 로그가 다 쓰일 때까지(길이가 두 번 같을 때까지, 8번) 기다린다.
func (r *k8sRuntime) CollectLogs(ctx context.Context, id string) (string, string) {
	if r.initErr != nil {
		return "", ""
	}
	sleep(ctx, 2*time.Second)
	var all, main string
	prev := -1
	for range 8 {
		all, main = r.podLogs(ctx, id)
		if main != "" && len(main) == prev {
			break
		}
		prev = len(main)
		sleep(ctx, 2*time.Second)
	}
	if main != "" {
		return main, ""
	}
	return all, all
}

// GetLogs 는 Job Pod 의 전체 로그다.
func (r *k8sRuntime) GetLogs(ctx context.Context, id string) (string, error) {
	if r.initErr != nil {
		return "", nil
	}
	all, _ := r.podLogs(ctx, id)
	return all, nil
}

// StreamLogs 는 Pod 가 뜨기를 60초까지 기다려 init 컨테이너 로그를 다 보낸 뒤 opentofu 로그를 따라간다.
// 따라가지 못하면 그때까지의 전체 로그를 보낸다.
func (r *k8sRuntime) StreamLogs(ctx context.Context, id string, line func(string) bool) error {
	if r.initErr != nil {
		return nil
	}
	err := r.streamLogs(ctx, id, line)
	if err != nil && ctx.Err() == nil {
		all, _ := r.podLogs(ctx, id)
		for _, l := range splitKeepEnds(all) {
			if !line(l) {
				break
			}
		}
	}
	return nil
}

func (r *k8sRuntime) streamLogs(ctx context.Context, id string, line func(string) bool) error {
	var pod *corev1.Pod
	for range 30 {
		pods, err := r.jobPods(ctx, id)
		if err != nil {
			return err
		}
		if len(pods) > 0 {
			pod = &pods[0]
			break
		}
		if !sleep(ctx, 2*time.Second) {
			return ctx.Err()
		}
	}
	if pod == nil {
		return nil
	}
	started := func(name string, init bool, tries int) error {
		for range tries {
			fresh, err := r.client.CoreV1().Pods(r.namespace).Get(ctx, pod.Name, metav1.GetOptions{})
			if err != nil {
				return err
			}
			statuses := fresh.Status.ContainerStatuses
			if init {
				statuses = fresh.Status.InitContainerStatuses
			}
			for _, s := range statuses {
				if s.Name == name && (s.State.Running != nil || s.State.Terminated != nil) {
					return nil
				}
			}
			if !sleep(ctx, 2*time.Second) {
				return ctx.Err()
			}
		}
		return nil
	}
	for _, ic := range pod.Spec.InitContainers {
		if err := started(ic.Name, true, 15); err != nil {
			return err
		}
		if !r.followContainer(ctx, pod.Name, ic.Name, false, line) {
			return nil
		}
	}
	target := "opentofu"
	if len(pod.Spec.Containers) > 0 {
		target = pod.Spec.Containers[0].Name
	}
	if err := started(target, false, 30); err != nil {
		return err
	}
	r.followContainer(ctx, pod.Name, target, true, line)
	return nil
}

// followContainer 는 컨테이너 로그를 줄마다 넘긴다. line 이 false 면 멈추고 false.
func (r *k8sRuntime) followContainer(ctx context.Context, pod, container string, follow bool, line func(string) bool) bool {
	stream, err := r.client.CoreV1().Pods(r.namespace).GetLogs(pod, &corev1.PodLogOptions{Container: container, Follow: follow}).Stream(ctx)
	if err != nil {
		return true // Python: 이 컨테이너만 건너뛴다
	}
	defer stream.Close()
	reader := bufio.NewReader(stream)
	for {
		text, err := reader.ReadString('\n')
		if text != "" {
			if !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			if !line(strings.ToValidUTF8(text, "�")) {
				return false
			}
		}
		if err != nil {
			return true
		}
	}
}

// splitKeepEnds 는 str.splitlines(keepends=True) 다 (줄바꿈 \n 기준, 이 런타임의 로그는 \n 으로 나뉜다).
func splitKeepEnds(s string) []string {
	var out []string
	for s != "" {
		i := strings.IndexByte(s, '\n')
		if i < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:i+1])
		s = s[i+1:]
	}
	return out
}

// wrapStdinEnv 는 env 값을 표준 입력으로 받아 export 한 뒤 command 를 실행하는 셸이다. k8s exec 는 환경 변수를 따로 넘길 수 없고,
// 값을 인자에 넣으면 exec 요청(API 서버 감사 로그)과 로그에 남는다.
func wrapStdinEnv(command []string, env map[string]string) ([]string, string, error) {
	names := make([]string, 0, len(env))
	for name := range env {
		names = append(names, name)
	}
	sort.Strings(names)
	var reads, stdin strings.Builder
	for _, name := range names {
		if !envNameRE.MatchString(name) {
			return nil, "", fmt.Errorf("환경 변수 이름이 올바르지 않습니다: %s", pyReprString(name))
		}
		if strings.ContainsAny(env[name], "\n\r") {
			return nil, "", fmt.Errorf("환경 변수 값에 줄바꿈을 넣을 수 없습니다: %s", name)
		}
		if reads.Len() > 0 {
			reads.WriteByte(' ')
		}
		fmt.Fprintf(&reads, "IFS= read -r %s && export %s &&", name, name)
		stdin.WriteString(env[name] + "\n")
	}
	return append([]string{"sh", "-c", reads.String() + ` exec "$@"`, "osi-exec"}, command...), stdin.String(), nil
}

// chunkWriter 는 exec 출력 조각을 모으고 바로 넘긴다.
type chunkWriter struct {
	buf bytes.Buffer
	dec utf8Stream
	on  func(string)
}

func (w *chunkWriter) Write(p []byte) (int, error) {
	if chunk := string(w.dec.decode(p)); chunk != "" {
		w.buf.WriteString(chunk)
		if w.on != nil {
			w.on(chunk)
		}
	}
	return len(p), nil
}

func (w *chunkWriter) String() string { return w.buf.String() + string(w.dec.flush()) }

// ExecCommand 는 Job 의 실행 중인 Pod 의 opentofu 컨테이너에서 명령을 돌린다 (승인 뒤 apply). env 는 표준 입력으로 넘긴다.
// 연결이 실패하면 2·4초 뒤 세 번까지.
func (r *k8sRuntime) ExecCommand(ctx context.Context, id string, command []string, timeout time.Duration, onStdout func(string), env map[string]string) (WaitResult, error) {
	if r.initErr != nil {
		return WaitResult{}, r.initErr
	}
	pods, err := r.jobPods(ctx, id)
	if err != nil {
		return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("Pod 조회 실패: job=%s, error=%v", id, err)}
	}
	var pod string
	for _, p := range pods {
		if p.Status.Phase == corev1.PodRunning {
			pod = p.Name
			break
		}
	}
	if pod == "" {
		return WaitResult{}, &ContainerError{Msg: "실행 중인 Pod를 찾을 수 없음: job=" + id}
	}
	stdin := ""
	if len(env) > 0 {
		if command, stdin, err = wrapStdinEnv(command, env); err != nil {
			return WaitResult{}, err
		}
	}
	var last error
	for attempt := 1; attempt <= 3; attempt++ {
		out, errOut := &chunkWriter{on: onStdout}, &chunkWriter{}
		code, err := r.exec(ctx, pod, "opentofu", command, stdin, out, errOut, timeout)
		if err == nil {
			return WaitResult{ExitCode: code, ExecStdout: out.String(), ExecStderr: errOut.String()}, nil
		}
		last = err
		if attempt < 3 && !sleep(ctx, time.Duration(2*attempt)*time.Second) {
			break
		}
	}
	return WaitResult{}, &ContainerError{Msg: fmt.Sprintf("Pod exec 실패 (3회 재시도 후): pod=%s, job=%s, error=%v", pod, id, last)}
}

// exec 은 명령 하나를 돌려 종료 코드를 준다 (명령이 0 이 아닌 코드로 끝난 것은 오류가 아니다).
func (r *k8sRuntime) exec(ctx context.Context, pod, container string, command []string, stdin string, out, errOut io.Writer, timeout time.Duration) (int, error) {
	req := r.client.CoreV1().RESTClient().Post().Resource("pods").Name(pod).Namespace(r.namespace).SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{Container: container, Command: command, Stdin: stdin != "", Stdout: true, Stderr: true}, scheme.ParameterCodec)
	ws, err := remotecommand.NewWebSocketExecutor(r.config, "GET", req.URL().String())
	if err != nil {
		return 0, err
	}
	spdy, err := remotecommand.NewSPDYExecutor(r.config, "POST", req.URL())
	if err != nil {
		return 0, err
	}
	executor, err := remotecommand.NewFallbackExecutor(ws, spdy, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	})
	if err != nil {
		return 0, err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	opts := remotecommand.StreamOptions{Stdout: out, Stderr: errOut}
	if stdin != "" {
		opts.Stdin = strings.NewReader(stdin)
	}
	err = executor.StreamWithContext(ctx, opts)
	var exitErr exec.CodeExitError
	if errors.As(err, &exitErr) {
		return exitErr.Code, nil
	}
	if err != nil {
		return 0, err
	}
	return 0, nil
}

// Cleanup 은 Job(과 Pod)을 Background 로 지우고 환경 Secret 을 지운다. 실패는 무시한다 (남은 리소스 정리가 이름·라벨로 지운다).
func (r *k8sRuntime) Cleanup(ctx context.Context, id string) error {
	if r.initErr != nil {
		return nil
	}
	background := metav1.DeletePropagationBackground
	_ = r.client.BatchV1().Jobs(r.namespace).Delete(ctx, id, metav1.DeleteOptions{PropagationPolicy: &background})
	_ = r.deleteSecret(ctx, envSecretName(id))
	return nil
}

// CleanupRun 은 run-id 라벨이 붙은 Job(과 Pod)·환경 Secret 을 모두 지운다. 실패하면 오류.
func (r *k8sRuntime) CleanupRun(ctx context.Context, runID string) error {
	if runID == "" {
		return nil
	}
	if r.initErr != nil {
		return r.initErr
	}
	selector := metav1.ListOptions{LabelSelector: "app=osi-platform,run-id=" + runID}
	jobs, err := r.client.BatchV1().Jobs(r.namespace).List(ctx, selector)
	if err != nil {
		return err
	}
	background := metav1.DeletePropagationBackground
	for _, j := range jobs.Items {
		if err := r.client.BatchV1().Jobs(r.namespace).Delete(ctx, j.Name, metav1.DeleteOptions{PropagationPolicy: &background}); err != nil && !apierrors.IsNotFound(err) {
			return err
		}
	}
	secrets, err := r.client.CoreV1().Secrets(r.namespace).List(ctx, selector)
	if err != nil {
		return err
	}
	for _, s := range secrets.Items {
		if err := r.deleteSecret(ctx, s.Name); err != nil {
			return err
		}
	}
	return nil
}

// ListRunResources 는 플랫폼이 만든 Job·Secret 을 run-id 별로 모은다 (Job 을 만들기 전에 죽으면 Secret 만 남는다).
func (r *k8sRuntime) ListRunResources(ctx context.Context) (map[string]RunResources, error) {
	if r.initErr != nil {
		return nil, r.initErr
	}
	selector := metav1.ListOptions{LabelSelector: "app=osi-platform"}
	jobs, err := r.client.BatchV1().Jobs(r.namespace).List(ctx, selector)
	if err != nil {
		return nil, err
	}
	secrets, err := r.client.CoreV1().Secrets(r.namespace).List(ctx, selector)
	if err != nil {
		return nil, err
	}
	var metas []metav1.ObjectMeta
	for _, j := range jobs.Items {
		metas = append(metas, j.ObjectMeta)
	}
	for _, s := range secrets.Items {
		metas = append(metas, s.ObjectMeta)
	}
	found := map[string]RunResources{}
	for _, m := range metas {
		runID := m.Labels["run-id"]
		if runID == "" || runID == "unknown" {
			continue
		}
		created := m.CreationTimestamp.Time.UTC()
		if created.IsZero() {
			created = time.Now().UTC()
		}
		ours := r.installationID != "" && m.Labels[installationLabel] == r.installationID
		if seen, ok := found[runID]; ok {
			if created.Before(seen.CreatedAt) {
				seen.CreatedAt = created
			}
			seen.Ours = seen.Ours || ours
			found[runID] = seen
		} else {
			found[runID] = RunResources{CreatedAt: created, Ours: ours}
		}
	}
	return found, nil
}

var _ runtimeClient = (*k8sRuntime)(nil)
var _ runtimeClient = (*dockerRuntime)(nil)
