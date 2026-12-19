// Package state 는 OpenTofu 상태 서비스(Python osi.state, 루프백 :8001)를 옮긴 것이다.
// 상태 파일은 S3(버전 관리, SSE-KMS)에 organizations/{조직}/workspaces/{이름}/state.tfstate 로 둔다.
// 이름은 요청마다 workspace 서비스에서 받는다. 이름 변경·삭제 중에는 Redis 의 쓰기 차단 표시로 모든 인스턴스가 쓰기를 423 으로 막는다.
package state

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/redis/go-redis/v9"

	"osi/internal/awsconf"
	"osi/internal/httpapi"
	"osi/internal/logging"
	"osi/internal/mysql"
)

// New 는 state 서비스 핸들러를 만든다. 설정은 Python state/config.py 와 같은 STATE_ 환경 변수다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "state-manager", "osi.state")
	// Python security_check 의 state 점검: 운영은 Redis 전송 중 암호화 (2단계에서 빠뜨렸다)
	production, err := mysql.Production(getenv)
	if err != nil {
		return nil, err
	}
	if production && !strings.HasPrefix(or(getenv("STATE_REDIS_URL"), "redis://localhost:6379/0"), "rediss://") {
		return nil, errors.New("STATE_REDIS_URL: 운영에서는 rediss:// (ElastiCache 전송 중 암호화) 여야 합니다.")
	}
	warnBytes, err := strconv.Atoi(or(getenv("STATE_STATE_SIZE_WARNING_BYTES"), strconv.Itoa(100*1024*1024)))
	if err != nil {
		return nil, err
	}
	ttl, err := strconv.Atoi(or(getenv("STATE_WRITE_BLOCK_TTL_SECONDS"), "900"))
	if err != nil {
		return nil, err
	}
	region := or(getenv("STATE_S3_REGION"), "ap-northeast-2")
	settings := awsconf.Settings{
		Mode:           or(getenv("STATE_AUTH_MODE"), "local"),
		Profile:        or(getenv("STATE_AWS_PROFILE"), "default"),
		Region:         region,
		AuthServiceURL: or(getenv("STATE_AUTH_SERVICE_URL"), "http://localhost:8006"),
		OIDCRoleARN:    getenv("STATE_OIDC_ROLE_ARN"),
		AssumeRoleARN:  getenv("STATE_ASSUME_ROLE_ARN"),
	}
	bucketName := or(getenv("STATE_S3_BUCKET"), "osi-platform-state")
	log.Info("State Manager 설정: s3_bucket=" + bucketName + ", s3_region=" + region + ", auth_mode=" + settings.Mode)
	cfg, err := awsconf.Load(context.Background(), settings, log)
	if err != nil {
		return nil, err
	}
	endpoint := getenv("STATE_S3_ENDPOINT_URL")
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if endpoint != "" {
			o.BaseEndpoint = &endpoint
		}
		// moto 같은 S3 호환 주소는 버킷을 경로에 둔다 (botocore 도 사용자 지정 주소에서는 경로 방식)
		o.UsePathStyle = o.BaseEndpoint != nil
		// 응답 체크섬이 없을 때 SDK 가 JSON 이 아닌 DEBUG 줄을 남기지 않게 한다
		o.DisableLogOutputChecksumValidationSkipped = true
	})
	opt, err := redis.ParseURL(or(getenv("STATE_REDIS_URL"), "redis://localhost:6379/0"))
	if err != nil {
		return nil, err
	}
	svc := service{
		s3: bucket{api: client, name: bucketName, kmsKeyID: getenv("STATE_KMS_KEY_ID"), warnBytes: warnBytes,
			log: log, now: time.Now, deleteBatch: 1000},
		guard:        redisGuard{client: redis.NewClient(opt), ttl: time.Duration(ttl) * time.Second},
		workspaceURL: or(getenv("STATE_WORKSPACE_SERVICE_URL"), "http://localhost:8005"),
		// workspace 서비스의 리다이렉트(끝 슬래시 307)는 따라가지 않는다 (Python httpx 기본값과 같다)
		http: &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		log:  log,
	}
	return handler(svc), nil
}

