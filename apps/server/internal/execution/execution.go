// Package execution 은 실행 엔진(Python osi.execution, 루프백 :8003)을 옮긴 것이다.
//
// HTTP 라우트(상태, Run 로그·SSE, 정리, 정책 검증), plan 파싱·정책 평가, Run 실행기·자격 증명, 런타임(Docker·Kubernetes),
// 큐·워커·완료 처리·정리기. Python 실행 엔진과 같은 큐·Redis 키·runs 행을 써서 섞여 돌 수 있다 (롤링 배포·되돌리기).
package execution

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
	"osi/internal/logging"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// redisLogKeyPrefix 는 실행 중 로그를 쌓는 Redis 키다 (apply 단계 SSE 가 이 키를 읽는다).
const redisLogKeyPrefix = "run_logs:"

// runtimeClient 는 Run 컨테이너(Docker 컨테이너·Kubernetes Pod)를 다룬다 (Docker: docker.go, Kubernetes: 7c).
// 없으면 Python 에서 실행기가 없을 때처럼 저장된 로그로 답한다.
type runtimeClient interface {
	Create(ctx context.Context, cfg ContainerConfig) (string, error)
	WaitForCompletion(ctx context.Context, containerID string, timeout any) (WaitResult, error)
	CollectLogs(ctx context.Context, containerID string) (stdout, stderr string)
	ExecCommand(ctx context.Context, containerID string, command []string, timeout time.Duration, onStdout func(string), env map[string]string) (WaitResult, error)
	GetLogs(ctx context.Context, containerID string) (string, error)
	StreamLogs(ctx context.Context, containerID string, line func(string) bool) error
	Cleanup(ctx context.Context, containerID string) error
	CleanupRun(ctx context.Context, runID string) error
}

type service struct {
	store   runStore
	redis   *redis.Client
	runtime runtimeClient
	worker  *worker   // Run 워커 (큐를 소비한다)
	exec    *executor // Run 실행기 (워커가 쓴다)
	policy  *policyEngine
	log     *slog.Logger

	pollInterval time.Duration // SSE 가 DB·Redis 를 다시 보는 간격 (Python: container_id 2초, 로그 1초)
}

type handler struct {
	http.Handler
	db     *sql.DB
	redis  *redis.Client
	worker *worker
}

// Drain 은 새 Run 을 그만 꺼낸다 (실행기가 첫 종료 신호에 부른다). 진행 중 Run 은 끝까지 돈다.
func (h handler) Drain() {
	if h.worker != nil {
		h.worker.queue.Drain()
	}
}

// Inflight 는 이 인스턴스에서 도는 Run 수다 (실행기가 드레인 동안 0 이 되기를 기다린다).
func (h handler) Inflight() int {
	if h.worker == nil {
		return 0
	}
	return int(h.worker.running.Load())
}

// Close 는 큐 연결·요약·생존 신호를 멈추고 생존 신호를 지운다 (남은 Run 을 다른 인스턴스가 바로 거둔다). 그 뒤 DB·Redis 를 닫는다.
func (h handler) Close() error {
	if h.worker != nil {
		h.worker.stop()
	}
	return errors.Join(h.redis.Close(), h.db.Close())
}

// New 는 실행 엔진을 만든다. 설정은 Python execution/config.py 와 같은 EXEC_ 환경 변수다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "execution-engine", "osi.execution")
	if _, err := mysql.Production(getenv); err != nil {
		return nil, err
	}
	policy, err := policySettings(getenv)
	if err != nil {
		return nil, err
	}
	db, err := mysql.Open(getenv, mysql.Settings{
		Host: or(getenv("EXEC_MYSQL_HOST"), "localhost"), Port: or(getenv("EXEC_MYSQL_PORT"), "3306"),
		User: or(getenv("EXEC_MYSQL_USER"), "root"), Password: or(getenv("EXEC_MYSQL_PASSWORD"), "password"),
		Database: or(getenv("EXEC_MYSQL_DATABASE"), "osi_platform"),
	})
	if err != nil {
		return nil, err
	}
	// runs 는 0007(plan JSON 민감 값 가리기)에서 마지막으로 바뀌었다
	if err := mysql.SchemaReady(db, getenv, "0007"); err != nil {
		db.Close()
		return nil, err
	}
	opt, err := redis.ParseURL(or(getenv("EXEC_REDIS_URL"), "redis://localhost:6379/0"))
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("EXEC_REDIS_URL: %w", err)
	}
	rdb := redis.NewClient(opt)
	s := &service{store: sqlStore{db}, redis: rdb, policy: policy, log: log, pollInterval: time.Second}
	ctx := context.Background()
	switch mode := or(getenv("EXEC_RUNTIME_MODE"), "docker"); mode {
	case "docker":
		d, err := newDockerRuntime(or(getenv("EXEC_DOCKER_HOST"), "unix:///var/run/docker.sock"), getenv("EXEC_GIT_IMAGE"))
		if err != nil {
			db.Close()
			return nil, err
		}
		d.installationID = installationID(ctx, db, log)
		s.runtime = d
	case "k8s":
		k := newK8sRuntime(or(getenv("EXEC_K8S_NAMESPACE"), "osi-platform"), getenv("EXEC_GIT_IMAGE"))
		k.installationID = installationID(ctx, db, log)
		s.runtime = k
	default:
		db.Close()
		return nil, fmt.Errorf("지원하지 않는 런타임 모드: %s", mode)
	}
	if s.exec, err = newExecutor(ctx, getenv, s, log); err != nil {
		db.Close()
		return nil, err
	}
	if s.worker, err = newWorker(ctx, getenv, s, sqlStore{db}); err != nil {
		db.Close()
		return nil, err
	}
	return handler{Handler: s.routes(), db: db, redis: rdb, worker: s.worker}, nil
}

