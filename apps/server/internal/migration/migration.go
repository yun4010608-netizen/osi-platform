// Package migration 은 TFC 이전 서비스(Python osi.migration, 루프백 :8007)를 옮긴 것이다.
// 작업은 MySQL migration_jobs(작업 전체를 pydantic JSON 으로)에 두고, 실행은 RabbitMQ migration-jobs 큐로 넘긴다.
// 큐 메시지를 받은 소비자는 작업을 조건부로 잡은 뒤 실행한다 (같은 메시지가 두 번 와도 한 번만).
package migration

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"osi/internal/httpapi"
	"osi/internal/logging"
	"osi/internal/mysql"
	"osi/internal/pytime"
)

type service struct {
	store         store
	queue         *queue
	tfcBase       string
	workspaceURL  string
	stateURL      string
	maxConcurrent int
	log           *slog.Logger
	now           func() time.Time
}

// handler 는 HTTP 핸들러이면서 실행기의 Drain(새 큐 메시지 그만)·Close(실행 중 작업 기다림, DB 닫기)를 받는다.
type handler struct {
	http.Handler
	queue *queue
	db    io.Closer
}

func (h handler) Drain() { h.queue.Drain() }

func (h handler) Close() error { return errors.Join(h.queue.Close(), h.db.Close()) }

// New 는 migration 서비스를 만든다. 설정은 Python migration/config.py 와 같다 (env 접두사 없음, DB 는 WS_MYSQL_*).
// Python security_check 의 migration 점검(ENCRYPTION_KEY 가 Fernet 키인지, RabbitMQ 기본 비밀번호, 운영 TLS)도 여기서 한다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "migration-service", "osi.migration")
	production, err := mysql.Production(getenv)
	if err != nil {
		return nil, err
	}
	if !fernetKey(getenv("ENCRYPTION_KEY")) {
		return nil, errors.New("ENCRYPTION_KEY: 올바른 Fernet 키가 아닙니다 (url-safe base64, 32바이트).")
	}
	user, password := or(getenv("RABBITMQ_USER"), "guest"), or(getenv("RABBITMQ_PASSWORD"), "guest")
	if password == "guest" {
		if production {
			return nil, errors.New("RABBITMQ_PASSWORD: guest 계정 대신 전용 계정을 쓰세요 (migration).")
		}
		log.Warn("RABBITMQ_PASSWORD: guest 계정 대신 전용 계정을 쓰세요 (migration).")
	}
	useTLS := truthy(getenv("RABBITMQ_USE_SSL"))
	if production && !useTLS {
		return nil, errors.New("RABBITMQ_USE_SSL: 운영에서는 true (migration, Amazon MQ 는 amqps 만 받는다).")
	}
	if store := or(getenv("JOB_STORE"), "mysql"); store != "mysql" {
		// shortcut: 예전 DynamoDB 저장소는 옮기지 않았다 (어느 배포도 켜지 않는다). 필요하면 Python 판(OSI_GO_SERVICES 에서 migration 빼기).
		return nil, fmt.Errorf("JOB_STORE=%s 는 Go 판에서 지원하지 않는다 (mysql 만)", store)
	}
	maxConcurrent, err := strconv.Atoi(or(getenv("MAX_CONCURRENT_MIGRATIONS"), "5"))
	if err != nil {
		return nil, err
	}

	db, err := mysql.Open(getenv, mysql.Settings{
		Host: or(getenv("WS_MYSQL_HOST"), "localhost"), Port: or(getenv("WS_MYSQL_PORT"), "3306"),
		User: or(getenv("WS_MYSQL_USER"), "root"), Password: or(getenv("WS_MYSQL_PASSWORD"), "password"),
		Database: or(getenv("WS_MYSQL_DATABASE"), "osi_platform"),
	})
	if err != nil {
		return nil, err
	}
	// migration_jobs 는 0004 에서 생겼다
	if err := mysql.SchemaReady(db, getenv, "0004"); err != nil {
		db.Close()
		return nil, err
	}

	scheme := "amqp"
	if useTLS {
		scheme = "amqps"
	}
	amqpURL := (&url.URL{Scheme: scheme, User: url.UserPassword(user, password),
		Host: net.JoinHostPort(or(getenv("RABBITMQ_HOST"), "localhost"), or(getenv("RABBITMQ_PORT"), "5672")), Path: "/"}).String()

	svc := &service{
		store: store{db: db}, tfcBase: or(getenv("TFC_BASE_URL"), "https://app.terraform.io"),
		workspaceURL:  or(getenv("WORKSPACE_SERVICE_URL"), "http://localhost:8005"),
		stateURL:      or(getenv("STATE_MANAGER_URL"), "http://localhost:8002"),
		maxConcurrent: maxConcurrent, log: log, now: time.Now,
	}
	svc.queue = &queue{url: amqpURL, name: or(getenv("RABBITMQ_QUEUE_NAME"), "migration-jobs"), log: log, handle: svc.consume}
	svc.queue.start()
	return handler{Handler: routes(svc), queue: svc.queue, db: db}, nil
}

