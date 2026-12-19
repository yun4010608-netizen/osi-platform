// Package secret 은 시크릿 서비스(Python osi.secret, 루프백 :8004)를 옮긴 것이다.
// 메타데이터는 MySQL secret_metadata, 값은 SECRET_BACKEND_TYPE 의 백엔드(local: secret_values 에 AES-256-GCM,
// vault: KV v2, aws: Secrets Manager)에 둔다. 경로는 {prefix}/{organizations|projects|workspaces}/{id}/secrets/{name}.
package secret

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"

	"osi/internal/httpapi"
	"osi/internal/logging"
	"osi/internal/mysql"
)

var hex64 = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)

// handler 는 HTTP 핸들러이면서, 끝낼 때 감사 로그를 비우고 DB 를 닫는다 (실행기가 Close 를 부른다).
type handler struct {
	http.Handler
	closers []io.Closer
}

func (h handler) Close() error {
	var errs []error
	for _, c := range h.closers {
		errs = append(errs, c.Close())
	}
	return errors.Join(errs...)
}

// New 는 secret 서비스를 만든다. 설정은 Python secret/config.py 와 같은 SECRET_ 환경 변수다.
// Python security_check 가 하던 secret 점검(local 백엔드의 키 형식)도 여기서 한다.
func New(getenv func(string) string) (http.Handler, error) {
	log := logging.New(os.Stdout, "secret-manager", "osi.secret")
	production, err := mysql.Production(getenv)
	if err != nil {
		return nil, err
	}
	backendType := or(getenv("SECRET_BACKEND_TYPE"), "local")
	if backendType != "vault" && backendType != "aws" {
		if !hex64.MatchString(getenv("SECRET_ENCRYPTION_KEY")) {
			return nil, errors.New("SECRET_ENCRYPTION_KEY: local 백엔드는 64자 hex(32바이트) 키가 필요합니다.")
		}
		if production {
			log.Warn("SECRET_BACKEND_TYPE: local 백엔드는 값을 MySQL 에 암호화해 둔다. 운영은 aws(Secrets Manager)나 vault 를 권장한다.")
		}
	}
	db, err := mysql.Open(getenv, mysql.Settings{
		Host: or(getenv("SECRET_MYSQL_HOST"), "localhost"), Port: or(getenv("SECRET_MYSQL_PORT"), "3306"),
		User: or(getenv("SECRET_MYSQL_USER"), "root"), Password: or(getenv("SECRET_MYSQL_PASSWORD"), "password"),
		Database: or(getenv("SECRET_MYSQL_DATABASE"), "osi_platform"),
	})
	if err != nil {
		return nil, err
	}
	// secret 테이블은 0001 이후 바뀌지 않았다
	if err := mysql.SchemaReady(db, getenv, "0001"); err != nil {
		db.Close()
		return nil, err
	}
	region := or(getenv("SECRET_AWS_REGION"), "ap-northeast-2")
	ctx := context.Background()

	var b backend
	switch backendType {
	case "vault":
		b = vaultBackend{url: or(getenv("SECRET_VAULT_URL"), "http://localhost:8200"), mount: or(getenv("SECRET_VAULT_MOUNT_POINT"), "secret"),
			staticToken: getenv("SECRET_VAULT_TOKEN"), tokenFile: or(getenv("VAULT_TOKEN_FILE"), "/vault/secrets/token"),
			http: &http.Client{Timeout: 30 * time.Second}, log: log}
	case "aws":
		cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
		if err != nil {
			db.Close()
			return nil, err
		}
		b = awsBackend{api: secretsmanager.NewFromConfig(cfg)}
	default:
		backendType = "local"
		key, err := newSealer(getenv("SECRET_ENCRYPTION_KEY"))
		if err != nil {
			db.Close()
			return nil, err
		}
		b = localBackend{db: db, key: key}
	}
	connected := b.connected(ctx)
	log.Info("시크릿 백엔드 초기화: type=" + backendType + ", connected=" + strconv.FormatBool(connected))

	var audit *auditLogger
	if bucket := getenv("SECRET_AUDIT_S3_BUCKET"); bucket != "" {
		cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(region))
		if err != nil {
			db.Close()
			return nil, err
		}
		every, err1 := strconv.Atoi(or(getenv("SECRET_AUDIT_FLUSH_INTERVAL"), "5"))
		batch, err2 := strconv.Atoi(or(getenv("SECRET_AUDIT_BATCH_SIZE"), "100"))
		if err := errors.Join(err1, err2); err != nil {
			db.Close()
			return nil, err
		}
		client := s3.NewFromConfig(cfg, func(o *s3.Options) { o.UsePathStyle = o.BaseEndpoint != nil })
		audit = &auditLogger{s3: client, bucket: bucket, kms: getenv("SECRET_AUDIT_KMS_KEY_ID"), batch: batch,
			every: time.Duration(every) * time.Second, log: log, now: time.Now}
		audit.start()
	}

	svc := service{db: db, backend: b, prefix: or(getenv("SECRET_SECRET_PATH_PREFIX"), "osi-platform"), audit: audit, log: log, now: time.Now}
	return handler{Handler: routes(svc, backendType, connected), closers: []io.Closer{audit, db}}, nil
}

