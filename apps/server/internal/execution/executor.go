package execution

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// Run 실행 (Python execution/services/executor.py TerraformExecutor.execute).
// 잠금 → 워크스페이스 설정 → 환경 변수(변수·시크릿·AWS) → 명령 → 컨테이너 → 로그·완료 대기 → 정리·잠금 해제.
// plan 이 바뀐 것을 내면 컨테이너와 잠금을 남겨 두고(승인 대기) 승인 뒤 apply 가 그 컨테이너에서 tfplan 을 적용한다.

const redisLogTTL = time.Hour

// RunResult 는 Run 하나의 결과다 (Python RunResult).
type RunResult struct {
	RunID                        string
	Success                      bool
	ExitCode                     int
	Stdout, Stderr, ErrorMessage string
	StartedAt, CompletedAt       time.Time
	KeepLock                     bool
}

// RunRequest 는 워커가 큐에서 꺼낸 Run 이다.
type RunRequest struct {
	RunID, WorkspaceID, Operation, OrganizationID, ProjectID, UserID string
	TargetResources                                                  []string
	RetainedContainerID                                              string // 승인 뒤 apply: Plan 컨테이너
}

type executor struct {
	http                                    *http.Client
	retryBackoff                            time.Duration
	lockManagerURL, workspaceURL, stateURL  string
	opentofuImage                           string
	cpuLimit, memoryLimitMB, timeoutSeconds int
	awsMarginSeconds                        int
	creationRetries                         int
	creationRetryDelay, planPollInterval    time.Duration
	cache                                   *settingsCache
	creds                                   *credentials
	runtime                                 runtimeClient
	redis                                   *redis.Client
	store                                   runStore
	log                                     *slog.Logger
	now                                     func() time.Time
}

func (x *executor) emit(event, runID, workspaceID, operation, errMsg string) {
	attrs := []any{"event_type", event, "run_id", runID, "workspace_id", workspaceID, "operation", operation}
	if errMsg != "" {
		attrs = append(attrs, "error", errMsg)
	}
	x.log.Info("이벤트 발행", attrs...)
}

// failure 는 실패한 Run 의 결과다. 오류 종류마다 Python 과 같은 머리말을 붙인다.
func (x *executor) failure(req RunRequest, started time.Time, err error) RunResult {
	var msg string
	var ce *ContainerError
	var ee *ExecutionError
	switch {
	case errors.As(err, &ce) && ce.Timeout:
		msg = "실행 타임아웃: " + ce.Msg
	case errors.As(err, &ce):
		msg = "컨테이너 실행 오류: " + ce.Msg
	case errors.As(err, &ee):
		msg = fmt.Sprintf("실행 오류 (step=%s): %s", ee.Step, ee.Message)
	default:
		msg = "예기치 않은 오류: " + err.Error()
	}
	x.log.Error(fmt.Sprintf("Run 실행 실패: run_id=%s, error=%s", req.RunID, msg))
	x.emit("RunFailed", req.RunID, req.WorkspaceID, req.Operation, msg)
	return RunResult{RunID: req.RunID, ExitCode: -1, ErrorMessage: msg, StartedAt: started, CompletedAt: x.now()}
}

// stringValue 는 설정 dict 의 문자열 값이다. 없으면 def, 문자열이 아니면 Python 이 그 값을 문자열로 쓰다 예외를 낸다.
func stringValue(obj pyjson.Object, key, def string) (string, error) {
	v, _ := pyGet(obj, key, def)
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s 가 문자열이 아니다: %s", key, pyRepr(v))
	}
	return s, nil
}

// orString 은 `obj.get(key) or def` 를 문자열로 쓴 값이다.
func orString(obj pyjson.Object, key, def string) (string, error) {
	v, _ := pyGet(obj, key, nil)
	if !pyTruthy(v) {
		return def, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", fmt.Errorf("%s 가 문자열이 아니다: %s", key, pyRepr(v))
	}
	return s, nil
}

