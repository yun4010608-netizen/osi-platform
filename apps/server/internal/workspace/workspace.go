// Package workspace 는 워크스페이스 서비스(Python osi.workspace, 루프백 :8005)를 옮긴 것이다.
//
// 8a-1 은 기반(오류 형식·라우터·호출자 헤더·건강 상태), 인가 판정
// (/internal/authorize)과 팀·사용자 정리 라우트, 8a-2 는 조직(이름 바꾸기 빼고)·정책 카탈로그·백엔드 설정, 8a-3 은
// 백엔드 설정의 AWS 연결 시험, 8b-1 은 프로젝트·워크스페이스의 팀·사용자 접근 관리,
// 8b-2a 는 프로젝트 CRUD·워크스페이스 역할 ARN·VCS 트리거 설정, 8b-2b 는 워크스페이스 CRUD, 8b-3 은 변수·변수 주입·
// 프로젝트 정책, 8c-1 은 Run 조회·큐 상태·실행 엔진의 상태 갱신, 8c-2 는 Run 생성·취소·승인·폐기·
// 전체 취소, 8d 는 VCS 제공자·manifest·webhook·멈춘 Run 다시 발행, 8e-1 은 조직 이름 바꾸기다. 부르는 곳이 없어 옮기지 않은
// 라우트는 routes_test.go 의 notPorted 다. 8e-2 부터 이미지 기본 OSI_GO_SERVICES 에 들어간다.
package workspace

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
	"osi/internal/logging"
	"osi/internal/mysql"
)

type service struct {
	db          *sql.DB
	log         *slog.Logger
	enforcement bool // WS_TEAM_ENFORCEMENT_ENABLED: 꺼져 있으면 인가는 모두 flag_disabled_open
	http        *http.Client
	authURL     string // auth (사용자 정보·서비스 토큰)
	execURL     string // execution (정책 검증)
	lockURL     string // lock (잠긴 워크스페이스 목록)
	stateURL    string // state (이름 바꾸기·캐시 무효화)
	// Run 큐: 실행 중 목록·승인 대기는 Redis, 대기 수·발행은 RabbitMQ (run_exchange·run_queue)
	redis         *redis.Client
	amqpURL       string
	maxConcurrent int           // 큐 상태에 보이는 값: 시작할 때 조직 설정에서 한 번 읽는다 (Python 과 같다)
	encryptionKey string        // WS_ENCRYPTION_KEY: VCS 제공자 비밀 칸의 Fernet 키 (쓸 때 읽는다)
	githubURL     string        // GitHub API (시험이 가짜 서버로 바꾼다)
	requeueAfter  time.Duration // 이만큼 발행 표시 없이 queued 인 Run 을 다시 넣는다 (결정 2)
	webhookSecret string        // GATEWAY_GITHUB_WEBHOOK_SECRET: gateway 와 같은 전역 webhook 비밀 (같은 컨테이너 env, 결정 1)
}

type handler struct {
	http.Handler
	db    *sql.DB
	redis *redis.Client
}

func (h handler) Close() error {
	h.redis.Close()
	return h.db.Close()
}

// New 는 워크스페이스 서비스를 만든다. 설정은 Python workspace/config.py 와 같은 WS_ 환경 변수다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "workspace-service", "osi.workspace")
	if _, err := mysql.Production(getenv); err != nil {
		return nil, err
	}
	enforcement, err := pyBool("WS_TEAM_ENFORCEMENT_ENABLED", getenv("WS_TEAM_ENFORCEMENT_ENABLED"), false)
	if err != nil {
		return nil, err
	}
	if mode := or(getenv("WS_TEAM_ENFORCEMENT_FAILURE_MODE"), "fail_open"); mode != "fail_open" && mode != "fail_closed" {
		return nil, fmt.Errorf("team_enforcement_failure_mode must be one of ['fail_closed', 'fail_open'], got '%s'", mode)
	}
	db, err := mysql.Open(getenv, mysql.Settings{
		Host: or(getenv("WS_MYSQL_HOST"), "localhost"), Port: or(getenv("WS_MYSQL_PORT"), "3306"),
		User: or(getenv("WS_MYSQL_USER"), "root"), Password: or(getenv("WS_MYSQL_PASSWORD"), "password"),
		Database: or(getenv("WS_MYSQL_DATABASE"), "osi_platform"),
	})
	if err != nil {
		return nil, err
	}
	// workspace 테이블은 0007(runs plan JSON) 이 마지막으로 바꿨다
	if err := mysql.SchemaReady(db, getenv, "0007"); err != nil {
		db.Close()
		return nil, err
	}
	opt, err := redis.ParseURL(or(getenv("WS_REDIS_URL"), "redis://localhost:6379/0"))
	if err != nil {
		db.Close()
		return nil, err
	}
	opt.Protocol = 2 // RESP2: HGETALL 이 서버 순서의 목록으로 온다 (RESP3 은 순서 없는 map)
	ssl, err := pyBool("WS_RABBITMQ_USE_SSL", getenv("WS_RABBITMQ_USE_SSL"), false)
	if err != nil {
		db.Close()
		return nil, err
	}
	scheme := "amqp"
	if ssl {
		scheme = "amqps"
	}
	port, err := strconv.Atoi(or(getenv("WS_RABBITMQ_PORT"), "5672"))
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("WS_RABBITMQ_PORT: %w", err)
	}
	s := &service{db: db, log: log, enforcement: enforcement, http: &http.Client{},
		authURL: or(getenv("WS_AUTH_SERVICE_URL"), "http://localhost:8006"), execURL: or(getenv("WS_EXECUTION_ENGINE_URL"), "http://localhost:8003"),
		lockURL: or(getenv("WS_LOCK_MANAGER_URL"), "http://localhost:8007"), stateURL: or(getenv("WS_STATE_MANAGER_URL"), "http://localhost:8002"),
		redis: redis.NewClient(opt), maxConcurrent: loadMaxConcurrent(db, log), encryptionKey: getenv("WS_ENCRYPTION_KEY"),
		webhookSecret: getenv("GATEWAY_GITHUB_WEBHOOK_SECRET"), requeueAfter: requeueAfterFrom(getenv),
		githubURL: or(getenv("WS_GITHUB_API_URL"), "https://api.github.com"), // Go 판만: 비교 시험의 가짜 GitHub·GitHub Enterprise
		amqpURL: (&url.URL{Scheme: scheme, User: url.UserPassword(or(getenv("WS_RABBITMQ_USER"), "guest"), or(getenv("WS_RABBITMQ_PASSWORD"), "guest")),
			Host: net.JoinHostPort(or(getenv("WS_RABBITMQ_HOST"), "localhost"), strconv.Itoa(port)), Path: "/"}).String()}
	go s.requeueLoop(context.Background())   // 프로세스와 함께 끝난다 (다시 넣기는 여러 번 돌아도 결과가 같다)
	go s.orgRenameLoop(context.Background()) // 끊긴 조직 이름 바꾸기 이어받기 (진행 표시로 한 인스턴스만)
	return handler{Handler: s.routes(), db: db, redis: s.redis}, nil
}

