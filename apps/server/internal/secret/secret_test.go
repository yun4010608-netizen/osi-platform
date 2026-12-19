package secret

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

const testKey = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

// Python EncryptionService(testKey).encrypt("파이썬 값 ☃ \"q\"") 로 만든 암호문
const pythonCipher = "xb38CJ6KPQZFgZybDlMrg2/5L2VhlzC6rjFR4aHDLGxLCYKImZ3JZTRl8FLo0xyoiA=="

func TestDecryptsPythonCiphertextAndRoundTrips(t *testing.T) {
	s, err := newSealer(testKey)
	if err != nil {
		t.Fatal(err)
	}
	if plain, err := s.decrypt(pythonCipher); err != nil || plain != `파이썬 값 ☃ "q"` {
		t.Fatalf("%q %v", plain, err)
	}
	enc, _ := s.encrypt("값")
	if plain, err := s.decrypt(enc); err != nil || plain != "값" {
		t.Errorf("%q %v", plain, err)
	}
	other, _ := newSealer(strings.Repeat("f", 64))
	if _, err := other.decrypt(enc); err == nil {
		t.Error("다른 키로는 풀리면 안 된다")
	}
	for _, bad := range []string{"", "zz", strings.Repeat("0", 62)} {
		if _, err := newSealer(bad); err == nil {
			t.Errorf("%q 는 키가 아니다", bad)
		}
	}
}

// 기대값은 Python json.dumps(d) 출력이다 (ensure_ascii, ", " · ": ").
func TestPyDumpsMatchesPython(t *testing.T) {
	d := data{Name: "A\"\\\n\t\x01\x7f é ☃ 😀 <&>/", Scope: "workspace", ScopeID: "ws-1", SecretID: "id-1"}
	want := `{"name": "A\"\\\n\t\u0001\u007f \u00e9 \u2603 \ud83d\ude00 <&>/", "scope": "workspace", "scope_id": "ws-1", "sensitive": false, "secret_id": "id-1", "encrypted_value": "abc=="}`
	if got := d.sealedJSON("abc=="); got != want {
		t.Errorf("\n%s\n%s", got, want)
	}
	var back map[string]any
	if err := json.Unmarshal([]byte(d.plainJSON()), &back); err != nil || back["name"] != d.Name || back["value"] != "" {
		t.Errorf("%v %v", back, err)
	}
}

func TestResolvePath(t *testing.T) {
	if got := resolvePath("osi-platform", "project", "p-1", "TOKEN"); got != "osi-platform/projects/p-1/secrets/TOKEN" {
		t.Error(got)
	}
}

func TestVaultBackendRequests(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" "+r.Header.Get("X-Vault-Token"))
		mu.Unlock()
		switch {
		case r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/missing"):
			w.WriteHeader(404)
		case r.Method == "GET":
			w.Write([]byte(`{"data":{"data":{"value":"v","name":"N"}}}`))
		case r.Method == "LIST" && strings.Contains(r.URL.Path, "forbidden"):
			w.WriteHeader(403)
		case r.Method == "LIST":
			w.Write([]byte(`{"data":{"keys":["A","B"]}}`))
		case r.Method == "POST":
			body, _ := io.ReadAll(r.Body)
			var got struct{ Data map[string]any }
			json.Unmarshal(body, &got)
			if got.Data["value"] != "v" || got.Data["secret_id"] != "id" {
				w.WriteHeader(400)
			}
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte("file-token\n"), 0o600)
	v := vaultBackend{url: srv.URL, mount: "secret", staticToken: "static", tokenFile: tokenFile, http: srv.Client(), log: slog.New(slog.DiscardHandler)}
	ctx := context.Background()

	if m, err := v.read(ctx, "osi/x"); err != nil || string(m["value"]) != `"v"` {
		t.Errorf("%v %v", m, err)
	}
	if m, err := v.read(ctx, "osi/missing"); err != nil || m != nil {
		t.Errorf("없으면 nil: %v %v", m, err)
	}
	if err := v.write(ctx, "osi/x", data{Value: "v", SecretID: "id"}); err != nil {
		t.Error(err)
	}
	if keys, _ := v.list(ctx, "osi"); !reflect.DeepEqual(keys, []string{"A", "B"}) {
		t.Errorf("%v", keys)
	}
	if keys, err := v.list(ctx, "forbidden"); err != nil || len(keys) != 0 {
		t.Errorf("권한 없음은 빈 목록: %v %v", keys, err)
	}
	if err := v.delete(ctx, "osi/x"); err != nil {
		t.Error(err)
	}
	want := []string{
		"GET /v1/secret/data/osi/x file-token", "GET /v1/secret/data/osi/missing file-token", "POST /v1/secret/data/osi/x file-token",
		"LIST /v1/secret/metadata/osi file-token", "LIST /v1/secret/metadata/forbidden file-token", "DELETE /v1/secret/metadata/osi/x file-token",
	}
	if !reflect.DeepEqual(seen, want) {
		t.Errorf("%v", seen)
	}
	// 토큰 파일이 없으면 정적 토큰
	v.tokenFile = filepath.Join(t.TempDir(), "none")
	if v.token() != "static" {
		t.Error(v.token())
	}
}

