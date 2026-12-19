package execution

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/smithy-go"

	"osi/internal/pyjson"
)

// Run 컨테이너의 환경 변수 (Python env_builder.py·credential_injector.py 와 클라이언트들).
// 변수 < 시크릿 < AWS 자격 증명 순으로 덮는다. 값은 로그에 남기지 않는다.

// STS AssumeRoleWithWebIdentity 가 받는 세션 길이 (초).
const (
	minSessionSeconds = 900
	maxSessionSeconds = 43200
)

// sessionDurationFor 는 실행 제한 시간을 덮는 STS 세션 길이다 (STS 허용 범위 안에서).
func sessionDurationFor(timeoutSeconds, marginSeconds int) int {
	return max(minSessionSeconds, min(timeoutSeconds+marginSeconds, maxSessionSeconds))
}

// roleARNRE 는 Python 의 ^arn:aws:iam::\d{12}:role/[\w+=,.@\-/]+$ 다 (\d·\w 는 유니코드, $ 는 끝 줄바꿈 앞에서도).
var roleARNRE = regexp.MustCompile(`^arn:aws:iam::\p{Nd}{12}:role/[\p{L}\p{N}_+=,.@\-/]+\n?$`)

// credentialError 는 AWS 자격 증명을 받는 어느 단계의 실패다 (Python CredentialAcquisitionError).
type credentialError struct{ step, msg string }

func (e *credentialError) Error() string { return e.msg }

// environmentError 는 시크릿·변수를 받지 못한 것이다 (Python SecretResolutionError·VariableInjectionError).
type environmentError struct{ msg string }

func (e *environmentError) Error() string { return e.msg }

type stsAPI interface {
	AssumeRoleWithWebIdentity(ctx context.Context, in *sts.AssumeRoleWithWebIdentityInput, opts ...func(*sts.Options)) (*sts.AssumeRoleWithWebIdentityOutput, error)
}

// credentials 는 역할 ARN 조회(workspace) → Run 토큰(auth OIDC) → STS, 그리고 시크릿·변수를 받는다.
type credentials struct {
	workspaceURL, oidcURL, secretURL string
	http                             *http.Client // 10초
	sts                              stsAPI
	now                              func() time.Time
}

func (c *credentials) post(ctx context.Context, target string, body any) (httpResult, error) {
	return call(ctx, c.http, "POST", target, body)
}

// transport 는 httpx 의 연결 오류·시간 초과에 해당하는 문구다.
func transport(err error, timeout, connect string) string {
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) && ne.Timeout() {
		return fmt.Sprintf("%s: %v", timeout, err)
	}
	return fmt.Sprintf("%s: %v", connect, err)
}

// resolveRoleARN 은 워크스페이스의 유효 IAM 역할(워크스페이스 oidc_role_arn > 프로젝트 default_role_arn)이다.
func (c *credentials) resolveRoleARN(ctx context.Context, workspaceID string) (string, error) {
	res, err := call(ctx, c.http, "GET", c.workspaceURL+"/api/v1/workspaces/"+workspaceID+"/effective-role-arn", nil)
	if err != nil {
		return "", errors.New(transport(err, "워크스페이스 서비스 요청 타임아웃", "워크스페이스 서비스 연결 실패"))
	}
	if res.Status == 404 {
		return "", fmt.Errorf("워크스페이스를 찾을 수 없습니다: %s", workspaceID)
	}
	if res.Status != 200 {
		return "", fmt.Errorf("워크스페이스 서비스 응답 오류: HTTP %d", res.Status)
	}
	data, err := jsonObject(res)
	if err != nil {
		return "", err
	}
	arn, _ := pyGet(data, "effective_role_arn", nil)
	if !pyTruthy(arn) {
		return "", fmt.Errorf("워크스페이스 %s에 IAM Role ARN이 설정되지 않았습니다 (워크스페이스 oidc_role_arn 및 프로젝트 default_role_arn 모두 미설정)", workspaceID)
	}
	s, ok := arn.(string)
	if !ok || !roleARNRE.MatchString(s) {
		return "", fmt.Errorf("잘못된 IAM Role ARN 형식: %s", pyStr(arn))
	}
	return s, nil
}