// installationID 는 실행 리소스에 붙이는 설치본 라벨이다 (같은 호스트·네임스페이스의 다른 설치본과 구분, 남은 리소스 정리가 남의 것을 지우지 않게).
func installationID(ctx context.Context, db *sql.DB, log *slog.Logger) string {
	id, err := ensureInstallationID(ctx, db)
	if err != nil {
		log.Warn("설치본 id 를 정하지 못함 (기록 없는 실행 리소스를 정리하지 않는다)", "error", err.Error())
		return ""
	}
	log.Info("설치본 id: " + id)
	return id
}

// ensureInstallationID 는 같은 DB 를 쓰는 인스턴스들(= 한 설치본)의 id 다. 처음 시작한 인스턴스가 만들고 모두 그 값을 읽는다
// (동시에 만들어도 기본 키로 하나만).
func ensureInstallationID(ctx context.Context, db *sql.DB) (string, error) {
	read := func() (string, error) {
		var v string
		err := db.QueryRowContext(ctx, "SELECT value FROM platform_settings WHERE name = 'installation_id'").Scan(&v)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil
		}
		return v, err
	}
	if v, err := read(); err != nil || v != "" {
		return v, err
	}
	b := make([]byte, 6)
	rand.Read(b)
	_, err := db.ExecContext(ctx, "INSERT INTO platform_settings (name, value, created_at) VALUES ('installation_id', ?, CURRENT_TIMESTAMP)", hex.EncodeToString(b))
	if err != nil && !mysql.Duplicate(err) {
		return "", err
	}
	return read()
}

// newExecutor 는 Run 실행기다 (설정은 Python execution/config.py 의 EXEC_ 값).
func newExecutor(ctx context.Context, getenv func(string) string, s *service, log *slog.Logger) (*executor, error) {
	ints := map[string]int{}
	for _, f := range []struct {
		env string
		def int
	}{
		{"EXEC_CONTAINER_CPU_LIMIT", 2}, {"EXEC_CONTAINER_MEMORY_LIMIT_MB", 4096}, {"EXEC_EXECUTION_TIMEOUT_SECONDS", 7200},
		{"EXEC_AWS_SESSION_MARGIN_SECONDS", 600}, {"EXEC_CONTAINER_CREATION_MAX_RETRIES", 3},
	} {
		v, err := strconv.Atoi(or(getenv(f.env), strconv.Itoa(f.def)))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.env, err)
		}
		ints[f.env] = v
	}
	delay, err := strconv.ParseFloat(or(getenv("EXEC_CONTAINER_CREATION_RETRY_DELAY"), "2.0"), 64)
	if err != nil {
		return nil, fmt.Errorf("EXEC_CONTAINER_CREATION_RETRY_DELAY: %w", err)
	}
	// Run 토큰으로 대상 계정 역할을 assume 한다 (서명하지 않는 호출이라 서버 자격 증명은 쓰지 않는다)
	awsCfg, err := config.LoadDefaultConfig(ctx, config.WithRegion("us-east-1"))
	if err != nil {
		return nil, err
	}
	trim := func(env, def string) string { return strings.TrimRight(or(getenv(env), def), "/") }
	workspaceURL := trim("EXEC_WORKSPACE_SERVICE_URL", "http://localhost:8002")
	return &executor{http: newServiceClient(), retryBackoff: time.Second, lockManagerURL: trim("EXEC_LOCK_MANAGER_URL", "http://localhost:8007"),
		workspaceURL: workspaceURL, stateURL: trim("EXEC_STATE_MANAGER_URL", "http://localhost:8003"),
		opentofuImage: or(getenv("EXEC_OPENTOFU_IMAGE"), "ghcr.io/opentofu/opentofu"), cpuLimit: ints["EXEC_CONTAINER_CPU_LIMIT"],
		memoryLimitMB: ints["EXEC_CONTAINER_MEMORY_LIMIT_MB"], timeoutSeconds: ints["EXEC_EXECUTION_TIMEOUT_SECONDS"],
		awsMarginSeconds: ints["EXEC_AWS_SESSION_MARGIN_SECONDS"], creationRetries: ints["EXEC_CONTAINER_CREATION_MAX_RETRIES"],
		creationRetryDelay: time.Duration(delay * float64(time.Second)), planPollInterval: 5 * time.Second,
		cache: &settingsCache{ttl: 300 * time.Second, store: map[string]cached{}},
		creds: &credentials{workspaceURL: workspaceURL, oidcURL: trim("EXEC_OIDC_PROVIDER_URL", "http://localhost:8006"),
			secretURL: trim("EXEC_SECRET_MANAGER_URL", "http://localhost:8005"), http: &http.Client{Timeout: 10 * time.Second},
			sts: sts.NewFromConfig(awsCfg), now: time.Now},
		runtime: s.runtime, redis: s.redis, store: s.store, log: log, now: time.Now}, nil
}