// loadMaxConcurrent 는 조직의 max_concurrent_runs 다 (정렬 없는 LIMIT 1 — 설계 결함 11, 없거나 실패하면 10).
func loadMaxConcurrent(db *sql.DB, log *slog.Logger) int {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var n sql.NullInt64
	if err := db.QueryRowContext(ctx, "SELECT max_concurrent_runs FROM organizations LIMIT 1").Scan(&n); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			log.Warn(fmt.Sprintf("DB에서 max_concurrent_runs 조회 실패, 기본값 사용: 10, error=%s", err))
		}
		return 10
	}
	if n.Int64 == 0 {
		return 10
	}
	log.Info(fmt.Sprintf("DB에서 max_concurrent_runs 로드: %d", n.Int64))
	return int(n.Int64)
}

func (s *service) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", s.health)
	s.internalRoutes(mux)
	s.orgRoutes(mux)
	s.policyRoutes(mux)
	s.settingsRoutes(mux)
	s.accessRoutes(mux)
	s.projectRoutes(mux)
	s.workspaceRoutes(mux)
	s.variableRoutes(mux)
	s.runRoutes(mux)
	s.runControlRoutes(mux)
	s.vcsRoutes(mux)
	return httpapi.RouterWith(mux, func(w http.ResponseWriter, r *http.Request, status int, _ string, msg string) {
		// Python 처리기가 새 응답을 만들어 405 의 Allow 헤더는 나가지 않는다
		httpError(w, r, status, msg)
	})
}

// health 는 Python workspace/health.py 다: DB 만 본다. 정상 200, 아니면 503.
func (s *service) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	start := time.Now()
	err := s.db.PingContext(ctx)
	if err == nil {
		_, err = s.db.ExecContext(ctx, "SELECT 1")
	}
	latency := float64(time.Since(start).Microseconds()/100) / 10 // round(…, 1) 의 자리
	type dep struct {
		Status    string  `json:"status"`
		LatencyMS float64 `json:"latency_ms"`
		Error     *string `json:"error"`
	}
	d, overall, status := dep{Status: "ok", LatencyMS: latency}, "healthy", http.StatusOK
	if err != nil {
		msg := "database unavailable" // 원시 오류는 남기기만 한다 (설계 결함 10)
		s.log.Warn("Health check failure: database is error", "event", "health_check_failure", "dependency", "database",
			"status", "error", "detail", err.Error())
		d, overall, status = dep{Status: "error", LatencyMS: latency, Error: &msg}, "unhealthy", http.StatusServiceUnavailable
	}
	httpapi.JSON(w, status, struct {
		Status   string         `json:"status"`
		Service  string         `json:"service"`
		Services map[string]dep `json:"services"`
	}{overall, "workspace-service", map[string]dep{"database": d}})
}

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// pyBool 은 pydantic-settings 의 bool 이다.
func pyBool(name, raw string, def bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return def, nil
	case "1", "true", "t", "yes", "y", "on":
		return true, nil
	case "0", "false", "f", "no", "n", "off":
		return false, nil
	}
	return false, fmt.Errorf("%s: bool 이 아닙니다: %q", name, raw)
}
