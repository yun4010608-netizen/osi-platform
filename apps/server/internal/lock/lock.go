// Package lock 은 워크스페이스 잠금 서비스(Python osi.lock, 루프백 :8002)를 옮긴 것이다.
// 잠금은 DynamoDB 의 조건부 쓰기로 잡고 푼다. 같은 테이블을 Python 판과 함께 쓰므로 항목 형식이 같다:
// {LockID, locked_by, locked_at, expires_at, run_id, operation}, 시각은 Python isoformat().
package lock

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"

	"osi/internal/awsconf"
	"osi/internal/httpapi"
	"osi/internal/logging"
)

// New 는 lock 서비스 핸들러를 만든다. 설정은 Python lock/config.py 와 같은 LOCK_ 환경 변수다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "lock-manager", "osi.lock.config")
	ttl, err := strconv.Atoi(or(getenv("LOCK_LOCK_TTL_SECONDS"), "3600"))
	if err != nil {
		return nil, err
	}
	table := or(getenv("LOCK_DYNAMODB_TABLE"), "osi-platform-locks")
	settings := awsconf.Settings{
		Mode:           or(getenv("LOCK_AUTH_MODE"), "local"),
		Profile:        or(getenv("LOCK_AWS_PROFILE"), "default"),
		Region:         or(getenv("LOCK_AWS_REGION"), "ap-northeast-2"),
		AuthServiceURL: or(getenv("LOCK_AUTH_SERVICE_URL"), "http://localhost:8006"),
		OIDCRoleARN:    getenv("LOCK_OIDC_ROLE_ARN"),
		AssumeRoleARN:  getenv("LOCK_ASSUME_ROLE_ARN"),
	}
	log.Info("Lock Manager 설정: dynamodb_table=" + table + ", aws_region=" + settings.Region + ", auth_mode=" + settings.Mode)
	cfg, err := awsconf.Load(context.Background(), settings, log)
	if err != nil {
		return nil, err
	}
	svc := service{
		db:  dynamo{api: dynamodb.NewFromConfig(cfg), table: table},
		ttl: time.Duration(ttl) * time.Second,
		now: time.Now,
	}
	return handler(svc, logging.New(os.Stdout, "lock-manager", "osi.lock.routes")), nil
}

func handler(svc service, log interface{ Error(string, ...any) }) http.Handler {
	fail := func(w http.ResponseWriter, err error) {
		log.Error("요청 처리 실패", "error", err.Error())
		httpapi.InternalError(w, nil, err)
	}
	// respond 는 결과를 그대로, 거절이면 FastAPI HTTPException(detail=결과) 로 낸다.
	respond := func(w http.ResponseWriter, res Response, err error, rejected bool, status int) {
		switch {
		case err != nil:
			fail(w, err)
		case rejected:
			httpapi.Detail(w, status, res)
		default:
			httpapi.JSON(w, http.StatusOK, res)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		httpapi.JSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "lock-manager", "services": map[string]any{}})
	})
	mux.HandleFunc("GET /api/v1/locks", func(w http.ResponseWriter, r *http.Request) {
		locks, err := svc.list(r.Context())
		if err != nil {
			fail(w, err)
			return
		}
		httpapi.JSON(w, http.StatusOK, locks)
	})
	mux.HandleFunc("GET /api/v1/locks/{workspace_id}", func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.status(r.Context(), r.PathValue("workspace_id"))
		respond(w, res, err, false, 0)
	})
	mux.HandleFunc("POST /api/v1/locks/{workspace_id}/lock", func(w http.ResponseWriter, r *http.Request) {
		body, errs := httpapi.StringBody(r, httpapi.Required("user_id"), httpapi.Required("run_id"), httpapi.Optional("operation", "plan"))
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		res, err := svc.acquire(r.Context(), r.PathValue("workspace_id"), body["user_id"], body["run_id"], body["operation"])
		respond(w, res, err, !res.Locked, http.StatusConflict)
	})
	mux.HandleFunc("DELETE /api/v1/locks/{workspace_id}/lock", func(w http.ResponseWriter, r *http.Request) {
		userID, runID := httpapi.Query(r, "user_id"), httpapi.Query(r, "run_id")
		if userID == "" && runID == "" {
			httpapi.Detail(w, http.StatusBadRequest, "run_id 또는 user_id 가 필요합니다.")
			return
		}
		res, err := svc.release(r.Context(), r.PathValue("workspace_id"), userID, runID)
		respond(w, res, err, res.Locked, http.StatusForbidden)
	})
	mux.HandleFunc("POST /api/v1/locks/{workspace_id}/lock/transfer", func(w http.ResponseWriter, r *http.Request) {
		body, errs := httpapi.StringBody(r, httpapi.Required("from_run_id"), httpapi.Required("to_run_id"),
			httpapi.Optional("user_id", ""), httpapi.Optional("operation", "apply"))
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		res, err := svc.transfer(r.Context(), r.PathValue("workspace_id"), body["from_run_id"], body["to_run_id"], body["user_id"], body["operation"])
		respond(w, res, err, !res.Locked, http.StatusConflict)
	})
	mux.HandleFunc("POST /api/v1/locks/{workspace_id}/force-unlock", func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.forceUnlock(r.Context(), r.PathValue("workspace_id"))
		respond(w, res, err, false, 0)
	})
	return httpapi.Router(mux)
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