type fakeSM struct {
	secrets map[string]string
}

func (f *fakeSM) GetSecretValue(_ context.Context, in *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	v, ok := f.secrets[*in.SecretId]
	if !ok {
		return nil, &smtypes.ResourceNotFoundException{}
	}
	return &secretsmanager.GetSecretValueOutput{SecretString: &v}, nil
}

func (f *fakeSM) CreateSecret(_ context.Context, in *secretsmanager.CreateSecretInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error) {
	if _, ok := f.secrets[*in.Name]; ok {
		return nil, &smtypes.ResourceExistsException{}
	}
	f.secrets[*in.Name] = *in.SecretString
	return &secretsmanager.CreateSecretOutput{}, nil
}

func (f *fakeSM) UpdateSecret(_ context.Context, in *secretsmanager.UpdateSecretInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.UpdateSecretOutput, error) {
	f.secrets[*in.SecretId] = *in.SecretString
	return &secretsmanager.UpdateSecretOutput{}, nil
}

func (f *fakeSM) DeleteSecret(_ context.Context, in *secretsmanager.DeleteSecretInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.DeleteSecretOutput, error) {
	if !aws.ToBool(in.ForceDeleteWithoutRecovery) {
		return nil, errors.New("복구 기간 없이 지워야 한다")
	}
	if _, ok := f.secrets[*in.SecretId]; !ok {
		return nil, &smtypes.ResourceNotFoundException{}
	}
	delete(f.secrets, *in.SecretId)
	return &secretsmanager.DeleteSecretOutput{}, nil
}

func (f *fakeSM) ListSecrets(_ context.Context, in *secretsmanager.ListSecretsInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error) {
	var list []smtypes.SecretListEntry
	for name := range f.secrets {
		if len(in.Filters) == 0 || strings.HasPrefix(name, in.Filters[0].Values[0]) {
			list = append(list, smtypes.SecretListEntry{Name: aws.String(name)})
		}
	}
	return &secretsmanager.ListSecretsOutput{SecretList: list}, nil
}

func TestAWSBackendCreateOrUpdateAndList(t *testing.T) {
	f := &fakeSM{secrets: map[string]string{}}
	a := awsBackend{api: f}
	ctx := context.Background()
	d := data{Value: "v1", Name: "A", Scope: "workspace", ScopeID: "w", SecretID: "id", Sensitive: true}
	a.write(ctx, "osi-platform/workspaces/w/secrets/A", d)
	d.Value = "v2"
	if err := a.write(ctx, "osi-platform/workspaces/w/secrets/A", d); err != nil {
		t.Fatal(err)
	}
	if got := f.secrets["osi-platform/workspaces/w/secrets/A"]; !strings.HasPrefix(got, `{"value": "v2", "name": "A"`) {
		t.Errorf("이미 있으면 갱신, Python json.dumps 꼴: %s", got)
	}
	if keys, _ := a.list(ctx, "osi-platform/workspaces/w/secrets"); !reflect.DeepEqual(keys, []string{"A"}) {
		t.Errorf("%v", keys)
	}
	if m, err := a.read(ctx, "nope"); m != nil || err != nil {
		t.Errorf("없으면 nil: %v %v", m, err)
	}
	if err := a.delete(ctx, "nope"); err != nil {
		t.Errorf("없는 것을 지워도 된다: %v", err)
	}
}

type fakePut struct {
	mu   sync.Mutex
	puts []*s3.PutObjectInput
	body []string
}

func (f *fakePut) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	b, _ := io.ReadAll(in.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.puts = append(f.puts, in)
	f.body = append(f.body, string(b))
	return &s3.PutObjectOutput{}, nil
}

func TestAuditBatchesByOrganizationAndFlushesOnClose(t *testing.T) {
	put := &fakePut{}
	a := &auditLogger{s3: put, bucket: "audit", kms: "alias/k", batch: 3, every: time.Hour, log: slog.New(slog.DiscardHandler),
		now: func() time.Time { return time.Date(2026, 10, 29, 9, 5, 0, 0, time.UTC) }}
	a.start()
	name := "A"
	a.record(auditEvent{EventType: "secret_create", OrganizationID: "org-1", SecretName: &name})
	a.record(auditEvent{EventType: "secret_read"})
	if len(put.puts) != 0 {
		t.Fatal("묶음 크기 전에는 올리지 않는다")
	}
	a.record(auditEvent{EventType: "secret_read", OrganizationID: "org-1"})
	if len(put.puts) != 2 {
		t.Fatalf("3개가 되면 조직별로 올린다: %d", len(put.puts))
	}
	if k := *put.puts[0].Key; !strings.HasPrefix(k, "org-1/2026/10/29/09/") || !strings.HasSuffix(k, ".json") || *put.puts[0].SSEKMSKeyId != "alias/k" {
		t.Errorf("%s", k)
	}
	var events []map[string]any
	json.Unmarshal([]byte(put.body[0]), &events)
	if len(events) != 2 || events[0]["user_id"] != "system" || events[0]["timestamp"] != "2026-10-29T09:05:00+00:00" {
		t.Errorf("%v", events)
	}
	a.record(auditEvent{EventType: "secret_delete"})
	a.Close()
	if len(put.puts) != 3 {
		t.Errorf("끝낼 때 남은 것을 올려야 한다: %d", len(put.puts))
	}
	var none *auditLogger
	none.record(auditEvent{})
	none.Close()
}

