//go:build integration

package itest

import (
	"context"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
)

// state 서비스 (parity/test_state.py 를 옮긴 것). 올리는 상태 파일은 Python json.dumps 가 만든 바이트 그대로 (testdata/state).

var stateResponseTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?Z$`)

func stateInput(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/state/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// stateNorm 은 실행마다 달라지는 값(S3 버전 ID, 시각, 이름)을 자리표시로 바꾼다. 버전 ID 는 처음 본 순서로 <v1>, <v2>…
// (응답의 키 순서대로 본다 — pyjson.Object).
type stateNorm struct {
	replace  [][2]string
	versions map[string]string
}

var stateIDKeys = map[string]bool{"id": true, "version_id": true, "s3_version_id": true, "version1_id": true, "version2_id": true}

func (n *stateNorm) norm(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			if s, ok := f.Value.(string); ok && stateIDKeys[f.Key] {
				if _, seen := n.versions[s]; !seen {
					n.versions[s] = "<v" + strconv.Itoa(len(n.versions)+1) + ">"
				}
				out = append(out, pyjson.Field{Key: f.Key, Value: n.versions[s]})
				continue
			}
			out = append(out, pyjson.Field{Key: f.Key, Value: n.norm(f.Value)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = n.norm(e)
		}
		return out
	case string:
		if stateResponseTime.MatchString(x) {
			return "<time>"
		}
		for _, r := range n.replace {
			x = strings.ReplaceAll(x, r[0], r[1])
		}
		return x
	}
	return v
}

func stateScenario(t *testing.T, stateURL, fake, rdURL, tag string) []any {
	ws := "ws-" + tag
	org1, org2, org3 := "org1-"+tag, "org2-"+tag, "org3-"+tag
	n := &stateNorm{replace: [][2]string{{ws, "<ws>"}, {org1, "<org1>"}, {org2, "<org2>"}, {org3, "<org3>"}}, versions: map[string]string{}}
	v1, v2 := stateInput(t, "v1"), stateInput(t, "v2")
	register := func(org string) {
		do(t, fake, jsonReq("POST", "/test/workspaces", map[string]any{"id": ws, "org": org, "name": ws}))
	}
	var out []any
	call := func(rq request) any {
		r := do(t, stateURL, rq)
		var location any
		if r.Status == 307 {
			u, _ := url.Parse(r.Header.Get("Location"))
			location = n.norm(u.Path)
		}
		out = append(out, []any{rq.Method, strings.ReplaceAll(n.norm(rq.Path).(string), tag, "<tag>"), r.Status, n.norm(r.Ordered), location})
		return r.Decoded
	}
	put := func(path string, content string, params url.Values) any {
		return call(request{Method: "PUT", Path: path, Content: content, Params: params})
	}
	p := "/api/v1/state/" + ws
	register(org1)
	call(request{Method: "GET", Path: "/health"})
	call(request{Method: "GET", Path: p})
	call(request{Method: "GET", Path: p + "/resources"})
	call(request{Method: "GET", Path: p + "/versions"})
	r1 := call(request{Method: "PUT", Path: p, Content: v1, Params: url.Values{"run_id": {"run-1"}, "user_id": {"u1"}},
		Headers: map[string]string{"content-type": "application/octet-stream"}}).(map[string]any)
	r2 := put(p, v2, nil).(map[string]any)
	put(p, v2, url.Values{"run_id": {""}})
	call(request{Method: "GET", Path: p})
	call(request{Method: "GET", Path: p + "/versions"})
	call(request{Method: "GET", Path: p, Params: url.Values{"version_id": {r1["id"].(string)}}})
	call(request{Method: "GET", Path: p, Params: url.Values{"version_id": {"no-such-version"}}})
	call(request{Method: "GET", Path: p + "/resources"})
	call(request{Method: "GET", Path: p + "/diff", Params: url.Values{"version1": {r1["id"].(string)}, "version2": {r2["id"].(string)}}})
	call(request{Method: "GET", Path: p + "/diff", Params: url.Values{"version1": {r1["id"].(string)}, "version2": {"no-such-version"}}})
	call(request{Method: "GET", Path: p + "/diff", Params: url.Values{"version1": {r1["id"].(string)}}})
	put(p, "not json", nil)
	put(p, "[]", nil)
	put(p, v2, nil)
	// 다른 인스턴스가 이름을 바꾸는 중 (Redis 표시) 이면 쓰기는 423
	opt, err := redis.ParseURL(rdURL)
	if err != nil {
		t.Fatal(err)
	}
	rd := redis.NewClient(opt)
	defer rd.Close()
	ctx := context.Background()
	rd.Set(ctx, "state_write_block:"+ws, "rename", time.Minute)
	put(p, v2, nil)
	rd.Del(ctx, "state_write_block:"+ws)
	call(jsonReq("POST", "/api/v1/state/rename", map[string]any{"workspace_id": ws, "old_org_name": org1, "old_workspace_name": ws,
		"new_org_name": org2, "new_workspace_name": ws}))
	call(request{Method: "GET", Path: p})
	register(org2)
	call(request{Method: "GET", Path: p})
	call(request{Method: "GET", Path: p + "/versions"})
	call(jsonReq("POST", "/api/v1/state/rename-organization", map[string]any{"organization_id": "o", "old_org_name": org2, "new_org_name": org3,
		"workspaces": []any{map[string]any{"id": ws, "name": ws}}}))
	register(org3)
	call(request{Method: "GET", Path: p + "/versions"})
	call(jsonReq("POST", "/api/v1/state/rename-organization", map[string]any{"organization_id": "o", "old_org_name": org3, "new_org_name": org1}))
	call(request{Method: "POST", Path: p + "/invalidate"})
	call(request{Method: "DELETE", Path: p})
	call(request{Method: "GET", Path: p})
	call(request{Method: "GET", Path: p + "/versions"})
	call(request{Method: "DELETE", Path: p})
	// 없는 워크스페이스 (workspace 서비스가 404)
	call(request{Method: "GET", Path: "/api/v1/state/missing-" + tag})
	put("/api/v1/state/missing-"+tag, v1, nil)
	call(request{Method: "DELETE", Path: "/api/v1/state/missing-" + tag})
	// 요청 본문 오류
	call(jsonReq("POST", "/api/v1/state/rename", map[string]any{"workspace_id": "w"}))
	call(jsonReq("POST", "/api/v1/state/rename-organization", map[string]any{"organization_id": "o", "old_org_name": "a", "new_org_name": "b", "workspaces": "x"}))
	call(jsonReq("POST", "/api/v1/state/rename-organization", map[string]any{"organization_id": "o", "old_org_name": "a", "new_org_name": "b", "workspaces": []any{1}}))
	call(jsonReq("POST", "/api/v1/state/rename-organization", map[string]any{"organization_id": "o", "old_org_name": "a",
		"workspaces": []any{map[string]any{"id": "i"}, map[string]any{"name": 3, "id": "j"}}}))
	// 없는 경로·메서드·끝 슬래시
	call(request{Method: "GET", Path: p + "/versions/abc"})
	call(request{Method: "PATCH", Path: p})
	call(request{Method: "GET", Path: p + "/"})
	return out
}

func TestStateScenario(t *testing.T) {
	golden(t, "state/scenario", stateScenario(t, base(t, "state"), base(t, "fake"), base(t, "redis"), "go-"+randHex(8)))
}

// 올리기·버전 목록·옛 버전 읽기·쓰기 차단·지우기 (parity 의 두 판 섞기 시험을 Go 판 하나로).
func TestStateLifecycle(t *testing.T) {
	stateURL, fake, rdURL := base(t, "state"), base(t, "fake"), base(t, "redis")
	ws := "ws-life-" + randHex(8)
	do(t, fake, jsonReq("POST", "/test/workspaces", map[string]any{"id": ws, "org": "org-life", "name": ws}))
	v1, v2 := stateInput(t, "v1"), stateInput(t, "v2")
	p := "/api/v1/state/" + ws
	putV := func(content string) map[string]any {
		r := do(t, stateURL, request{Method: "PUT", Path: p, Content: content, Params: url.Values{"run_id": {"r1"}}})
		if r.Status != 200 {
			t.Fatalf("올리기 %d %s", r.Status, r.Body)
		}
		return r.Decoded.(map[string]any)
	}
	first := putV(v1)
	got := do(t, stateURL, request{Method: "GET", Path: p}).Decoded.(map[string]any)
	if got["version_id"] != first["id"] || got["data"] != v1 || got["serial"] != float64(1) {
		t.Fatalf("읽기 %v", got)
	}
	second := putV(v2)
	versions := do(t, stateURL, request{Method: "GET", Path: p + "/versions"}).Decoded.(map[string]any)["versions"].([]any)
	if len(versions) != 2 || versions[0].(map[string]any)["id"] != second["id"] || versions[1].(map[string]any)["id"] != first["id"] {
		t.Fatalf("버전 목록 %v", versions)
	}
	if old := do(t, stateURL, request{Method: "GET", Path: p, Params: url.Values{"version_id": {first["id"].(string)}}}).Decoded.(map[string]any); old["data"] != v1 {
		t.Fatalf("옛 버전 %v", old["data"])
	}
	opt, _ := redis.ParseURL(rdURL)
	rd := redis.NewClient(opt)
	defer rd.Close()
	rd.Set(context.Background(), "state_write_block:"+ws, "rename", time.Minute)
	if r := do(t, stateURL, request{Method: "PUT", Path: p, Content: v2}); r.Status != 423 {
		t.Fatalf("쓰기 차단 %d", r.Status)
	}
	rd.Del(context.Background(), "state_write_block:"+ws)
	if r := do(t, stateURL, request{Method: "DELETE", Path: p}); r.Status != 200 {
		t.Fatalf("지우기 %d", r.Status)
	}
	if r := do(t, stateURL, request{Method: "GET", Path: p}); r.Status != 404 {
		t.Fatalf("지운 뒤 %d", r.Status)
	}
}
