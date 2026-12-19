package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// 백엔드 설정의 연결 시험 (Python routes/admin_settings.py test-s3·test-dynamodb, services/aws_auth_test.py).
// 늘 200 이고 실패는 success=false 와 문구다. AWS 가 돌려준 오류 문구는 boto3 와 같고, SDK 자체 오류(자격 증명 없음·연결 실패)
// 문구는 다르다.

const (
	connTimeout  = 10 * time.Second // botocore Config(connect_timeout=10, read_timeout=10)
	chainTimeout = 15 * time.Second // assume_role 인증 시험
	// authTestStateKey 는 Run 처럼 태그할 시험용 상태 키다 (실제 워크스페이스 키가 아니고, 이 키의 객체는 만들지 않는다)
	authTestStateKey = "organizations/_osi-auth-test/workspaces/_osi-auth-test/state.tfstate"
)

func (s *service) testS3(w http.ResponseWriter, r *http.Request) {
	v, ok := readStrings(w, r, str{name: "s3_bucket", required: true, min: 1, max: 255},
		str{name: "s3_region", required: true, min: 1, max: 50}, str{name: "s3_endpoint_url", nullable: true, max: 500})
	if !ok {
		return
	}
	connReply(w, func() (string, error) {
		cfg, err := s.settingsSession(r.Context())
		if err != nil {
			return "", err
		}
		client := s3.NewFromConfig(cfg, func(o *s3.Options) {
			o.Region = *v["s3_region"]
			if ep := v["s3_endpoint_url"]; ep != nil && *ep != "" {
				o.BaseEndpoint = ep
			}
			o.UsePathStyle = o.BaseEndpoint != nil // 사용자 지정 주소(moto·MinIO)는 경로 방식
		})
		if _, err := client.HeadBucket(r.Context(), &s3.HeadBucketInput{Bucket: v["s3_bucket"]}); err != nil {
			return "", err
		}
		return fmt.Sprintf("S3 버킷 '%s' 연결 성공", *v["s3_bucket"]), nil
	})
}

func (s *service) testDynamoDB(w http.ResponseWriter, r *http.Request) {
	v, ok := readStrings(w, r, str{name: "dynamodb_table", required: true, min: 1, max: 255},
		str{name: "dynamodb_region", required: true, min: 1, max: 50})
	if !ok {
		return
	}
	connReply(w, func() (string, error) {
		cfg, err := s.settingsSession(r.Context())
		if err != nil {
			return "", err
		}
		client := dynamodb.NewFromConfig(cfg, func(o *dynamodb.Options) { o.Region = *v["dynamodb_region"] })
		if _, err := client.DescribeTable(r.Context(), &dynamodb.DescribeTableInput{TableName: v["dynamodb_table"]}); err != nil {
			return "", err
		}
		return fmt.Sprintf("DynamoDB 테이블 '%s' 연결 성공", *v["dynamodb_table"]), nil
	})
}

func connReply(w http.ResponseWriter, test func() (string, error)) {
	msg, err := test()
	if err != nil {
		msg = awsErrorMessage(err)
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("success", err == nil, "message", msg))
}

// settingsSession 은 저장된 백엔드 설정의 auth_mode 로 AWS 설정을 만든다 (Python _get_aws_session).
// oidc·assume_role 인데 역할·발급자가 비었거나 local 이면 프로필, 없는 프로필이면 기본 자격 증명 체인.
func (s *service) settingsSession(ctx context.Context) (aws.Config, error) {
	var mode, profile, role, issuer, assume sql.NullString
	err := s.db.QueryRowContext(ctx, "SELECT auth_mode, aws_profile, oidc_role_arn, oidc_issuer_url, assume_role_arn"+
		" FROM global_backend_settings WHERE id = 'global'").Scan(&mode, &profile, &role, &issuer, &assume)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return aws.Config{}, err
	}
	if (mode.String == "oidc" || mode.String == "assume_role") && role.String != "" && issuer.String != "" {
		token, err := s.serviceToken(ctx, "connection-test", issuer.String, "")
		if err != nil {
			return aws.Config{}, err
		}
		cfg, err := baseConfig(ctx, connTimeout)
		if err != nil {
			return aws.Config{}, err
		}
		creds, err := webIdentity(ctx, cfg, role.String, "osi-platform-connection-test", token)
		if err == nil && mode.String == "assume_role" && assume.String != "" {
			creds, err = assumeRole(ctx, cfg, creds, assume.String, "osi-platform-ops-connection-test")
		}
		cfg.Credentials = creds
		return cfg, err
	}
	cfg, err := profileConfig(ctx, profile.String, connTimeout)
	var missing profileNotFound
	if errors.As(err, &missing) {
		return baseConfig(ctx, connTimeout)
	}
	return cfg, err
}