// fernetKey 는 Python Fernet(key) 가 받는 키다: url-safe base64 로 32바이트.
func fernetKey(key string) bool {
	b, err := base64.URLEncoding.DecodeString(key)
	return err == nil && len(b) == 32
}

func truthy(v string) bool {
	switch v {
	case "1", "true", "True", "TRUE", "yes", "on":
		return true
	}
	return false
}

func (s *service) stamp() pytime.Time {
	return pytime.Time{Time: s.now().UTC().Truncate(time.Microsecond)}
}

func (s *service) orchestrator(key string) orchestrator {
	return orchestrator{tfc: newTFC(s.tfcBase, key), workspaceURL: s.workspaceURL, stateURL: s.stateURL,
		maxConcurrent: s.maxConcurrent, http: &http.Client{}, log: s.log, now: s.now}
}

// consume 은 큐 메시지 하나를 처리한다. 끝난 작업이면 아무것도 하지 않고, 다른 소비자가 실행 중이면 errBusy(나중에 다시 본다).
func (s *service) consume(ctx context.Context, body []byte) error {
	var msg struct {
		JobID string `json:"job_id"`
		JobCreate
	}
	if err := json.Unmarshal(body, &msg); err != nil || msg.JobID == "" {
		return badMessage{fmt.Errorf("job_id 가 있는 JSON 이 아니다: %v", err)}
	}
	job, claimed, err := s.store.claim(ctx, msg.JobID, s.now().UTC())
	if errors.Is(err, errNoJob) {
		s.log.Error("작업을 찾을 수 없습니다: job_id=" + msg.JobID)
		return nil
	}
	if errors.Is(err, errBusy) {
		s.log.Info(fmt.Sprintf("다른 소비자가 실행 중인 작업이라 %.0f초 뒤 다시 본다: job_id=%s", retryAfter.Seconds(), msg.JobID))
		return err
	}
	if err != nil {
		return err
	}
	if !claimed {
		s.log.Info("이미 끝난 작업이라 건너뛴다: job_id=" + msg.JobID)
		return nil
	}
	s.log.Info(fmt.Sprintf("마이그레이션 실행 시작: job=%s, org=%s, key=%s", job.ID, msg.TFCOrganization, maskKey(msg.TFCAPIKey)))
	beat, stopBeat := context.WithCancel(ctx)
	go func() {
		t := time.NewTicker(heartbeatEvery)
		defer t.Stop()
		for {
			select {
			case <-beat.Done():
				return
			case <-t.C:
				if err := s.store.heartbeat(ctx, job.ID, s.now()); err != nil {
					s.log.Warn("작업 갱신 시각 기록 실패: " + err.Error())
				}
			}
		}
	}()
	if err := s.orchestrator(msg.TFCAPIKey).execute(ctx, &job, msg.JobCreate); err != nil {
		s.log.Error(fmt.Sprintf("마이그레이션 실패: job=%s: %s", job.ID, err))
		job.Status, job.UpdatedAt = statusFailed, ptr(s.stamp())
	}
	stopBeat()
	if err := s.store.put(ctx, job); err != nil {
		s.log.Error(fmt.Sprintf("작업 상태 저장 실패 (job=%s): %s", job.ID, err))
	}
	s.log.Info("마이그레이션 완료: job_id=" + job.ID)
	return nil
}