// Execute 는 Run 하나를 돌린다. 실패도 RunResult 로 준다.
func (x *executor) Execute(ctx context.Context, req RunRequest) RunResult {
	if req.RetainedContainerID != "" {
		return x.retainedApply(ctx, req)
	}
	started := x.now()
	x.log.Info(fmt.Sprintf("Run 실행 시작: run_id=%s, workspace_id=%s, operation=%s", req.RunID, req.WorkspaceID, req.Operation))
	var lockAcquired, keepLock, success bool
	containerID := ""
	defer func() {
		cleanupCtx := context.WithoutCancel(ctx)
		if containerID != "" && !(keepLock && success) {
			if err := x.runtime.Cleanup(cleanupCtx, containerID); err != nil {
				x.log.Error(fmt.Sprintf("컨테이너 정리 타임아웃 (30초 초과): run_id=%s, container_id=%s", req.RunID, containerID))
			}
		} else if containerID != "" {
			x.log.Info(fmt.Sprintf("Pod 유지 (apply 대기): run_id=%s, container_id=%s", req.RunID, containerID))
		}
		if lockAcquired && !keepLock {
			if _, err := x.releaseLock(cleanupCtx, req.WorkspaceID, req.RunID, req.UserID); err != nil {
				x.log.Error(fmt.Sprintf("Lock 해제 실패: run_id=%s, workspace_id=%s, error=%v", req.RunID, req.WorkspaceID, err))
			}
		} else if keepLock {
			x.log.Info(fmt.Sprintf("Lock 유지 (승인 대기): run_id=%s, workspace_id=%s", req.RunID, req.WorkspaceID))
		}
	}()

	run := func() (RunResult, error) {
		if err := x.acquireLock(ctx, req.WorkspaceID, req.RunID, req.UserID, req.Operation); err != nil {
			return RunResult{}, err
		}
		lockAcquired = true
		ws, err := x.workspaceConfig(ctx, req.WorkspaceID)
		if err != nil {
			return RunResult{}, err
		}
		// 조직·프로젝트는 워크스페이스의 값을 쓴다 (시크릿·변수 범위와 OIDC 클레임이 이것으로 정해진다)
		orgID, err := orString(ws, "organization_id", req.OrganizationID)
		if err != nil {
			return RunResult{}, err
		}
		projectID, err := orString(ws, "project_id", req.ProjectID)
		if err != nil {
			return RunResult{}, err
		}
		runTimeout, err := x.effectiveTimeout(ctx)
		if err != nil {
			return RunResult{}, err
		}
		orgNameValue, _ := pyGet(ws, "organization_name", "")
		wsNameValue, _ := pyGet(ws, "name", "")
		stateKey := RunStateKey(pyStr(orgNameValue), pyStr(wsNameValue))
		duration := sessionDurationFor(runTimeout, x.awsMarginSeconds)
		env, err := x.creds.buildEnv(ctx, orgID, projectID, req.WorkspaceID, req.RunID, &duration, runTimeout, stateKey)
		var credErr *credentialError
		var envErr *environmentError
		switch {
		case errors.As(err, &credErr):
			// 역할 ARN 미설정·신뢰 정책 오류는 사용자가 고칠 설정 문제다
			return RunResult{}, execErr("credentials", "AWS 자격 증명을 받지 못했습니다 (%s): %s", credErr.step, credErr.msg)
		case errors.As(err, &envErr):
			return RunResult{}, execErr("environment", "시크릿·변수를 받지 못했습니다: %s", envErr.msg)
		case err != nil:
			return RunResult{}, err
		}

		version, err := orString(ws, "opentofu_version", "")
		if err != nil {
			return RunResult{}, err
		}
		version = strings.TrimRight(pyStrip(version), ":")
		if version == "" {
			version = "latest"
		}
		backend, err := x.backendSettings(ctx)
		if err != nil {
			return RunResult{}, err
		}
		assumeRole := ""
		if mode, _ := pyGet(backend, "auth_mode", nil); mode == "assume_role" {
			if assumeRole, err = stringValue(backend, "assume_role_arn", ""); err != nil {
				return RunResult{}, err
			}
		}
		vcs, err := x.vcsCloneInfo(ctx, req.WorkspaceID)
		if err != nil {
			return RunResult{}, err
		}
		// 코드는 VCS 저장소에서만 받는다 (예전에는 저장소가 없으면 working_directory 를 호스트 경로로 마운트했다)
		if repo, _ := pyGet(vcs, "vcs_repo_url", nil); !pyTruthy(repo) {
			return RunResult{}, execErr("vcs", "VCS 저장소가 연결되지 않은 워크스페이스는 Run 을 돌릴 수 없습니다. 워크스페이스에 저장소를 연결하세요.")
		}
		opts := CommandOptions{Operation: req.Operation, TargetResources: req.TargetResources, UseLockfile: supportsS3Lockfile(version)}
		for _, f := range []struct {
			dst      *string
			obj      pyjson.Object
			key, def string
			or       bool
		}{
			{&opts.OrganizationName, ws, "organization_name", "", false},
			{&opts.S3Bucket, backend, "s3_bucket", "osi-platform-state", false}, {&opts.S3Region, backend, "s3_region", "ap-northeast-2", false},
			{&opts.S3EndpointURL, backend, "s3_endpoint_url", "", true}, {&opts.DynamoDBTable, backend, "dynamodb_table", "", true},
			{&opts.VCSToken, vcs, "vcs_token", "", true},
		} {
			get := stringValue
			if f.or {
				get = orString
			}
			if *f.dst, err = get(f.obj, f.key, f.def); err != nil {
				return RunResult{}, err
			}
		}
		opts.BackendAssumeRoleARN = assumeRole
		opts.WorkspaceName = pyStr(wsNameValue) // 상태 키(f-string)에만 쓴다
		command, err := BuildCommand(opts)
		if err != nil {
			return RunResult{}, err
		}

		org := x.orgRuntimeSettings(ctx)
		setting := func(key string, def any) any { v, _ := pyGet(org, key, def); return v }
		if opts.VCSToken != "" {
			token := opts.VCSToken
			env[vcsTokenEnv] = &token
		}
		cfg := ContainerConfig{Image: strings.SplitN(x.opentofuImage, ":", 2)[0] + ":" + version, Command: command, Env: env,
			CPURequest: setting("container_cpu_request", 1), CPULimit: setting("container_cpu_limit", x.cpuLimit),
			MemoryRequestMB: setting("container_memory_request_mb", 512), MemoryLimitMB: setting("container_memory_limit_mb", x.memoryLimitMB),
			TimeoutSeconds: setting("execution_timeout_seconds", x.timeoutSeconds), RunID: req.RunID, WorkspaceID: req.WorkspaceID,
			VCSToken: opts.VCSToken}
		cfg.WorkspacePath, _ = orString(ws, "working_directory", "")
		if cfg.VCSRepoURL, err = stringValue(vcs, "vcs_repo_url", ""); err != nil {
			return RunResult{}, err
		}
		if cfg.VCSBranch, err = orString(vcs, "vcs_branch", "main"); err != nil {
			return RunResult{}, err
		}
		sub, _ := pyGet(vcs, "include_submodules", false)
		cfg.IncludeSubmodules = pyTruthy(sub)

		if containerID, err = x.createWithRetry(ctx, cfg); err != nil {
			return RunResult{}, err
		}
		// container_id 를 바로 저장한다: SSE 가 따라갈 수 있고, 승인 뒤 apply 가 이 컨테이너를 찾는다
		if err := x.store.setContainerID(ctx, req.RunID, containerID); err != nil {
			return RunResult{}, err
		}

		planOp := req.Operation == "plan" || req.Operation == "destroy_plan"
		var stdout, stderr string
		var wait WaitResult
		if planOp {
			stdout, stderr, wait, err = x.waitForPlan(ctx, req.RunID, containerID, cfg.TimeoutSeconds)
		} else {
			stdout, stderr, wait, err = x.waitForApply(ctx, req.RunID, containerID, cfg.TimeoutSeconds)
		}
		if err != nil {
			return RunResult{}, err
		}
		if wait.JobVanished {
			wait = x.judgeVanished(ctx, req.RunID, stdout, wait)
		}
		success = wait.ExitCode == 0
		if planOp && success {
			// 바뀐 것이 있으면 잠금·컨테이너를 남겨 승인을 기다린다. 읽지 못하면 바뀐 것으로 본다
			changes, err := planHasChanges(stdout)
			if err != nil {
				return RunResult{}, err
			}
			keepLock = changes
		}
		return RunResult{RunID: req.RunID, Success: success, ExitCode: wait.ExitCode, Stdout: stdout, Stderr: stderr,
			StartedAt: started, CompletedAt: x.now(), KeepLock: keepLock}, nil
	}
	result, err := run()
	if err != nil {
		return x.failure(req, started, err)
	}
	if result.Success {
		x.emit("RunCompleted", req.RunID, req.WorkspaceID, req.Operation, "")
	} else {
		x.emit("RunFailed", req.RunID, req.WorkspaceID, req.Operation, result.Stderr)
	}
	return result
}