func (s *service) testAWSAuth(w http.ResponseWriter, r *http.Request) {
	v, ok := readStrings(w, r, str{name: "auth_mode", required: true}, str{name: "aws_profile", nullable: true},
		str{name: "oidc_role_arn", nullable: true}, str{name: "oidc_issuer_url", nullable: true}, str{name: "assume_role_arn", nullable: true})
	if !ok {
		return
	}
	get := func(k string) string {
		if v[k] == nil {
			return ""
		}
		return *v[k]
	}
	ctx, role, issuer, assume := r.Context(), get("oidc_role_arn"), get("oidc_issuer_url"), get("assume_role_arn")
	reply := func(msg string, id *sts.GetCallerIdentityOutput) {
		var account, arn, user *string
		if id != nil {
			account, arn, user = id.Account, id.Arn, id.UserId
		}
		httpapi.JSON(w, http.StatusOK, pyjson.KV("success", id != nil, "message", msg, "account_id", account, "arn", arn, "user_id", user))
	}
	fail := func(msg string) { reply(msg, nil) }
	identity := func(cfg aws.Config, creds aws.CredentialsProvider, ok string, wrap func(error) string) {
		if creds != nil {
			cfg.Credentials = creds
		}
		id, err := sts.NewFromConfig(cfg).GetCallerIdentity(ctx, &sts.GetCallerIdentityInput{})
		if err != nil {
			fail(wrap(err))
			return
		}
		reply(ok, id)
	}

	switch mode := get("auth_mode"); mode {
	case "local":
		cfg, err := profileConfig(ctx, or(get("aws_profile"), "default"), connTimeout)
		if err != nil {
			fail(awsErrorMessage(err))
			return
		}
		identity(cfg, nil, "AWS 인증 성공", awsErrorMessage)
	case "oidc":
		if role == "" || issuer == "" {
			fail("OIDC 모드에서는 oidc_role_arn과 oidc_issuer_url이 필수입니다.")
			return
		}
		token, err := s.serviceToken(ctx, "aws-auth-test", issuer, "")
		if err != nil {
			fail(tokenFailure(err))
			return
		}
		cfg, err := baseConfig(ctx, connTimeout)
		var creds aws.CredentialsProvider
		if err == nil {
			creds, err = webIdentity(ctx, cfg, role, "osi-platform-auth-test", token)
		}
		if err != nil {
			fail(awsErrorMessage(err))
			return
		}
		identity(cfg, creds, "OIDC AWS 인증 성공", awsErrorMessage)
	case "assume_role":
		if role == "" || issuer == "" || assume == "" {
			fail("Assume Role 모드에서는 oidc_role_arn, oidc_issuer_url, assume_role_arn이 필수입니다.")
			return
		}
		// 상태 backend 역할(OsiPlatformRunState)은 Run 세션 태그가 있어야 맡으므로 Run 과 같은 태그(시험용 상태 키)로 시험한다
		token, err := s.serviceToken(ctx, "aws-auth-test", issuer, authTestStateKey)
		if err != nil {
			fail(tokenFailure(err))
			return
		}
		cfg, err := baseConfig(ctx, chainTimeout)
		var creds aws.CredentialsProvider
		if err == nil {
			creds, err = webIdentity(ctx, cfg, role, "osi-platform-chain-auth-test", token)
		}
		if err != nil {
			fail("OIDC 인증 실패: " + clientErrorString(err))
			return
		}
		creds, err = assumeRole(ctx, cfg, creds, assume, "osi-platform-ops-auth-test")
		if err != nil {
			fail("Assume Role 실패: " + clientErrorString(err))
			return
		}
		identity(cfg, creds, "Assume Role 체인 인증 성공", func(err error) string { return "Assume Role 실패: " + clientErrorString(err) })
	default:
		fail("지원하지 않는 auth_mode: " + mode)
	}
}

// readStrings 는 문자열 필드만 있는 본문을 읽는다. 검증 오류면 422 를 쓰고 false.
func readStrings(w http.ResponseWriter, r *http.Request, fields ...str) (map[string]*string, bool) {
	obj, errs := httpapi.Object(r)
	v := map[string]*string{}
	if errs == nil {
		for _, f := range fields {
			val, e := f.read(obj, []any{"body"})
			if e != nil {
				errs = append(errs, *e)
				continue
			}
			v[f.name] = val
		}
	}
	if errs != nil {
		validationError(w, r, errs)
		return nil, false
	}
	return v, true
}

func baseConfig(ctx context.Context, timeout time.Duration) (aws.Config, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithHTTPClient(awshttp.NewBuildableClient().WithTimeout(timeout)))
	if cfg.Region == "" {
		cfg.Region = "us-east-1" // STS 전역 엔드포인트 (boto3 는 리전이 없으면 sts.amazonaws.com)
	}
	return cfg, err
}