// maskKey 는 로그에 남길 API 키다: 8자 이하는 앞 2자, 그보다 길면 앞 4자와 끝 4자.
func maskKey(k string) string {
	r := []rune(k)
	switch {
	case len(r) == 0:
		return "***"
	case len(r) <= 8:
		return string(r[:min(2, len(r))]) + stars(len(r)-2)
	default:
		return string(r[:4]) + stars(len(r)-8) + string(r[len(r)-4:])
	}
}

func stars(n int) string {
	b := make([]byte, max(n, 0))
	for i := range b {
		b[i] = '*'
	}
	return string(b)
}

func routes(s *service) http.Handler {
	storeDown := func(w http.ResponseWriter) {
		httpapi.Detail(w, http.StatusServiceUnavailable, "작업 저장소에 연결할 수 없습니다.")
	}
	tfcFail := func(w http.ResponseWriter, err error) {
		var te tfcError
		if errors.As(err, &te) {
			httpapi.Detail(w, or(te.status, 500), te.msg)
			return
		}
		httpapi.InternalError(w, s.log, err)
	}
	loadJob := func(w http.ResponseWriter, r *http.Request) (Job, bool) {
		job, err := s.store.get(r.Context(), r.PathValue("job_id"))
		switch {
		case errors.Is(err, errNoJob):
			httpapi.Detail(w, http.StatusNotFound, "마이그레이션 작업을 찾을 수 없습니다.")
			return job, false
		case err != nil:
			s.log.Error("작업 조회 중 저장소 오류: " + err.Error())
			storeDown(w)
			return job, false
		}
		return job, true
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		httpapi.JSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "migration-service"})
	})
	mux.HandleFunc("POST /api/v1/migration/validate-key", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		var v map[string]any
		if errs == nil {
			v, errs = httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "api_key", Required: true},
				httpapi.Spec{Name: "organization", Kind: httpapi.NullableString, Default: (*string)(nil)})
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		key, org := v["api_key"].(string), v["organization"].(*string)
		s.log.Info("API 키 검증: " + maskKey(key))
		orgs, err := newTFC(s.tfcBase, key).organizations(r.Context())
		res := ValidateKeyResponse{Organizations: []string{}}
		var te tfcError
		if err != nil && !errors.As(err, &te) {
			httpapi.InternalError(w, s.log, err) // TFC 에 닿지 않음: Python 도 예외가 그대로 올라가 500
			return
		}
		switch {
		case err != nil && te.status == 401:
			res.Error = ptr("유효하지 않거나 만료된 API 키입니다. 필요한 권한: read:workspaces, read:state-versions, read:variables, read:runs")
		case err != nil:
			res.Error = ptr(err.Error())
		case org != nil && *org != "" && !contains(orgs, *org):
			res.Error, res.Organizations = ptr(fmt.Sprintf("조직 '%s'에 대한 접근 권한이 없습니다.", *org)), orgs
		default:
			res.Valid, res.Organizations = true, nonNil(orgs)
			if org != nil && *org != "" {
				res.Organization = org
			}
		}
		httpapi.JSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /api/v1/migration/jobs", func(w http.ResponseWriter, r *http.Request) {
		req, errs := jobCreateBody(r)
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		s.log.Info(fmt.Sprintf("마이그레이션 작업 생성: org=%s, key=%s", req.TFCOrganization, maskKey(req.TFCAPIKey)))
		if err := s.store.check(r.Context()); err != nil {
			s.log.Error("영속 저장소 연결 실패: " + err.Error())
			httpapi.Detail(w, http.StatusServiceUnavailable, "작업 저장소에 연결할 수 없어 작업을 생성할 수 없습니다.")
			return
		}
		orgs, err := newTFC(s.tfcBase, req.TFCAPIKey).organizations(r.Context())
		var te tfcError
		if errors.As(err, &te) {
			httpapi.Detail(w, http.StatusUnauthorized, te.msg)
			return
		}
		if err != nil {
			httpapi.InternalError(w, s.log, err)
			return
		}
		if !contains(orgs, req.TFCOrganization) {
			httpapi.Detail(w, http.StatusForbidden, fmt.Sprintf("조직 '%s'에 대한 접근 권한이 없습니다.", req.TFCOrganization))
			return
		}
		job := Job{ID: "mig-" + randomHex(12), TFCOrganization: req.TFCOrganization, Status: statusPending, CreatedAt: s.stamp(),
			TotalWorkspaces: len(req.WorkspaceIDs), WorkspaceResults: []WorkspaceResult{}}
		if err := s.store.put(r.Context(), job); err != nil {
			httpapi.InternalError(w, s.log, err)
			return
		}
		if err := s.queue.send(r.Context(), job.ID, req); err != nil {
			httpapi.InternalError(w, s.log, err)
			return
		}
		httpapi.JSON(w, http.StatusCreated, job)
	})
	mux.HandleFunc("GET /api/v1/migration/jobs/{job_id}", func(w http.ResponseWriter, r *http.Request) {
		if job, ok := loadJob(w, r); ok {
			httpapi.JSON(w, http.StatusOK, job)
		}
	})
	mux.HandleFunc("GET /api/v1/migration/jobs/{job_id}/report", func(w http.ResponseWriter, r *http.Request) {
		job, ok := loadJob(w, r)
		if !ok {
			return
		}
		rep := Report{JobID: job.ID, TFCOrganization: job.TFCOrganization, TotalWorkspaces: job.TotalWorkspaces,
			Successful: job.CompletedWorkspaces, Failed: job.FailedWorkspaces, Skipped: job.SkippedWorkspaces,
			WorkspaceResults: job.WorkspaceResults, GeneratedAt: s.stamp()}
		for _, wr := range job.WorkspaceResults {
			rep.TotalStateVersions += wr.StateVersionsMigrated
			rep.TotalVariables += wr.VariablesMigrated
			rep.TotalRuns += wr.RunsMigrated
		}
		httpapi.JSON(w, http.StatusOK, rep)
	})
	mux.HandleFunc("POST /api/v1/migration/jobs/{job_id}/rollback", func(w http.ResponseWriter, r *http.Request) {
		job, ok := loadJob(w, r)
		if !ok {
			return
		}
		if job.Status != statusCompleted && job.Status != statusFailed {
			httpapi.Detail(w, http.StatusBadRequest, fmt.Sprintf("현재 상태(%s)에서는 롤백할 수 없습니다.", job.Status))
			return
		}
		s.orchestrator("").rollback(r.Context(), &job)
		if err := s.store.put(r.Context(), job); err != nil {
			s.log.Error(fmt.Sprintf("롤백 상태 저장 실패 (job=%s): %s", job.ID, err))
		}
		httpapi.JSON(w, http.StatusOK, map[string]string{"message": fmt.Sprintf("작업 %s 롤백이 완료되었습니다.", job.ID), "status": "rolled_back"})
	})
	keyAndOrg := []httpapi.Spec{{Name: "api_key", Required: true}, {Name: "organization", Required: true}}
	paging := []httpapi.Spec{{Name: "page_size", Kind: httpapi.Int, Default: int64(20)}, {Name: "page_number", Kind: httpapi.Int, Default: int64(1)}}
	mux.HandleFunc("GET /api/v1/migration/projects", func(w http.ResponseWriter, r *http.Request) {
		q, errs := httpapi.QueryValues(r, keyAndOrg...)
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		projects, err := newTFC(s.tfcBase, q["api_key"].(string)).projects(r.Context(), q["organization"].(string))
		if err != nil {
			tfcFail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, map[string]any{"projects": projects, "total": len(projects)})
	})
	mux.HandleFunc("GET /api/v1/migration/projects/{project_id}/workspaces", func(w http.ResponseWriter, r *http.Request) {
		q, errs := httpapi.QueryValues(r, append(append(append([]httpapi.Spec{}, keyAndOrg...), paging...),
			httpapi.Spec{Name: "all", Kind: httpapi.Bool, Default: false})...)
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		client := newTFC(s.tfcBase, q["api_key"].(string))
		size := min(int(q["page_size"].(int64)), 100) // TFC 최대 100
		if q["all"].(bool) {
			list, err := client.workspaces(r.Context(), q["organization"].(string), r.PathValue("project_id"), 100, 0)
			if err != nil {
				tfcFail(w, err)
				return
			}
			httpapi.JSON(w, http.StatusOK, map[string]any{"workspaces": list, "total": len(list), "pagination": nil})
			return
		}
		page := int(q["page_number"].(int64))
		list, err := client.workspaces(r.Context(), q["organization"].(string), r.PathValue("project_id"), size, max(page, 1))
		if err != nil {
			tfcFail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, map[string]any{"workspaces": list, "total": len(list),
			"pagination": map[string]int{"page_number": page, "page_size": size}})
	})
	mux.HandleFunc("GET /api/v1/migration/projects/{project_id}/match", func(w http.ResponseWriter, r *http.Request) {
		q, errs := httpapi.QueryValues(r, keyAndOrg...)
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		projects, err := newTFC(s.tfcBase, q["api_key"].(string)).projects(r.Context(), q["organization"].(string))
		if err != nil {
			tfcFail(w, err)
			return
		}
		var found *tfcProject
		for i := range projects {
			if projects[i].ID == r.PathValue("project_id") {
				found = &projects[i]
			}
		}
		if found == nil {
			httpapi.Detail(w, http.StatusNotFound, fmt.Sprintf("프로젝트 '%s'를 찾을 수 없습니다.", r.PathValue("project_id")))
			return
		}
		platform, err := s.matchPlatformProject(r.Context(), found.Name)
		if err != nil {
			httpapi.InternalError(w, s.log, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, map[string]any{"tfc_project": found, "platform_project": platform, "matched": platform != nil})
	})
	mux.HandleFunc("GET /api/v1/migration/workspaces", func(w http.ResponseWriter, r *http.Request) {
		q, errs := httpapi.QueryValues(r, append(append([]httpapi.Spec{}, keyAndOrg...), paging...)...)
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		list, err := newTFC(s.tfcBase, q["api_key"].(string)).workspaces(r.Context(), q["organization"].(string), "",
			int(q["page_size"].(int64)), max(int(q["page_number"].(int64)), 1))
		if err != nil {
			tfcFail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, map[string]any{"workspaces": list, "total": len(list)})
	})
	return httpapi.Router(mux)
}