// planHasChanges 는 plan 출력에 바뀌는 리소스·출력이 있는지 본다. 읽지 못하면 있다고 본다 (승인을 기다린다).
func planHasChanges(stdout string) (bool, error) {
	if stdout == "" {
		return false, nil
	}
	p, err := ParsePlan(stdout)
	if err != nil {
		return false, err
	}
	if p == nil {
		return true, nil
	}
	return p.Additions+p.Changes+p.Destructions > 0 || p.HasOutputChanges, nil
}

// createWithRetry 는 실행 환경을 만든다. ContainerError 면 2·4초 쉬고 세 번까지.
func (x *executor) createWithRetry(ctx context.Context, cfg ContainerConfig) (string, error) {
	var last error
	for attempt := 1; attempt <= x.creationRetries; attempt++ {
		id, err := x.runtime.Create(ctx, cfg)
		var ce *ContainerError
		if err == nil {
			if attempt > 1 {
				x.log.Info(fmt.Sprintf("실행 환경 생성 성공 (시도 %d/%d): run_id=%s", attempt, x.creationRetries, cfg.RunID))
			}
			return id, nil
		}
		if !errors.As(err, &ce) {
			return "", err
		}
		last = err
		if attempt < x.creationRetries {
			delay := x.creationRetryDelay * time.Duration(attempt)
			x.log.Warn(fmt.Sprintf("실행 환경 생성 실패 (시도 %d/%d), %.1f초 후 재시도: run_id=%s, error=%v", attempt, x.creationRetries, delay.Seconds(), cfg.RunID, err))
			if !sleep(ctx, delay) {
				return "", ctx.Err()
			}
		} else {
			x.log.Error(fmt.Sprintf("실행 환경 생성 최종 실패 (%d회 시도): run_id=%s, error=%v", x.creationRetries, cfg.RunID, err))
		}
	}
	return "", last
}