// profileConfig 는 boto3.Session(profile_name=...) 이다: 명시한 프로필은 있어야 하고 환경 변수 자격 증명보다 앞선다.
// 프로필이 ""(None) 이면 기본 체인.
func profileConfig(ctx context.Context, profile string, timeout time.Duration) (aws.Config, error) {
	if profile == "" {
		return baseConfig(ctx, timeout)
	}
	// LoadDefaultConfig 가 AWS_CONFIG_FILE·AWS_SHARED_CREDENTIALS_FILE 까지 보고 프로필을 찾는다 (LoadSharedConfigProfile 은 환경 변수를 안 본다)
	cfg, err := config.LoadDefaultConfig(ctx, config.WithHTTPClient(awshttp.NewBuildableClient().WithTimeout(timeout)),
		config.WithSharedConfigProfile(profile))
	var missing config.SharedConfigProfileNotExistError
	if errors.As(err, &missing) {
		return aws.Config{}, profileNotFound(profile)
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	return cfg, err
}

// profileNotFound 는 botocore ProfileNotFound 다.
type profileNotFound string

func (p profileNotFound) Error() string {
	return fmt.Sprintf("The config profile (%s) could not be found", string(p))
}

func webIdentity(ctx context.Context, cfg aws.Config, role, session, token string) (aws.CredentialsProvider, error) {
	out, err := sts.NewFromConfig(cfg).AssumeRoleWithWebIdentity(ctx, &sts.AssumeRoleWithWebIdentityInput{
		RoleArn: aws.String(role), RoleSessionName: aws.String(session), WebIdentityToken: aws.String(token)})
	if err != nil {
		return nil, err
	}
	c := out.Credentials
	return credentials.NewStaticCredentialsProvider(aws.ToString(c.AccessKeyId), aws.ToString(c.SecretAccessKey), aws.ToString(c.SessionToken)), nil
}

func assumeRole(ctx context.Context, cfg aws.Config, from aws.CredentialsProvider, role, session string) (aws.CredentialsProvider, error) {
	cfg.Credentials = from
	out, err := sts.NewFromConfig(cfg).AssumeRole(ctx, &sts.AssumeRoleInput{RoleArn: aws.String(role), RoleSessionName: aws.String(session)})
	if err != nil {
		return nil, err
	}
	c := out.Credentials
	return credentials.NewStaticCredentialsProvider(aws.ToString(c.AccessKeyId), aws.ToString(c.SecretAccessKey), aws.ToString(c.SessionToken)), nil
}

// tokenError 는 서비스 토큰 요청의 HTTP 실패다 (httpx.HTTPError).
type tokenError struct{ msg string }

func (e tokenError) Error() string { return e.msg }

// tokenFailure 는 인증 시험의 토큰 실패 문구다 (HTTP 실패만 고정 문구, 나머지는 str(e)).
func tokenFailure(err error) string {
	var te tokenError
	if errors.As(err, &te) {
		return "OIDC Provider에 접근할 수 없습니다."
	}
	return err.Error()
}

// serviceToken 은 내부 auth 에서 OIDC 토큰을 받는다. stateKey 를 주면 Run 처럼 태그한다 (osi-kind=run).
func (s *service) serviceToken(ctx context.Context, purpose, issuer, stateKey string) (string, error) {
	body := map[string]string{"service": "workspace-service", "purpose": purpose, "issuer_url": issuer}
	if stateKey != "" {
		body["run_state_key"] = stateKey
	}
	raw, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(ctx, connTimeout)
	defer cancel()
	url := s.authURL + "/internal/service-token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return "", tokenError{"All connection attempts failed"} // httpx.ConnectError 문구
		}
		return "", tokenError{err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		kind := map[int]string{1: "Informational response", 3: "Redirect response", 4: "Client error", 5: "Server error"}[resp.StatusCode/100]
		return "", tokenError{fmt.Sprintf("%s '%d %s' for url '%s'\nFor more information check: https://developer.mozilla.org/en-US/docs/Web/HTTP/Status/%d",
			kind, resp.StatusCode, http.StatusText(resp.StatusCode), url, resp.StatusCode)} // httpx raise_for_status 문구
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	return out.Token, nil
}

// awsErrorMessage 는 botocore ClientError 의 Error.Message 다. HEAD 응답처럼 본문이 없으면 botocore 처럼 HTTP 상태 문구.
// AWS 오류가 아니면 err.Error() (boto3 의 str(e) 와 문구가 다르다).
func awsErrorMessage(err error) string {
	var api smithy.APIError
	if !errors.As(err, &api) {
		return err.Error()
	}
	if m := api.ErrorMessage(); m != "" {
		return m
	}
	var re *awshttp.ResponseError
	if errors.As(err, &re) {
		return http.StatusText(re.HTTPStatusCode())
	}
	return err.Error()
}

// clientErrorString 은 str(ClientError) 다.
func clientErrorString(err error) string {
	var api smithy.APIError
	var op *smithy.OperationError
	if errors.As(err, &api) && errors.As(err, &op) {
		return fmt.Sprintf("An error occurred (%s) when calling the %s operation: %s", api.ErrorCode(), op.OperationName, awsErrorMessage(err))
	}
	return err.Error()
}
