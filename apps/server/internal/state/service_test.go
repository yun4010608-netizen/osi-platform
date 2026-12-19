package state

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/redis/go-redis/v9"
)

// workspaceAPI 는 workspace 서비스의 이름 조회 응답을 흉내낸다.
func workspaceAPI(t *testing.T, handler http.HandlerFunc) string {
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv.URL
}

func testService(t *testing.T, api s3API, wsURL string) (service, *miniredis.Miniredis) {
	mr := miniredis.RunT(t)
	return service{
		s3:           newBucket(api),
		guard:        redisGuard{client: redis.NewClient(&redis.Options{Addr: mr.Addr()}), ttl: 900 * time.Second},
		workspaceURL: wsURL,
		http:         &http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		log:          slog.New(slog.DiscardHandler),
	}, mr
}

func named(org, name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"organization_name":"` + org + `","name":"` + name + `"}`))
	}
}

func TestNamesFallbackAndNotFound(t *testing.T) {
	ctx := context.Background()
	slug := workspaceAPI(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"organization_name":"","organization_slug":"acme","name":"net"}`))
	})
	s, _ := testService(t, &fakeS3{}, slug)
	if org, name, err := s.names(ctx, "ws-1"); org != "acme" || name != "net" || err != nil {
		t.Errorf("organization_name 이 비면 slug: %s %s %v", org, name, err)
	}
	missing := workspaceAPI(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) })
	s, _ = testService(t, &fakeS3{}, missing)
	if _, _, err := s.names(ctx, "ws-1"); !errors.Is(err, errWorkspaceNotFound) {
		t.Errorf("200 이 아니면 404: %v", err)
	}
	s.workspaceURL = "http://127.0.0.1:1"
	if _, _, err := s.names(ctx, "ws-1"); !errors.Is(err, errWorkspaceNotFound) {
		t.Errorf("닿지 않아도 404: %v", err)
	}
}