var scopes = []string{"organization", "project", "workspace"}

func routes(svc service, backendType string, connected bool) http.Handler {
	notFound := func(w http.ResponseWriter) {
		httpapi.Detail(w, http.StatusNotFound, "시크릿을 찾을 수 없습니다.")
	}
	reply := func(w http.ResponseWriter, status int, v any, err error) {
		switch {
		case errors.Is(err, errNotFound):
			notFound(w)
		case err != nil:
			httpapi.InternalError(w, svc.log, err)
		default:
			httpapi.JSON(w, status, v)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		backendStatus, overall, errText := "ok", "ok", any(nil)
		if !connected {
			backendStatus, overall, errText = "error", "degraded", "backend not connected"
		}
		httpapi.JSON(w, http.StatusOK, struct {
			Status           string         `json:"status"`
			Service          string         `json:"service"`
			Services         map[string]any `json:"services"`
			BackendType      string         `json:"backend_type"`
			BackendConnected bool           `json:"backend_connected"`
		}{overall, "secret-manager", map[string]any{"backend": struct {
			Status    string `json:"status"`
			LatencyMS any    `json:"latency_ms"`
			Error     any    `json:"error"`
		}{backendStatus, nil, errText}}, backendType, connected})
	})
	mux.HandleFunc("POST /api/v1/secrets/{$}", func(w http.ResponseWriter, r *http.Request) {
		obj, errs := httpapi.Object(r)
		if errs == nil {
			var v map[string]any
			v, errs = httpapi.Validate(obj, []any{"body"},
				httpapi.Spec{Name: "name", Required: true}, httpapi.Spec{Name: "value", Required: true},
				httpapi.Spec{Name: "scope", Kind: httpapi.Enum, Required: true, Values: scopes},
				httpapi.Spec{Name: "scope_id", Required: true},
				httpapi.Spec{Name: "sensitive", Kind: httpapi.Bool, Default: true},
				httpapi.Spec{Name: "description", Kind: httpapi.NullableString, Default: (*string)(nil)})
			if errs == nil {
				name := v["name"].(string)
				res, err := svc.create(r.Context(), name, v["value"].(string), v["scope"].(string), v["scope_id"].(string),
					v["sensitive"].(bool), v["description"].(*string))
				if errors.Is(err, errConflict) {
					httpapi.Detail(w, http.StatusConflict, "같은 범위에 이름이 '"+name+"' 인 시크릿이 이미 있습니다.")
					return
				}
				reply(w, http.StatusCreated, res, err)
				return
			}
		}
		httpapi.Validation(w, errs)
	})
	mux.HandleFunc("GET /api/v1/secrets/{$}", func(w http.ResponseWriter, r *http.Request) {
		q, errs := httpapi.RequiredQuery(r, "scope", "scope_id")
		if raw, ok := q["scope"]; ok {
			if _, verr := httpapi.Convert(raw, []any{"query", "scope"}, httpapi.Spec{Kind: httpapi.Enum, Values: scopes}); verr != nil {
				errs = append([]httpapi.ValidationError{*verr}, errs...)
			}
		}
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		res, err := svc.list(r.Context(), q["scope"], q["scope_id"])
		reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("POST /api/v1/secrets/resolve", func(w http.ResponseWriter, r *http.Request) {
		b, errs := httpapi.StringBody(r, httpapi.Required("workspace_id"), httpapi.Required("project_id"), httpapi.Required("organization_id"))
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		res, err := svc.resolve(r.Context(), b["workspace_id"], b["project_id"], b["organization_id"])
		reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("GET /api/v1/secrets/{secret_id}", func(w http.ResponseWriter, r *http.Request) {
		res, err := svc.get(r.Context(), r.PathValue("secret_id"))
		reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("PUT /api/v1/secrets/{secret_id}", func(w http.ResponseWriter, r *http.Request) {
		b, errs := httpapi.StringBody(r, httpapi.Required("value"))
		if errs != nil {
			httpapi.Validation(w, errs)
			return
		}
		res, err := svc.rotate(r.Context(), r.PathValue("secret_id"), b["value"])
		reply(w, http.StatusOK, res, err)
	})
	mux.HandleFunc("DELETE /api/v1/secrets/{secret_id}", func(w http.ResponseWriter, r *http.Request) {
		switch err := svc.delete(r.Context(), r.PathValue("secret_id")); {
		case errors.Is(err, errNotFound):
			notFound(w)
		case err != nil:
			httpapi.InternalError(w, svc.log, err)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	})
	return httpapi.Router(mux)
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