// 기대 본문은 Python secret 서비스(FastAPI)에 같은 요청을 보내 뽑은 응답이다. 검증 단계라 DB 에 닿지 않는다.
func TestValidationMatchesFastAPI(t *testing.T) {
	h := routes(service{log: slog.New(slog.DiscardHandler)}, "local", true)
	cases := []struct{ method, path, body, want string }{
		{"POST", "/api/v1/secrets/", `{"name":"n"}`,
			`{"detail":[{"type":"missing","loc":["body","value"],"msg":"Field required","input":{"name":"n"}},{"type":"missing","loc":["body","scope"],"msg":"Field required","input":{"name":"n"}},{"type":"missing","loc":["body","scope_id"],"msg":"Field required","input":{"name":"n"}}]}`},
		{"POST", "/api/v1/secrets/", `{"name":"n","value":"v","scope":"team","scope_id":"s","sensitive":"maybe","description":5}`,
			`{"detail":[{"type":"enum","loc":["body","scope"],"msg":"Input should be 'organization', 'project' or 'workspace'","input":"team","ctx":{"expected":"'organization', 'project' or 'workspace'"}},{"type":"bool_parsing","loc":["body","sensitive"],"msg":"Input should be a valid boolean, unable to interpret input","input":"maybe"},{"type":"string_type","loc":["body","description"],"msg":"Input should be a valid string","input":5}]}`},
		{"POST", "/api/v1/secrets/", `{"name":"n","value":"v","scope":"workspace","scope_id":"s","sensitive":2}`,
			`{"detail":[{"type":"bool_parsing","loc":["body","sensitive"],"msg":"Input should be a valid boolean, unable to interpret input","input":2}]}`},
		{"POST", "/api/v1/secrets/", `{"name":"n","value":"v","scope":"workspace","scope_id":"s","sensitive":null}`,
			`{"detail":[{"type":"bool_type","loc":["body","sensitive"],"msg":"Input should be a valid boolean","input":null}]}`},
		{"GET", "/api/v1/secrets/", "",
			`{"detail":[{"type":"missing","loc":["query","scope"],"msg":"Field required","input":null},{"type":"missing","loc":["query","scope_id"],"msg":"Field required","input":null}]}`},
		{"GET", "/api/v1/secrets/?scope=x&scope_id=s", "",
			`{"detail":[{"type":"enum","loc":["query","scope"],"msg":"Input should be 'organization', 'project' or 'workspace'","input":"x","ctx":{"expected":"'organization', 'project' or 'workspace'"}}]}`},
		{"PUT", "/api/v1/secrets/abc", `{}`, `{"detail":[{"type":"missing","loc":["body","value"],"msg":"Field required","input":{}}]}`},
		{"POST", "/api/v1/secrets/resolve", `{"workspace_id":"w"}`,
			`{"detail":[{"type":"missing","loc":["body","project_id"],"msg":"Field required","input":{"workspace_id":"w"}},{"type":"missing","loc":["body","organization_id"],"msg":"Field required","input":{"workspace_id":"w"}}]}`},
		{"GET", "/health", "",
			`{"status":"ok","service":"secret-manager","services":{"backend":{"status":"ok","latency_ms":null,"error":null}},"backend_type":"local","backend_connected":true}`},
	}
	for _, c := range cases {
		r := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var got, want any
		json.Unmarshal(w.Body.Bytes(), &got)
		json.Unmarshal([]byte(c.want), &want)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s %s: %d %s\n원함 %s", c.method, c.path, w.Code, w.Body, c.want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/v1/secrets?scope=workspace", nil))
	if w.Code != 307 || w.Header().Get("Location") != "http://example.com/api/v1/secrets/?scope=workspace" || w.Body.Len() != 0 {
		t.Errorf("FastAPI 처럼 본문 없는 307: %d %q %q", w.Code, w.Header().Get("Location"), w.Body)
	}
}

func TestOrderedStringsKeepFirstPosition(t *testing.T) {
	o := orderedStrings{values: map[string]string{}}
	o.set("B", "org")
	o.set("A", "org")
	o.set("B", "ws")
	b, _ := json.Marshal(o)
	if string(b) != `{"B":"ws","A":"org"}` {
		t.Error(string(b))
	}
}
