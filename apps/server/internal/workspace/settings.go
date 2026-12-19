package workspace

import (
	"database/sql"
	"errors"
	"net/http"
	"regexp"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// 백엔드 설정 (Python routes/admin_settings.py, /api/v1/admin/backend-settings). 연결 시험 셋은 conntest.go.
func (s *service) settingsRoutes(mux *http.ServeMux) {
	p := "/api/v1/admin/backend-settings"
	mux.HandleFunc("GET "+p, s.getBackendSettings)
	mux.HandleFunc("PUT "+p, s.updateBackendSettings)
	mux.HandleFunc("POST "+p+"/test-s3", s.testS3)
	mux.HandleFunc("POST "+p+"/test-dynamodb", s.testDynamoDB)
	mux.HandleFunc("POST "+p+"/test-aws-auth", s.testAWSAuth)
}

const settingsColumns = `s3_bucket, s3_region, s3_endpoint_url, kms_key_id, dynamodb_table, dynamodb_region, auth_mode, aws_profile,
	oidc_role_arn, oidc_issuer_url, assume_role_arn, state_retention_days, auto_cleanup_enabled, updated_at, updated_by`

func (s *service) getBackendSettings(w http.ResponseWriter, r *http.Request) {
	s.replySettings(w, r)
}

func (s *service) replySettings(w http.ResponseWriter, r *http.Request) {
	var bucket, region, table, tableRegion string
	var endpoint, kms, mode, profile, oidcRole, issuer, assumeRole, updatedBy sql.NullString
	var retention int64
	var cleanup bool
	var updated sql.NullTime
	err := s.db.QueryRowContext(r.Context(), "SELECT "+settingsColumns+" FROM global_backend_settings WHERE id = 'global'").Scan(
		&bucket, &region, &endpoint, &kms, &table, &tableRegion, &mode, &profile, &oidcRole, &issuer, &assumeRole, &retention, &cleanup,
		&updated, &updatedBy)
	if errors.Is(err, sql.ErrNoRows) {
		bucket, region, table, tableRegion, retention = "osi-platform-state", "ap-northeast-2", "osi-platform-locks", "ap-northeast-2", 30
		mode, profile = sql.NullString{String: "local", Valid: true}, sql.NullString{String: "default", Valid: true}
	} else if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	// auth_mode 는 str (기본 local): NULL 이면 pydantic 이 거절하지만 컬럼이 NOT NULL 기본값이라 오지 않는다
	httpapi.JSON(w, http.StatusOK, pyjson.KV("s3_bucket", bucket, "s3_region", region, "s3_endpoint_url", nullString(endpoint),
		"kms_key_id", nullString(kms), "dynamodb_table", table, "dynamodb_region", tableRegion, "auth_mode", or(mode.String, "local"),
		"aws_profile", nullString(profile), "oidc_role_arn", nullString(oidcRole), "oidc_issuer_url", nullString(issuer),
		"assume_role_arn", nullString(assumeRole), "state_retention_days", retention, "auto_cleanup_enabled", cleanup,
		"updated_at", nullTime(updated), "updated_by", nullString(updatedBy)))
}

var roleARN = regexp.MustCompile(`^arn:aws:iam::\d{12}:role/.+`)

func (s *service) updateBackendSettings(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	v := map[string]*string{}
	if errs == nil {
		for _, f := range []str{
			{name: "s3_bucket", required: true, min: 1, max: 255}, {name: "s3_region", required: true, min: 1, max: 50},
			{name: "s3_endpoint_url", nullable: true, max: 500}, {name: "kms_key_id", nullable: true, max: 500},
			{name: "dynamodb_table", required: true, min: 1, max: 255}, {name: "dynamodb_region", required: true, min: 1, max: 50},
			{name: "auth_mode", def: ptr("local"), max: 20}, {name: "aws_profile", nullable: true, def: ptr("default"), max: 255},
			{name: "oidc_role_arn", nullable: true, max: 500}, {name: "oidc_issuer_url", nullable: true, max: 500},
			{name: "assume_role_arn", nullable: true, max: 500},
		} {
			val, e := f.read(obj, []any{"body"})
			if e != nil {
				errs = append(errs, *e)
				continue
			}
			if f.name == "auth_mode" && *val != "local" && *val != "oidc" && *val != "assume_role" {
				errs = append(errs, valueError([]any{"body", "auth_mode"}, "auth_mode must be 'local', 'oidc', or 'assume_role'", *val))
				continue
			}
			v[f.name] = val
		}
		// 저장하지 않지만 검증은 한다 (Python 라우트는 이 둘을 쓰지 않는다)
		if raw, ok := obj["state_retention_days"]; ok && raw != nil {
			n, e := httpapi.Convert(raw, []any{"body", "state_retention_days"}, httpapi.Spec{Name: "state_retention_days", Kind: httpapi.Int})
			if e != nil {
				errs = append(errs, *e)
			} else if n.(int64) < 1 {
				errs = append(errs, httpapi.ValidationError{Type: "greater_than_equal", Loc: []any{"body", "state_retention_days"},
					Msg: "Input should be greater than or equal to 1", Input: raw})
			}
		}
		if raw, ok := obj["auto_cleanup_enabled"]; ok && raw != nil {
			if _, e := httpapi.Convert(raw, []any{"body", "auto_cleanup_enabled"}, httpapi.Spec{Name: "auto_cleanup_enabled", Kind: httpapi.Bool}); e != nil {
				errs = append(errs, *e)
			}
		}
		if errs == nil {
			if msg := authFieldsError(v); msg != "" {
				errs = append(errs, valueError([]any{"body"}, msg, obj))
			}
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	// 한 문장 upsert: 처음 두 요청이 겹쳐도 500 이 나지 않는다 (Python 은 확인 후 넣기라 진 쪽이 PK 중복 500)
	_, err := s.db.ExecContext(r.Context(), `INSERT INTO global_backend_settings (id, s3_bucket, s3_region, s3_endpoint_url, kms_key_id,
		dynamodb_table, dynamodb_region, auth_mode, aws_profile, oidc_role_arn, oidc_issuer_url, assume_role_arn, state_retention_days,
		auto_cleanup_enabled, updated_at, updated_by) VALUES ('global', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 30, 0, ?, ?)
		ON DUPLICATE KEY UPDATE s3_bucket = VALUES(s3_bucket), s3_region = VALUES(s3_region), s3_endpoint_url = VALUES(s3_endpoint_url),
		kms_key_id = VALUES(kms_key_id), dynamodb_table = VALUES(dynamodb_table), dynamodb_region = VALUES(dynamodb_region),
		auth_mode = VALUES(auth_mode), aws_profile = VALUES(aws_profile), oidc_role_arn = VALUES(oidc_role_arn),
		oidc_issuer_url = VALUES(oidc_issuer_url), assume_role_arn = VALUES(assume_role_arn), updated_at = VALUES(updated_at),
		updated_by = VALUES(updated_by)`,
		v["s3_bucket"], v["s3_region"], v["s3_endpoint_url"], v["kms_key_id"], v["dynamodb_table"], v["dynamodb_region"], v["auth_mode"],
		v["aws_profile"], v["oidc_role_arn"], v["oidc_issuer_url"], v["assume_role_arn"], utcnow(), callerFrom(r).actor())
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	s.replySettings(w, r)
}

// authFieldsError 는 GlobalBackendSettingsUpdate 의 model_validator 다. local 이면 aws_profile 이 비었을 때 "default" 로 채운다.
func authFieldsError(v map[string]*string) string {
	empty := func(k string) bool { return v[k] == nil || *v[k] == "" }
	switch *v["auth_mode"] {
	case "local":
		if empty("aws_profile") {
			v["aws_profile"] = ptr("default")
		}
	case "oidc", "assume_role":
		mode := map[string]string{"oidc": "OIDC", "assume_role": "assume_role"}[*v["auth_mode"]]
		if empty("oidc_role_arn") {
			return "oidc_role_arn is required for " + mode + " mode"
		}
		if empty("oidc_issuer_url") {
			return "oidc_issuer_url is required for " + mode + " mode"
		}
		if *v["auth_mode"] == "assume_role" && empty("assume_role_arn") {
			return "assume_role_arn is required for assume_role mode"
		}
		arns := []string{"oidc_role_arn"}
		if *v["auth_mode"] == "assume_role" {
			arns = append(arns, "assume_role_arn")
		}
		for _, k := range arns {
			if !roleARN.MatchString(*v[k]) {
				return *v[k] + " is not a valid IAM Role ARN"
			}
		}
		if issuer := *v["oidc_issuer_url"]; len(issuer) < 8 || issuer[:8] != "https://" {
			return issuer + " must be a valid HTTPS URL"
		}
	}
	return ""
}

// valueError 는 pydantic 검증기의 ValueError 다.
func valueError(loc []any, msg string, input any) httpapi.ValidationError {
	return httpapi.ValidationError{Type: "value_error", Loc: loc, Msg: "Value error, " + msg, Input: input}
}