// Python WriteGuard 와 같은 Redis 키라서 Python 인스턴스가 막은 워크스페이스도 423 이다.
func TestUpdateRejectedWhileAnotherInstanceRenames(t *testing.T) {
	s, mr := testService(t, &fakeS3{}, workspaceAPI(t, named("acme", "net")))
	mr.Set("state_write_block:ws-1", "rename")
	_, err := s.updateState(context.Background(), "ws-1", []byte(`{}`), nil, nil)
	var he httpError
	if !errors.As(err, &he) || he.status != 423 || he.detail != "Workspace is locked" {
		t.Fatalf("%v", err)
	}
	mr.Del("state_write_block:ws-1")
	if _, err := s.updateState(context.Background(), "ws-1", []byte(`{}`), nil, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRenameBlocksWritesAndUnblocksAfter(t *testing.T) {
	k := key("o1", "net")
	api := &fakeS3{pages: []*s3.ListObjectVersionsOutput{{Versions: []types.ObjectVersion{ver(k, "v1", 1, true)}}}}
	s, mr := testService(t, api, "")
	var blockedDuring bool
	s.s3.api = &copyHook{fakeS3: api, onCopy: func() { blockedDuring = mr.Exists("state_write_block:ws-1") }}
	if err := s.renameWorkspace(context.Background(), "ws-1", "o1", "net", "o2", "net"); err != nil {
		t.Fatal(err)
	}
	if !blockedDuring || mr.Exists("state_write_block:ws-1") {
		t.Errorf("옮기는 동안만 막아야 한다: 중=%v 뒤=%v", blockedDuring, mr.Exists("state_write_block:ws-1"))
	}
	if ttl := mr.TTL("state_write_block:ws-1"); ttl != 0 {
		t.Errorf("푼 뒤 TTL %v", ttl)
	}
}

type copyHook struct {
	*fakeS3
	onCopy func()
}

func (c *copyHook) CopyObject(ctx context.Context, in *s3.CopyObjectInput, o ...func(*s3.Options)) (*s3.CopyObjectOutput, error) {
	c.onCopy()
	return c.fakeS3.CopyObject(ctx, in, o...)
}

func TestOrganizationRenameRollsBackOnFailure(t *testing.T) {
	a, b := key("old", "a"), key("old", "b")
	api := &fakeS3{copyErrAt: 2, pages: []*s3.ListObjectVersionsOutput{
		{Versions: []types.ObjectVersion{ver(a, "a1", 1, true)}}, // a 옮김
		{}, // a 옮긴 뒤 남은 것 확인
		{Versions: []types.ObjectVersion{ver(b, "b1", 1, true)}},                // b 복사 실패
		{Versions: []types.ObjectVersion{ver(key("new", "a"), "a1n", 2, true)}}, // a 되돌리기
	}}
	s, mr := testService(t, api, "")
	err := s.renameOrganization(context.Background(), "org-1", "old", "new", []workspaceRef{{"wa", "a"}, {"wb", "b"}})
	var rt runtimeError
	if !errors.As(err, &rt) || !strings.HasPrefix(rt.msg, "Organization rename 실패 (rollback 완료): S3 복사 실패") {
		t.Fatalf("%v", err)
	}
	last := api.copies[len(api.copies)-1]
	if *last.Key != a || !strings.Contains(*last.CopySource, "organizations/new/workspaces/a/") {
		t.Errorf("옮긴 a 를 원래 자리로 되돌려야 한다: %s → %s", *last.CopySource, *last.Key)
	}
	if mr.Exists("state_write_block:wa") || mr.Exists("state_write_block:wb") {
		t.Error("실패해도 쓰기 차단은 풀어야 한다")
	}
}

func TestOrganizationRenameWithoutListDoesNotFollowRedirect(t *testing.T) {
	ws := workspaceAPI(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/api/v1/workspaces/?"+r.URL.RawQuery, http.StatusTemporaryRedirect)
	})
	s, _ := testService(t, &fakeS3{}, ws)
	err := s.renameOrganization(context.Background(), "org-1", "old", "new", nil)
	var he httpError
	if !errors.As(err, &he) || he.status != 502 || he.detail != "Workspace Service 비정상 응답: 307" {
		t.Errorf("Python 과 같이 502: %v", err)
	}
}

// 기대 본문은 Python state 서비스(FastAPI)에 같은 요청을 보내 뽑은 응답이다.
func TestHandlerValidationMatchesFastAPI(t *testing.T) {
	s, _ := testService(t, &fakeS3{}, "")
	h := handler(s)
	cases := []struct{ method, path, body, want string }{
		{"POST", "/api/v1/state/rename", `{"workspace_id":"w"}`,
			`{"detail":[{"type":"missing","loc":["body","old_org_name"],"msg":"Field required","input":{"workspace_id":"w"}},{"type":"missing","loc":["body","old_workspace_name"],"msg":"Field required","input":{"workspace_id":"w"}},{"type":"missing","loc":["body","new_org_name"],"msg":"Field required","input":{"workspace_id":"w"}},{"type":"missing","loc":["body","new_workspace_name"],"msg":"Field required","input":{"workspace_id":"w"}}]}`},
		{"POST", "/api/v1/state/rename-organization", `{"organization_id":"o","old_org_name":"a","new_org_name":"b","workspaces":"x"}`,
			`{"detail":[{"type":"list_type","loc":["body","workspaces"],"msg":"Input should be a valid list","input":"x"}]}`},
		{"POST", "/api/v1/state/rename-organization", `{"organization_id":"o","old_org_name":"a","new_org_name":"b","workspaces":[1]}`,
			`{"detail":[{"type":"model_attributes_type","loc":["body","workspaces",0],"msg":"Input should be a valid dictionary or object to extract fields from","input":1}]}`},
		{"POST", "/api/v1/state/rename-organization", `{"organization_id":"o","old_org_name":"a","new_org_name":"b","workspaces":[{"id":"i"},{"name":3,"id":"j"}]}`,
			`{"detail":[{"type":"missing","loc":["body","workspaces",0,"name"],"msg":"Field required","input":{"id":"i"}},{"type":"string_type","loc":["body","workspaces",1,"name"],"msg":"Input should be a valid string","input":3}]}`},
		{"GET", "/api/v1/state/w/diff", "",
			`{"detail":[{"type":"missing","loc":["query","version1"],"msg":"Field required","input":null},{"type":"missing","loc":["query","version2"],"msg":"Field required","input":null}]}`},
		{"POST", "/api/v1/state/w/invalidate", "", `{"detail":"Cache invalidated"}`},
		{"GET", "/health", "", `{"status":"ok","service":"state-manager","services":{}}`},
		{"PATCH", "/api/v1/state/w", "", `{"detail":"Method Not Allowed"}`},
		{"GET", "/api/v1/state/w/versions/abc", "", `{"detail":"Not Found"}`},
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
}

func TestNewRequiresTLSRedisInProduction(t *testing.T) {
	env := map[string]string{"OSI_ENV": "production", "STATE_REDIS_URL": "redis://cache:6379/0"}
	_, err := New(func(k string) string { return env[k] })
	if err == nil || !strings.Contains(err.Error(), "STATE_REDIS_URL") {
		t.Fatalf("%v", err)
	}
}