// runToken 은 auth 의 OIDC 발급기가 서명한 Run 토큰이다 (audience aws, 상태 키 세션 태그).
func (c *credentials) runToken(ctx context.Context, orgID, projectID, workspaceID, runID, stateKey string) (string, error) {
	payload := pyjson.KV("organization_id", orgID, "project_id", projectID, "workspace_id", workspaceID, "run_id", runID, "audience", "aws")
	if stateKey != "" {
		payload = append(payload, pyjson.Field{Key: "state_key", Value: stateKey})
	}
	res, err := c.post(ctx, c.oidcURL+"/api/v1/oidc/token", payload)
	if err != nil {
		return "", errors.New(transport(err, "OIDC 토큰 요청 타임아웃", "OIDC Provider 연결 실패"))
	}
	if res.Status != 200 {
		return "", fmt.Errorf("OIDC 토큰 요청 실패: HTTP %d", res.Status)
	}
	data, err := jsonObject(res)
	if err != nil {
		return "", err
	}
	token, _ := pyGet(data, "token", nil)
	s, ok := token.(string)
	if !ok {
		return "", errors.New("OIDC 응답에 token 이 없다")
	}
	return s, nil
}

type awsCredentials struct {
	AccessKeyID, SecretAccessKey, SessionToken string
	Expiration                                 time.Time
}

// assumeRole 은 Run 토큰으로 대상 계정 역할을 바로 assume 한다 (역할 체이닝은 세션을 1시간으로 묶어서 쓰지 않는다).
func (c *credentials) assumeRole(ctx context.Context, token, roleARN, runID string, duration *int) (awsCredentials, error) {
	if !roleARNRE.MatchString(roleARN) {
		return awsCredentials{}, fmt.Errorf("잘못된 IAM Role ARN 형식: %s", roleARN)
	}
	in := &sts.AssumeRoleWithWebIdentityInput{RoleArn: aws.String(roleARN), RoleSessionName: aws.String("osi-run-" + runID),
		WebIdentityToken: aws.String(token)}
	if duration != nil {
		in.DurationSeconds = aws.Int32(int32(*duration))
	}
	out, err := c.sts.AssumeRoleWithWebIdentity(ctx, in)
	var apiErr smithy.APIError
	if errors.As(err, &apiErr) {
		code, message := apiErr.ErrorCode(), apiErr.ErrorMessage()
		if duration != nil && strings.Contains(message, "MaxSessionDuration") {
			return awsCredentials{}, fmt.Errorf("IAM Role 최대 세션 시간(MaxSessionDuration)이 요청한 %d초보다 짧습니다. "+
				"role %s 의 MaxSessionDuration 을 %d초 이상으로 올리거나 실행 제한 시간을 줄이세요.", *duration, roleARN, *duration)
		}
		return awsCredentials{}, fmt.Errorf("STS 자격 증명 획득 실패: %s - %s", code, message)
	}
	if err != nil {
		return awsCredentials{}, fmt.Errorf("STS 호출 중 예기치 않은 오류: %v", err)
	}
	cr := out.Credentials
	return awsCredentials{aws.ToString(cr.AccessKeyId), aws.ToString(cr.SecretAccessKey), aws.ToString(cr.SessionToken), aws.ToTime(cr.Expiration)}, nil
}

// awsEnv 는 Run 의 임시 AWS 자격 증명이다. 남은 유효 시간이 minValid 보다 짧으면 시작하지 않는다 (도중에 만료되면 State 가 반쯤 적용된다).
func (c *credentials) awsEnv(ctx context.Context, orgID, projectID, workspaceID, runID string, duration *int, minValid int, stateKey string) (map[string]string, error) {
	roleARN, err := c.resolveRoleARN(ctx, workspaceID)
	if err != nil {
		return nil, &credentialError{"iam_resolution", "IAM Role ARN 해석 실패: " + err.Error()}
	}
	token, err := c.runToken(ctx, orgID, projectID, workspaceID, runID, stateKey)
	if err != nil {
		return nil, &credentialError{"oidc_token", "OIDC Run_Token 요청 실패: " + err.Error()}
	}
	cr, err := c.assumeRole(ctx, token, roleARN, runID, duration)
	if err != nil {
		return nil, &credentialError{"sts_assume_role", "STS 자격 증명 획득 실패: " + err.Error()}
	}
	if minValid > 0 {
		remaining := cr.Expiration.Sub(c.now()).Seconds()
		if remaining < float64(minValid) {
			return nil, &credentialError{"credential_preflight", fmt.Sprintf("AWS 자격 증명이 %d초 뒤 만료되어 실행 제한 시간 "+
				"%d초를 덮지 못합니다. 실행 도중 만료되지 않도록 시작하지 않습니다.", int(remaining), minValid)}
		}
	}
	return map[string]string{"AWS_ACCESS_KEY_ID": cr.AccessKeyID, "AWS_SECRET_ACCESS_KEY": cr.SecretAccessKey, "AWS_SESSION_TOKEN": cr.SessionToken}, nil
}