// waitRedisMarker 는 Redis 로그에 plan JSON 끝 마커가 생기거나, 스트림이 끝나거나, limit 이 지날 때까지 기다린 뒤 로그를 돌려준다.
func (x *executor) waitRedisMarker(ctx context.Context, runID string, streamDone <-chan struct{}, limit time.Duration) string {
	deadline := time.NewTimer(limit)
	defer deadline.Stop()
	for {
		log := x.redisLog(ctx, runID)
		if strings.Contains(log, planJSONEnd) {
			return log
		}
		select {
		case <-streamDone:
			return x.redisLog(ctx, runID)
		case <-deadline.C:
			return log
		case <-ctx.Done():
			return log
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (x *executor) redisLog(ctx context.Context, runID string) string {
	raw, err := x.redis.Get(ctx, redisLogKeyPrefix+runID).Result()
	if err != nil {
		return ""
	}
	return strings.ToValidUTF8(raw, "�")
}

// streamToRedis 는 컨테이너 로그를 줄마다 Redis 에 쌓는다 (SSE 와 완료 처리가 읽는다). plan JSON 끝 마커를 보면 onMarker.
func (x *executor) streamToRedis(ctx context.Context, runID, containerID string, onMarker func()) {
	key := redisLogKeyPrefix + runID
	err := x.runtime.StreamLogs(ctx, containerID, func(line string) bool {
		stripped := pyRstrip(line)
		if err := x.redis.Append(ctx, key, stripped+"\n").Err(); err != nil {
			x.log.Warn(fmt.Sprintf("Redis 로그 스트리밍 실패: run_id=%s, error=%v", runID, err))
			return false
		}
		x.redis.Expire(ctx, key, redisLogTTL)
		if onMarker != nil && strings.Contains(stripped, planJSONEnd) {
			onMarker()
		}
		return true
	})
	if err != nil && ctx.Err() == nil {
		x.log.Warn(fmt.Sprintf("Redis 로그 스트리밍 실패: run_id=%s, error=%v", runID, err))
	}
}

// waitForPlan 은 plan 이 끝나기를 기다린다. 성공한 plan 컨테이너는 apply 를 기다리며 살아 있으므로 끝을 세 신호로 본다:
// 로그의 plan JSON 끝 마커, 성공 때만 생기는 /tmp/.plan_done, 로그 스냅샷·Redis 의 마커 (따라가던 로그가 마지막 줄을 놓쳐도).
func (x *executor) waitForPlan(ctx context.Context, runID, containerID string, timeout any) (string, string, WaitResult, error) {
	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()
	var once sync.Once
	planDone := make(chan struct{})
	markDone := func() { once.Do(func() { close(planDone) }) }
	streamDone := make(chan struct{})
	go func() {
		defer close(streamDone)
		x.streamToRedis(streamCtx, runID, containerID, markDone)
	}()
	pollCtx, stopPoll := context.WithCancel(ctx)
	go func() {
		for {
			select {
			case <-planDone:
				return
			default:
			}
			if !sleep(pollCtx, x.planPollInterval) {
				return
			}
			if r, err := x.runtime.ExecCommand(pollCtx, containerID, []string{"sh", "-c", "test -f /tmp/.plan_done"}, 30*time.Second, nil, nil); err == nil && r.ExitCode == 0 {
				x.log.Info(fmt.Sprintf("Plan 완료 감지 (센티넬 /tmp/.plan_done): run_id=%s", runID))
				markDone()
				return
			}
			if snap, _ := x.runtime.CollectLogs(pollCtx, containerID); strings.Contains(snap, planJSONEnd) {
				x.log.Info(fmt.Sprintf("Plan 완료 감지 (로그 스냅샷): run_id=%s", runID))
				markDone()
				return
			}
			if strings.Contains(x.redisLog(pollCtx, runID), planJSONEnd) {
				markDone()
				return
			}
		}
	}()
	timer := time.NewTimer(seconds(timeout))
	defer timer.Stop()
	select {
	case <-planDone:
	case <-streamDone:
	case <-timer.C:
		stopPoll()
		x.log.Error(fmt.Sprintf("Plan 로그 마커 대기 타임아웃: run_id=%s", runID))
		return "", "", WaitResult{}, &ContainerError{Msg: fmt.Sprintf("Plan 실행 타임아웃 (%s초 초과): %s", pyStr(timeout), containerID), Timeout: true}
	case <-ctx.Done():
		stopPoll()
		return "", "", WaitResult{}, ctx.Err()
	}
	stopPoll()
	stdout, stderr := x.redisLog(ctx, runID), ""
	var wait WaitResult
	select {
	case <-planDone:
		x.log.Info(fmt.Sprintf("Plan 완료 감지: run_id=%s", runID))
		// 폴링(센티넬·스냅샷)이 스트림보다 먼저 알았으면 스트림이 마커까지 Redis 에 쓰기를 잠깐 기다린다: 출력이 늘 스트림이 쓴
		// 형식이 되고, SSE 가 읽는 Redis 로그 끝이 빠지지 않는다 (예전에는 스냅샷 형식으로 바뀌고 스트림이 끊겼다, main CI 127)
		if !strings.Contains(stdout, planJSONEnd) {
			stdout = x.waitRedisMarker(ctx, runID, streamDone, 5*time.Second)
		}
		// 그래도 마커가 없으면(센티넬로 알았고 로그가 늦으면) 스냅샷으로 plan JSON 을 채운다
		if !strings.Contains(stdout, planJSONEnd) {
			if snap, _ := x.runtime.CollectLogs(ctx, containerID); utf8.RuneCountInString(snap) > utf8.RuneCountInString(stdout) {
				stdout = snap
			}
		}
	default:
		if strings.Contains(stdout, planJSONEnd) {
			// 스트림이 끝난 것을 폴링보다 먼저 알았을 뿐 Redis 로그에 마커가 있다: 다시 모으지 않는다. 예전에는 컨테이너 로그로
			// 바꿔 써서 출력(끝 줄바꿈)이 타이밍에 따라 달랐다 (main CI 127 TestPlanWithChangesKeepsContainerAndLock)
			x.log.Info(fmt.Sprintf("Plan 완료 감지 (스트림 종료 뒤 마커 확인): run_id=%s", runID))
			break
		}
		x.log.Warn(fmt.Sprintf("Plan 로그 마커 없이 스트림 종료, Redis/collect_logs로 fallback: run_id=%s", runID))
		var fallback string
		fallback, stderr = x.runtime.CollectLogs(ctx, containerID)
		if fallback != "" {
			stdout = fallback
		}
		if !strings.Contains(stdout, planJSONEnd) {
			x.log.Warn(fmt.Sprintf("Plan 실패 (마커 없음, fallback에서도 미발견): run_id=%s", runID))
			wait.ExitCode = 1
		}
	}
	stopStream()
	select { // 로그 따라가기를 5초까지 기다린다
	case <-streamDone:
	case <-time.After(5 * time.Second):
	}
	return stdout, stderr, wait, nil
}

// waitForApply 는 apply·destroy 컨테이너가 끝나기를 기다리고 로그를 모은다.
func (x *executor) waitForApply(ctx context.Context, runID, containerID string, timeout any) (string, string, WaitResult, error) {
	streamDone := make(chan struct{})
	streamCtx, stopStream := context.WithCancel(ctx)
	defer stopStream()
	go func() {
		defer close(streamDone)
		x.streamToRedis(streamCtx, runID, containerID, nil)
	}()
	wait, err := x.runtime.WaitForCompletion(ctx, containerID, timeout)
	if err != nil {
		return "", "", WaitResult{}, err
	}
	select { // 로그 따라가기를 30초까지 기다린다
	case <-streamDone:
	case <-time.After(30 * time.Second):
		x.log.Warn(fmt.Sprintf("로그 스트리밍 타임아웃: run_id=%s", runID))
	}
	stdout, stderr := x.runtime.CollectLogs(ctx, containerID)
	return stdout, stderr, wait, nil
}

// judgeVanished: Job 이 사라졌으면(k8s) Redis 로그의 오류 표시로 성공·실패를 정한다.
func (x *executor) judgeVanished(ctx context.Context, runID, stdout string, wait WaitResult) WaitResult {
	logText := x.redisLog(ctx, runID)
	if logText == "" {
		logText = stdout
	}
	for _, marker := range []string{"Error:", "error:", "ERRO", "fatal:", "Failed to", "exit status 1"} {
		if strings.Contains(logText, marker) {
			x.log.Warn(fmt.Sprintf("Job 삭제됨 + 로그에 에러 감지 → 실패 처리: run_id=%s", runID))
			return WaitResult{ExitCode: 1, JobVanished: true}
		}
	}
	x.log.Info(fmt.Sprintf("Job 삭제됨 + 로그에 에러 없음 → 성공 처리: run_id=%s", runID))
	return wait
}

const blockedApplyMessage = "검토·승인된 plan을 사용할 수 없어 이 실행을 진행할 수 없습니다 (plan 결과 유실). 다시 plan을 실행한 뒤 승인해 주세요."

// retainedApply 는 승인 뒤 Plan 컨테이너에서 tfplan 을 적용한다. 잠금은 plan 이 쥔 것을 이어 받는다.
// 자격 증명은 apply 직전에 새로 받아 이 명령에만 넣는다 (승인이 늦어도 도중에 만료되지 않게). 컨테이너는 늘 정리한다.
// 컨테이너가 없거나 exec 가 실패하면 다시 plan 하지 않고 막는다 (새 컨테이너에서 돌리면 승인한 plan 이 아닌 것을 적용한다).
func (x *executor) retainedApply(ctx context.Context, req RunRequest) RunResult {
	started := x.now()
	container := req.RetainedContainerID
	x.log.Info(fmt.Sprintf("Retained Pod apply 시작: run_id=%s, container_id=%s", req.RunID, container))
	key := redisLogKeyPrefix + req.RunID
	x.redis.Del(ctx, key) // plan 로그가 apply 로그에 섞이지 않게
	lockAcquired := false
	defer func() {
		cleanupCtx := context.WithoutCancel(ctx)
		if err := x.runtime.Cleanup(cleanupCtx, container); err != nil {
			x.log.Error(fmt.Sprintf("Retained Pod 정리 타임아웃: run_id=%s, container_id=%s", req.RunID, container))
		}
		if lockAcquired { // 컨테이너를 정리한 뒤 푼다 (더 이상 상태를 바꾸지 않는다)
			if _, err := x.releaseLock(cleanupCtx, req.WorkspaceID, req.RunID, req.UserID); err != nil {
				x.log.Error(fmt.Sprintf("Retained apply 잠금 해제 실패 (남은 잠금 정리가 푼다): run_id=%s, error=%v", req.RunID, err))
			}
		}
	}()
	fail := func(msg string) RunResult {
		x.log.Error(fmt.Sprintf("Retained Pod apply 실패: run_id=%s, error=%s", req.RunID, msg))
		x.emit("RunFailed", req.RunID, req.WorkspaceID, req.Operation, msg)
		return RunResult{RunID: req.RunID, ExitCode: -1, ErrorMessage: msg, StartedAt: started, CompletedAt: x.now()}
	}
	// 이 Run 이 쥔 잠금을 확인한다. 풀려 있으면 다시 잡고, 다른 Run 이 쥐었으면 실패한다
	if err := x.acquireLock(ctx, req.WorkspaceID, req.RunID, req.UserID, req.Operation); err != nil {
		return fail("Retained Pod apply 오류: " + err.Error())
	}
	lockAcquired = true
	awsEnv, err := x.refreshAWS(ctx, req)
	if err != nil {
		return fail("Retained Pod apply 오류: " + err.Error())
	}
	wait, err := x.runtime.ExecCommand(ctx, container, retainedApplyCommand, 7200*time.Second, func(chunk string) {
		if x.redis.Append(ctx, key, chunk).Err() == nil {
			x.redis.Expire(ctx, key, redisLogTTL)
		}
	}, awsEnv)
	var ce *ContainerError
	if errors.As(err, &ce) {
		x.log.Warn(fmt.Sprintf("Retained plan Pod exec 실패 → apply 차단, 재-plan 요구: run_id=%s, container_id=%s, error=%s", req.RunID, container, ce.Msg))
		x.emit("RunFailed", req.RunID, req.WorkspaceID, req.Operation, blockedApplyMessage)
		return RunResult{RunID: req.RunID, ExitCode: -1, ErrorMessage: blockedApplyMessage, StartedAt: started, CompletedAt: x.now()}
	}
	if err != nil {
		return fail("Retained Pod apply 오류: " + err.Error())
	}
	result := RunResult{RunID: req.RunID, Success: wait.ExitCode == 0, ExitCode: wait.ExitCode, Stdout: wait.ExecStdout,
		Stderr: wait.ExecStderr, StartedAt: started, CompletedAt: x.now()}
	if result.Success {
		x.emit("RunCompleted", req.RunID, req.WorkspaceID, req.Operation, "")
	} else {
		x.emit("RunFailed", req.RunID, req.WorkspaceID, req.Operation, result.Stderr)
	}
	return result
}

// refreshAWS 는 apply 직전의 AWS 자격 증명이다 (plan 과 같은 상태 키 세션 태그).
func (x *executor) refreshAWS(ctx context.Context, req RunRequest) (map[string]string, error) {
	ws, err := x.workspaceConfig(ctx, req.WorkspaceID)
	if err != nil {
		return nil, err
	}
	orgID, err := orString(ws, "organization_id", req.OrganizationID)
	if err != nil {
		return nil, err
	}
	projectID, err := orString(ws, "project_id", req.ProjectID)
	if err != nil {
		return nil, err
	}
	orgName, _ := pyGet(ws, "organization_name", "")
	wsName, _ := pyGet(ws, "name", "")
	runTimeout, err := x.effectiveTimeout(ctx)
	if err != nil {
		return nil, err
	}
	duration := sessionDurationFor(runTimeout, x.awsMarginSeconds)
	env, err := x.creds.awsEnv(ctx, orgID, projectID, req.WorkspaceID, req.RunID, &duration, runTimeout, RunStateKey(pyStr(orgName), pyStr(wsName)))
	if err != nil {
		return nil, execErr("credentials", "apply 직전 AWS 자격 증명 재발급 실패: %v", err)
	}
	return env, nil
}
