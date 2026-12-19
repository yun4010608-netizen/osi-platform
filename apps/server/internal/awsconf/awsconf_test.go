package awsconf

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestServiceTokenRequest(t *testing.T) {
	var got map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/service-token" || r.Method != "POST" {
			http.NotFound(w, r)
			return
		}
		json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"token":"eyJ.tok"}`))
	}))
	defer srv.Close()

	tok, err := ServiceToken{URL: srv.URL, Purpose: "aws-chain-credentials"}.GetIdentityToken()
	if err != nil || string(tok) != "eyJ.tok" {
		t.Fatalf("%q %v", tok, err)
	}
	if got["service"] != "osi-platform-service" || got["purpose"] != "aws-chain-credentials" {
		t.Errorf("요청 본문 %v", got)
	}
}

func TestServiceTokenErrors(t *testing.T) {
	if _, err := (ServiceToken{}).GetIdentityToken(); err == nil {
		t.Error("주소가 없으면 오류")
	}
	for _, c := range []struct {
		status int
		body   string
	}{{500, `{"detail":"x"}`}, {200, `{}`}, {200, `not json`}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
			w.Write([]byte(c.body))
		}))
		if _, err := (ServiceToken{URL: srv.URL}).GetIdentityToken(); err == nil {
			t.Errorf("%d %s: 오류여야 한다", c.status, c.body)
		}
		srv.Close()
	}
}

// 없는 프로필(osi.env 의 osi-none)이면 Python 처럼 알리고 기본 자격 증명 체인을 쓴다.
func TestLocalModeFallsBackWhenProfileMissing(t *testing.T) {
	dir := t.TempDir()
	empty := filepath.Join(dir, "config")
	os.WriteFile(empty, nil, 0o600)
	t.Setenv("AWS_CONFIG_FILE", empty)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", empty)
	t.Setenv("AWS_ACCESS_KEY_ID", "test")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "test")

	var logs bytes.Buffer
	cfg, err := Load(context.Background(), Settings{Mode: "local", Profile: "osi-none", Region: "ap-northeast-2"},
		slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Region != "ap-northeast-2" {
		t.Errorf("region %s", cfg.Region)
	}
	creds, err := cfg.Credentials.Retrieve(context.Background())
	if err != nil || creds.AccessKeyID != "test" {
		t.Errorf("%+v %v", creds, err)
	}
	if !strings.Contains(logs.String(), "osi-none") {
		t.Errorf("프로필이 없다고 알려야 한다: %s", logs.String())
	}
}

// 가짜 STS 로 assume_role 체인을 돌린다: AssumeRole 은 1시간을 요청하고, 만료가 refreshBefore 안이면 다시 받는다.
func TestAssumeRoleChainDurationAndEarlyRefresh(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	var durations []string
	expires := time.Now().Add(refreshBefore - time.Minute) // 받자마자 갱신 대상
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/internal/service-token" {
			w.Write([]byte(`{"token":"eyJ.tok"}`))
			return
		}
		r.ParseForm()
		action := r.Form.Get("Action")
		mu.Lock()
		calls[action]++
		if action == "AssumeRole" {
			durations = append(durations, r.Form.Get("DurationSeconds"))
		}
		mu.Unlock()
		creds := `<Credentials><AccessKeyId>AKIATEST</AccessKeyId><SecretAccessKey>s</SecretAccessKey><SessionToken>t</SessionToken><Expiration>` +
			expires.UTC().Format(time.RFC3339) + `</Expiration></Credentials>`
		w.Header().Set("Content-Type", "text/xml")
		fmt.Fprintf(w, `<%sResponse xmlns="https://sts.amazonaws.com/doc/2011-06-15/"><%sResult>%s</%sResult></%sResponse>`, action, action, creds, action, action)
	}))
	defer srv.Close()
	empty := filepath.Join(t.TempDir(), "empty")
	os.WriteFile(empty, nil, 0o600)
	t.Setenv("AWS_CONFIG_FILE", empty)
	t.Setenv("AWS_SHARED_CREDENTIALS_FILE", empty)
	t.Setenv("AWS_PROFILE", "")
	t.Setenv("AWS_ENDPOINT_URL", srv.URL)

	cfg, err := Load(context.Background(), Settings{Mode: "assume_role", Region: "ap-northeast-2", AuthServiceURL: srv.URL,
		OIDCRoleARN: "arn:aws:iam::111122223333:role/oidc", AssumeRoleARN: "arn:aws:iam::444455556666:role/ops"}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := cfg.Credentials.Retrieve(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls["AssumeRole"] != 2 || calls["AssumeRoleWithWebIdentity"] != 2 {
		t.Errorf("만료 %s 전이면 매번 새로 받아야 한다: %v", refreshBefore, calls)
	}
	if strings.Join(durations, ",") != "3600,3600" {
		t.Errorf("AssumeRole DurationSeconds = %v, 3600 이어야 한다", durations)
	}

	expires = time.Now().Add(time.Hour) // 넉넉하면 캐시를 쓴다
	cfg, _ = Load(context.Background(), Settings{Mode: "assume_role", Region: "ap-northeast-2", AuthServiceURL: srv.URL,
		OIDCRoleARN: "arn:aws:iam::111122223333:role/oidc", AssumeRoleARN: "arn:aws:iam::444455556666:role/ops"}, slog.Default())
	calls = map[string]int{}
	cfg.Credentials.Retrieve(context.Background())
	cfg.Credentials.Retrieve(context.Background())
	if calls["AssumeRole"] != 1 {
		t.Errorf("만료가 멀면 한 번만 받아야 한다: %v", calls)
	}
}