// matchPlatformProject 는 이름이 같은 플랫폼 프로젝트다 (Python PlatformClient: 목록 응답의 "projects" 에서 찾는다).
func (s *service) matchPlatformProject(ctx context.Context, name string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.workspaceURL+"/api/v1/projects/?"+url.Values{"name": {name}}.Encode(), nil)
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("workspace 서비스 프로젝트 목록: %s", resp.Status)
	}
	var body map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err // Python 도 목록이 객체가 아니면 500
	}
	var projects []map[string]any
	if raw, ok := body["projects"]; ok {
		if err := json.Unmarshal(raw, &projects); err != nil {
			return nil, err
		}
	}
	for _, p := range projects {
		if p["name"] == name {
			return p, nil
		}
	}
	return nil, nil
}

// jobCreateBody 는 MigrationJobCreate 다.
func jobCreateBody(r *http.Request) (JobCreate, []httpapi.ValidationError) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		return JobCreate{}, errs
	}
	v, errs := httpapi.Validate(obj, []any{"body"},
		httpapi.Spec{Name: "tfc_api_key", Required: true}, httpapi.Spec{Name: "tfc_organization", Required: true},
		httpapi.Spec{Name: "workspace_ids", Kind: httpapi.StringList, Default: []string{}},
		httpapi.Spec{Name: "include_run_history", Kind: httpapi.Bool, Default: false},
		httpapi.Spec{Name: "target_project_id", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "vcs_provider_id", Kind: httpapi.NullableString, Default: (*string)(nil)},
		httpapi.Spec{Name: "max_concurrent", Kind: httpapi.NullableInt, Default: (*int64)(nil)})
	if errs != nil {
		return JobCreate{}, errs
	}
	return JobCreate{TFCAPIKey: v["tfc_api_key"].(string), TFCOrganization: v["tfc_organization"].(string),
		WorkspaceIDs: v["workspace_ids"].([]string), IncludeRunHistory: v["include_run_history"].(bool),
		TargetProjectID: v["target_project_id"].(*string), VCSProviderID: v["vcs_provider_id"].(*string),
		MaxConcurrent: v["max_concurrent"].(*int64)}, nil
}

// randomHex 는 Python uuid.uuid4().hex[:n] 과 같은 꼴이다.
func randomHex(n int) string {
	b := make([]byte, (n+1)/2)
	rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

func or[T comparable](v, fallback T) T {
	var zero T
	if v == zero {
		return fallback
	}
	return v
}