func handler(svc service) http.Handler {
	// fail 은 Python 라우트의 예외 처리다: HTTPException 은 그 상태, RuntimeError 는 500 {"detail": 메시지}, 그 밖은 500 text/plain.
	fail := func(w http.ResponseWriter, err error, runtimeAsDetail bool) {
		var he httpError
		var rt runtimeError
		switch {
		case errors.As(err, &he):
			httpapi.Detail(w, he.status, he.detail)
		case runtimeAsDetail && errors.As(err, &rt):
			httpapi.Detail(w, http.StatusInternalServerError, rt.msg)
		default:
			httpapi.InternalError(w, svc.log, err)
		}
	}
	reply := func(w http.ResponseWriter, v any, err error) {
		if err != nil {
			fail(w, err, false)
			return
		}
		httpapi.JSON(w, http.StatusOK, v)
	}
	done := func(w http.ResponseWriter, err error, detail string) {
		if err != nil {
			fail(w, err, true)
			return
		}
		httpapi.JSON(w, http.StatusOK, map[string]string{"detail": detail})
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		httpapi.JSON(w, http.StatusOK, map[string]any{"status": "ok", "service": "state-manager", "services": map[string]any{}})
	})
	mux.HandleFunc("POST /api/v1/state/rename", func(w http.ResponseWriter, r *http.Request) {
		b, errs := httpapi.StringBody(r, httpapi.Required("workspace_id"), httpapi.Required("old_org_name"),
			httpapi.Required("old_workspace_name"), httpapi.Required("new_org_name"), httpapi.Required("new_workspace_name"))
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		err := svc.renameWorkspace(r.Context(), b["workspace_id"], b["old_org_name"], b["old_workspace_name"], b["new_org_name"], b["new_workspace_name"])
		done(w, err, "State key renamed successfully")
	})
	mux.HandleFunc("POST /api/v1/state/rename-organization", func(w http.ResponseWriter, r *http.Request) {
		b, workspaces, errs := renameOrganizationBody(r)
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		err := svc.renameOrganization(r.Context(), b["organization_id"], b["old_org_name"], b["new_org_name"], workspaces)
		done(w, err, "Organization state keys renamed successfully")
	})
	mux.HandleFunc("DELETE /api/v1/state/{workspace_id}", func(w http.ResponseWriter, r *http.Request) {
		done(w, svc.deleteState(r.Context(), r.PathValue("workspace_id")), "State deleted successfully")
	})
	mux.HandleFunc("POST /api/v1/state/{workspace_id}/invalidate", func(w http.ResponseWriter, r *http.Request) {
		// 호환용: 이름 캐시를 두지 않으므로 할 일이 없다 (workspace 서비스가 아직 부른다)
		httpapi.JSON(w, http.StatusOK, map[string]string{"detail": "Cache invalidated"})
	})
	mux.HandleFunc("GET /api/v1/state/{workspace_id}/resources", func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.getResources(r.Context(), r.PathValue("workspace_id"))
		reply(w, res, err)
	})
	mux.HandleFunc("GET /api/v1/state/{workspace_id}", func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.getState(r.Context(), r.PathValue("workspace_id"), httpapi.OptionalQuery(r, "version_id"))
		reply(w, res, err)
	})
	mux.HandleFunc("PUT /api/v1/state/{workspace_id}", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			fail(w, err, false)
			return
		}
		res, err := svc.updateState(r.Context(), r.PathValue("workspace_id"), body,
			httpapi.OptionalQuery(r, "run_id"), httpapi.OptionalQuery(r, "user_id"))
		reply(w, res, err)
	})
	mux.HandleFunc("GET /api/v1/state/{workspace_id}/versions", func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.listVersions(r.Context(), r.PathValue("workspace_id"))
		reply(w, res, err)
	})
	mux.HandleFunc("GET /api/v1/state/{workspace_id}/diff", func(w http.ResponseWriter, r *http.Request) {
		q, errs := httpapi.RequiredQuery(r, "version1", "version2")
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		res, err := svc.diffVersions(r.Context(), r.PathValue("workspace_id"), q["version1"], q["version2"])
		reply(w, res, err)
	})
	return httpapi.Router(mux)
}

// renameOrganizationBody 는 RenameOrganizationRequest(workspaces: list[{id, name}] | None) 를 pydantic 처럼 읽는다.
func renameOrganizationBody(r *http.Request) (map[string]string, []workspaceRef, []httpapi.ValidationError) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		return nil, nil, errs
	}
	b, errs := httpapi.Strings(obj, []any{"body"}, httpapi.Required("organization_id"),
		httpapi.Required("old_org_name"), httpapi.Required("new_org_name"))
	var workspaces []workspaceRef
	if raw, ok := obj["workspaces"]; ok && raw != nil {
		list, ok := raw.([]any)
		if !ok {
			return nil, nil, append(errs, httpapi.NotList([]any{"body", "workspaces"}, raw))
		}
		workspaces = []workspaceRef{}
		for i, item := range list {
			loc := []any{"body", "workspaces", i}
			m, ok := item.(map[string]any)
			if !ok {
				errs = append(errs, httpapi.NotObject(loc, item))
				continue
			}
			ref, itemErrs := httpapi.Strings(m, loc, httpapi.Required("id"), httpapi.Required("name"))
			errs = append(errs, itemErrs...)
			workspaces = append(workspaces, workspaceRef{ref["id"], ref["name"]})
		}
	}
	if errs != nil {
		return nil, nil, errs
	}
	return b, workspaces, nil
}
