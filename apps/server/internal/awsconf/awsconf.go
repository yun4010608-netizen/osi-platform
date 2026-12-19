// Package awsconf 는 Python lock·state 서비스의 create_aws_session 과 common/aws_credentials.py 처럼
// AWS 설정을 만든다. auth_mode:
//
//   - local (그 밖의 값도): 프로필을 쓰고, 프로필이 없으면 기본 자격 증명 체인(환경 변수·IAM 역할)
//   - oidc: 내부 auth 의 서비스 토큰 → STS AssumeRoleWithWebIdentity (세션 osi-platform-service)
//   - assume_role: oidc 로 받은 자격 증명으로 AssumeRole 한 번 더 (세션 osi-platform-ops-service)
//
// 자격 증명은 만료 전에 새로 받는다 (botocore DeferredRefreshableCredentials 와 같은 역할).
// 세션은 Python(boto3)처럼 STS 기본 1시간이고, 만료 refreshBefore 전부터 새로 받는다.
package awsconf

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
)

type Settings struct {
	Mode           string
	Profile        string
	Region         string
	AuthServiceURL string // 서비스 토큰은 내부 auth 주소에서만 받는다 (공개 issuer 경로는 닫았다)
	OIDCRoleARN    string
	AssumeRoleARN  string
}

func Load(ctx context.Context, s Settings, log *slog.Logger) (aws.Config, error) {
	switch s.Mode {
	case "oidc", "assume_role":
	default:
		cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(s.Region), config.WithSharedConfigProfile(s.Profile))
		var missing config.SharedConfigProfileNotExistError
		if errors.As(err, &missing) {
			log.Info(fmt.Sprintf("AWS 프로필 '%s'을(를) 찾을 수 없습니다. 기본 자격증명 체인(환경변수/IAM Role)을 사용합니다.", s.Profile))
			return config.LoadDefaultConfig(ctx, config.WithRegion(s.Region))
		}
		return cfg, err
	}

	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(s.Region))
	if err != nil {
		return cfg, err
	}
	purpose := "aws-credentials"
	if s.Mode == "assume_role" {
		purpose = "aws-chain-credentials"
	}
	var provider aws.CredentialsProvider = stscreds.NewWebIdentityRoleProvider(
		sts.NewFromConfig(cfg), s.OIDCRoleARN, ServiceToken{URL: s.AuthServiceURL, Purpose: purpose},
		func(o *stscreds.WebIdentityRoleOptions) { o.RoleSessionName = "osi-platform-service" },
	)
	if s.Mode == "assume_role" {
		hub := sts.NewFromConfig(cfg, func(o *sts.Options) { o.Credentials = newCache(provider) })
		provider = stscreds.NewAssumeRoleProvider(hub, s.AssumeRoleARN, func(o *stscreds.AssumeRoleOptions) {
			o.RoleSessionName = "osi-platform-ops-service"
			o.Duration = time.Hour // Go SDK 기본은 15분, boto3 는 STS 기본 1시간
		})
	}
	cfg.Credentials = newCache(provider)
	return cfg, nil
}

// refreshBefore: 만료 이만큼 전부터 새로 받는다 (botocore 의 mandatory refresh 10분과 같다).
// 0 이면 만료 시각까지 쓰는데, 서버 시계가 AWS 보다 1~2초 늦으면 그 사이 요청이 ExpiredTokenException 으로 실패한다
// (2026-12-05 실서비스: 15분마다 도는 실행 엔진 정리 작업의 잠금 목록 조회가 매번 만료 시각에 걸렸다).
const refreshBefore = 10 * time.Minute

func newCache(p aws.CredentialsProvider) *aws.CredentialsCache {
	return aws.NewCredentialsCache(p, func(o *aws.CredentialsCacheOptions) { o.ExpiryWindow = refreshBefore })
}

// ServiceToken 은 내부 auth 의 /internal/service-token 에서 OIDC 토큰을 받는다.
type ServiceToken struct {
	URL     string // auth 서비스 주소
	Purpose string
	Client  *http.Client
}

func (t ServiceToken) GetIdentityToken() ([]byte, error) {
	if t.URL == "" {
		return nil, errors.New("서비스 토큰 주소(auth_service_url)가 설정되지 않았습니다.")
	}
	client := t.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	body, _ := json.Marshal(map[string]string{"service": "osi-platform-service", "purpose": t.Purpose})
	resp, err := client.Post(t.URL+"/internal/service-token", "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("서비스 토큰 요청 실패: %s", resp.Status)
	}
	var out struct {
		Token *string `json:"token"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Token == nil {
		return nil, errors.New("서비스 토큰 응답에 token 이 없다")
	}
	return []byte(*out.Token), nil
}