// envValues 는 받은 dict 를 컨테이너 환경 변수로 쓴다 (docker-py: None 이면 이름만, 그 밖은 str()).
func envValues(v any) (map[string]*string, error) {
	obj, ok := v.(pyjson.Object)
	if !ok {
		return nil, errPython
	}
	out := make(map[string]*string, len(obj))
	for _, f := range obj {
		if f.Value == nil {
			out[f.Key] = nil
			continue
		}
		s := pyStr(f.Value)
		out[f.Key] = &s
	}
	return out, nil
}

func scope(workspaceID, projectID, orgID string) pyjson.Object {
	return pyjson.KV("workspace_id", workspaceID, "project_id", projectID, "organization_id", orgID)
}

// secrets 는 조직 → 프로젝트 → 워크스페이스 순으로 덮은 시크릿이다 (secret 서비스 /resolve).
func (c *credentials) secrets(ctx context.Context, workspaceID, projectID, orgID string) (map[string]*string, error) {
	res, err := c.post(ctx, c.secretURL+"/api/v1/secrets/resolve", scope(workspaceID, projectID, orgID))
	if err != nil {
		return nil, &environmentError{transport(err, "시크릿 해석 요청 타임아웃", "Secret Manager 연결 실패")}
	}
	if res.Status != 200 {
		return nil, &environmentError{fmt.Sprintf("시크릿 해석 실패: HTTP %d", res.Status)}
	}
	data, err := res.json()
	if err != nil {
		return nil, err
	}
	return envValues(data)
}

// variables 는 조직 → 프로젝트 → 워크스페이스 변수다 (env 는 그대로, terraform 은 TF_VAR_). 받지 못하면 Run 을 실패시킨다.
func (c *credentials) variables(ctx context.Context, workspaceID, projectID, orgID string) (map[string]*string, error) {
	res, err := c.post(ctx, c.workspaceURL+"/internal/variables/inject", scope(workspaceID, projectID, orgID))
	if err != nil {
		return nil, &environmentError{transport(err, "변수 주입 요청 타임아웃", "Workspace Service 연결 실패")}
	}
	if res.Status != 200 {
		return nil, &environmentError{fmt.Sprintf("변수 주입 실패: HTTP %d", res.Status)}
	}
	data, err := jsonObject(res)
	if err != nil {
		return nil, err
	}
	vars, _ := pyGet(data, "env_vars", pyjson.Object{})
	return envValues(vars)
}

// buildEnv 는 Run 컨테이너의 환경 변수다: 변수 < 시크릿 < AWS 자격 증명.
func (c *credentials) buildEnv(ctx context.Context, orgID, projectID, workspaceID, runID string, duration *int, minValid int, stateKey string) (map[string]*string, error) {
	secrets, err := c.secrets(ctx, workspaceID, projectID, orgID)
	if err != nil {
		return nil, err
	}
	vars, err := c.variables(ctx, workspaceID, projectID, orgID)
	if err != nil {
		return nil, err
	}
	awsEnv, err := c.awsEnv(ctx, orgID, projectID, workspaceID, runID, duration, minValid, stateKey)
	if err != nil {
		return nil, err
	}
	env := vars
	for k, v := range secrets {
		env[k] = v
	}
	for k, v := range awsEnv {
		env[k] = &v
	}
	return env, nil
}