func policySettings(getenv func(string) string) (*policyEngine, error) {
	timeout, err := strconv.ParseFloat(or(getenv("EXEC_POLICY_EVAL_TIMEOUT"), "20"), 64)
	if err != nil {
		return nil, fmt.Errorf("EXEC_POLICY_EVAL_TIMEOUT: %w", err)
	}
	maxOutput, err := strconv.Atoi(or(getenv("EXEC_POLICY_EVAL_MAX_OUTPUT_BYTES"), "1000000"))
	if err != nil {
		return nil, fmt.Errorf("EXEC_POLICY_EVAL_MAX_OUTPUT_BYTES: %w", err)
	}
	return &policyEngine{opa: or(getenv("EXEC_OPA_BINARY_PATH"), "opa"), timeout: time.Duration(timeout * float64(time.Second)), maxOutput: maxOutput}, nil
}

func (s *service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	mux.HandleFunc("POST /api/v1/runs/{run_id}/cleanup", s.cleanup)
	mux.HandleFunc("GET /api/v1/runs/{run_id}/logs", s.logs)
	mux.HandleFunc("GET /api/v1/runs/{run_id}/logs/stream", s.streamLogs)
	mux.HandleFunc("POST /internal/policy/validate", s.validatePolicy)
	return httpapi.Router(mux)
}

// health: Run 을 꺼내는 워커가 돌고 Redis 에 닿으면 200, 아니면 503 (gateway /health/detailed 가 본다).
func (s *service) health(w http.ResponseWriter, r *http.Request) {
	problems := []string{}
	if s.worker == nil {
		problems = append(problems, "run worker not started")
	}
	if s.redis.Ping(r.Context()).Err() != nil {
		problems = append(problems, "redis unreachable")
	}
	if len(problems) > 0 {
		writeJSON(w, http.StatusServiceUnavailable, pyjson.KV("status", "error", "problems", problems))
		return
	}
	writeJSON(w, http.StatusOK, pyjson.KV("status", "ok", "service", "execution-engine"))
}

// validatePolicy: workspace 서비스가 정책을 저장할 때 Rego 컴파일 유효성과 패키지 규약을 묻는다 (opa 는 이 이미지에만 있다).
func (s *service) validatePolicy(w http.ResponseWriter, r *http.Request) {
	body, errs := httpapi.StringBody(r, httpapi.Required("rego"))
	if errs != nil {
		httpapi.Validation(w, errs)
		return
	}
	valid, msg := s.policy.ValidateRego(r.Context(), body["rego"])
	var e any
	if msg != nil {
		e = *msg
	}
	writeJSON(w, http.StatusOK, pyjson.KV("valid", valid, "error", e))
}

// writeJSON 은 Starlette JSONResponse 와 바이트까지 같게 쓴다 (U+2028 같은 글자도 그대로).
func writeJSON(w http.ResponseWriter, status int, v pyjson.Object) {
	body, err := pyjson.Compact(v)
	if err != nil {
		httpapi.InternalError(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(body)
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
