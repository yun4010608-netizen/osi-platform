//go:build integration

package itest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// lock 서비스 (parity/test_lock.py 를 옮긴 것).

var (
	lockResponseTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?Z$`)
	lockStoredTime   = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?\+00:00$`)
)

func randHex(n int) string {
	b := make([]byte, n/2)
	rand.Read(b)
	return hex.EncodeToString(b)
}

func jsonReq(method, path string, body any) request {
	return request{Method: method, Path: path, JSON: body, HasJSON: true}
}

// lockScenario 는 parity 의 SCENARIO 다. {ws} 는 실행마다 다른 워크스페이스 id.
var lockScenario = []request{
	{Method: "GET", Path: "/health"},
	jsonReq("POST", "/api/v1/locks/{ws}/lock", map[string]any{"user_id": "u1", "run_id": "r1"}),
	jsonReq("POST", "/api/v1/locks/{ws}/lock", map[string]any{"user_id": "u2", "run_id": "r2", "operation": "apply"}),
	jsonReq("POST", "/api/v1/locks/{ws}/lock", map[string]any{"user_id": "u1", "run_id": "r1", "operation": "apply"}),
	{Method: "GET", Path: "/api/v1/locks/{ws}"},
	{Method: "GET", Path: "/api/v1/locks"},
	{Method: "DELETE", Path: "/api/v1/locks/{ws}/lock", Params: url.Values{"run_id": {"r2"}}},
	{Method: "DELETE", Path: "/api/v1/locks/{ws}/lock", Params: url.Values{"user_id": {"u2"}}},
	{Method: "DELETE", Path: "/api/v1/locks/{ws}/lock"},
	jsonReq("POST", "/api/v1/locks/{ws}/lock/transfer", map[string]any{"from_run_id": "x", "to_run_id": "y"}),
	jsonReq("POST", "/api/v1/locks/{ws}/lock/transfer", map[string]any{"from_run_id": "r1", "to_run_id": "r3", "user_id": "u3"}),
	{Method: "DELETE", Path: "/api/v1/locks/{ws}/lock", Params: url.Values{"user_id": {"u3"}}},
	{Method: "GET", Path: "/api/v1/locks/{ws}"},
	{Method: "DELETE", Path: "/api/v1/locks/{ws}-none/lock", Params: url.Values{"run_id": {"r1"}}},
	{Method: "POST", Path: "/api/v1/locks/{ws}-none/force-unlock"},
	jsonReq("POST", "/api/v1/locks/{ws}-2/lock", map[string]any{"user_id": "u1", "run_id": "r1"}),
	{Method: "POST", Path: "/api/v1/locks/{ws}-2/force-unlock"},
	{Method: "GET", Path: "/api/v1/locks/{ws}-2"},
	// 요청 본문 오류
	jsonReq("POST", "/api/v1/locks/{ws}/lock", map[string]any{"run_id": "r1"}),
	jsonReq("POST", "/api/v1/locks/{ws}/lock", map[string]any{}),
	jsonReq("POST", "/api/v1/locks/{ws}/lock", map[string]any{"user_id": 5, "run_id": nil}),
	{Method: "POST", Path: "/api/v1/locks/{ws}/lock"},
	jsonReq("POST", "/api/v1/locks/{ws}/lock", []any{1}),
	{Method: "POST", Path: "/api/v1/locks/{ws}/lock", Content: `{"user_id":"u","run_id":"r"}`, Headers: map[string]string{"content-type": "text/plain"}},
	jsonReq("POST", "/api/v1/locks/{ws}/lock/transfer", map[string]any{"to_run_id": "y"}),
	// 없는 경로·메서드·끝 슬래시
	{Method: "GET", Path: "/api/v1/nope"},
	{Method: "PUT", Path: "/api/v1/locks/{ws}/lock"},
	{Method: "GET", Path: "/api/v1/locks/"},
}

// 같은 요청에 Python 판과 같은 상태 코드·JSON 이다 (시각은 형식만, 워크스페이스 id 는 자리표시).
func TestLockScenario(t *testing.T) {
	lock := base(t, "lock")
	ws := "itest-go-" + randHex(8)
	var out []any
	for _, rq := range lockScenario {
		path := rq.Path
		rq.Path = strings.ReplaceAll(rq.Path, "{ws}", ws)
		r := do(t, lock, rq)
		body := r.Decoded
		if path == "/api/v1/locks" {
			if list, ok := body.([]any); ok { // 표를 함께 쓰므로 이 실행의 잠금만
				var mine []any
				for _, it := range list {
					if id, _ := it.(map[string]any)["workspace_id"].(string); strings.HasPrefix(id, ws) {
						mine = append(mine, it)
					}
				}
				body = append([]any{}, mine...)
			}
		}
		body = walk(body, func(s string) any {
			if lockResponseTime.MatchString(s) {
				return "<time>"
			}
			return strings.ReplaceAll(s, ws, "<ws>")
		})
		var location any
		if r.Status == 307 {
			u, _ := url.Parse(r.Header.Get("Location"))
			location = u.Path
		}
		out = append(out, []any{rq.Method, path, r.Status, body, location})
	}
	golden(t, "lock/scenario", out)
}

// 잡기·이어 잡기(apply)·넘기기·풀기·강제 풀기 (parity 의 두 판 섞기 시험을 Go 판 하나로).
func TestLockLifecycle(t *testing.T) {
	lock := base(t, "lock")
	ws := "itest-life-" + randHex(8)
	p := "/api/v1/locks/" + ws + "/lock"
	held := do(t, lock, jsonReq("POST", p, map[string]any{"user_id": "u1", "run_id": "plan-1"}))
	if held.Status != 200 {
		t.Fatalf("잡기 %d %s", held.Status, held.Body)
	}
	seen := do(t, lock, request{Method: "GET", Path: "/api/v1/locks/" + ws}).Decoded.(map[string]any)
	if seen["locked"] != true || !jsonEqual(t, seen["lock_info"], held.Decoded.(map[string]any)["lock_info"]) {
		t.Fatalf("잡은 잠금이 안 보인다: %v", seen)
	}
	steps := []struct {
		rq   request
		want int
	}{
		{jsonReq("POST", p, map[string]any{"user_id": "u2", "run_id": "other"}), 409},
		{jsonReq("POST", p, map[string]any{"user_id": "u1", "run_id": "plan-1", "operation": "apply"}), 200},
		{jsonReq("POST", p+"/transfer", map[string]any{"from_run_id": "plan-1", "to_run_id": "apply-1", "user_id": "u1"}), 200},
		{request{Method: "DELETE", Path: p, Params: url.Values{"run_id": {"plan-1"}}}, 403},
		{request{Method: "DELETE", Path: p, Params: url.Values{"run_id": {"apply-1"}}}, 200},
		{jsonReq("POST", p, map[string]any{"user_id": "u1", "run_id": "plan-2"}), 200},
		{jsonReq("POST", p+"/transfer", map[string]any{"from_run_id": "plan-2", "to_run_id": "apply-2"}), 200},
	}
	for i, s := range steps {
		if r := do(t, lock, s.rq); r.Status != s.want {
			t.Fatalf("%d: %s %s → %d, want %d (%s)", i, s.rq.Method, s.rq.Path, r.Status, s.want, r.Body)
		}
	}
	info := do(t, lock, request{Method: "GET", Path: "/api/v1/locks/" + ws}).Decoded.(map[string]any)["lock_info"].(map[string]any)
	if info["run_id"] != "apply-2" {
		t.Fatalf("넘긴 잠금 %v", info)
	}
	if m := do(t, lock, request{Method: "POST", Path: "/api/v1/locks/" + ws + "/force-unlock"}).Decoded.(map[string]any)["message"]; m != "강제 잠금 해제 완료" {
		t.Fatalf("강제 풀기 %v", m)
	}
	if do(t, lock, request{Method: "GET", Path: "/api/v1/locks/" + ws}).Decoded.(map[string]any)["locked"] != false {
		t.Fatal("강제로 풀었는데 잠겨 있다")
	}
}

func jsonEqual(t *testing.T, a, b any) bool {
	t.Helper()
	return deepEqual(plain(t, a), plain(t, b))
}

// DynamoDB 에 쓴 항목의 속성·형식이 Python 판과 같다 (모두 문자열, 시각은 isoformat +00:00).
func TestLockStoredItem(t *testing.T) {
	lock := base(t, "lock")
	ws := "itest-item-" + randHex(8)
	if r := do(t, lock, jsonReq("POST", "/api/v1/locks/"+ws+"/lock", map[string]any{"user_id": "u", "run_id": "r"})); r.Status != 200 {
		t.Fatalf("%d %s", r.Status, r.Body)
	}
	defer do(t, lock, request{Method: "POST", Path: "/api/v1/locks/" + ws + "/force-unlock"})
	cfg, err := config.LoadDefaultConfig(context.Background(), config.WithRegion("ap-northeast-2"))
	if err != nil {
		t.Fatal(err)
	}
	table := os.Getenv("LOCK_DYNAMODB_TABLE")
	if table == "" {
		table = "osi-platform-locks"
	}
	got, err := dynamodb.NewFromConfig(cfg).GetItem(context.Background(), &dynamodb.GetItemInput{TableName: aws.String(table),
		Key: map[string]types.AttributeValue{"LockID": &types.AttributeValueMemberS{Value: ws}}})
	if err != nil {
		t.Fatal(err)
	}
	shape := map[string]any{}
	for k, v := range got.Item {
		s, ok := v.(*types.AttributeValueMemberS)
		if !ok {
			t.Fatalf("%s 가 문자열이 아니다: %T", k, v)
		}
		switch k {
		case "LockID":
		case "locked_at", "expires_at":
			if !lockStoredTime.MatchString(s.Value) {
				t.Errorf("%s 형식 %q", k, s.Value)
			}
		default:
			shape[k] = s.Value
		}
	}
	golden(t, "lock/stored_item", shape)
}

// 운영과 같은 assume_role 경로로 자격 증명을 받았다 (가짜 auth 의 service-token 호출).
func TestLockUsesServiceTokenChain(t *testing.T) {
	fake := base(t, "fake")
	// lock·state 는 자격 증명 캐시가 따로라 처음 AWS 를 부를 때 하나씩 받는다. 시험 순서와 상관없게 둘 다 한 번씩 부른다
	ws := "ws-chain-" + randHex(8)
	do(t, fake, jsonReq("POST", "/test/workspaces", map[string]any{"id": ws, "org": "org-chain", "name": ws}))
	do(t, base(t, "state"), request{Method: "GET", Path: "/api/v1/state/" + ws})
	do(t, base(t, "lock"), request{Method: "GET", Path: "/api/v1/locks"})
	calls, ok := do(t, fake, request{Method: "GET", Path: "/calls"}).Decoded.([]any)
	if !ok || len(calls) == 0 {
		t.Fatalf("service-token 호출이 없다: %v", calls)
	}
	n := 0 // 다른 서비스의 시험이 남긴 다른 호출도 섞여 있다
	for _, c := range calls {
		if m, _ := c.(map[string]any); m["service"] == "osi-platform-service" && m["purpose"] == "aws-chain-credentials" {
			n++
		}
	}
	if n < 2 {
		t.Errorf("assume_role 경로의 service-token 호출이 %d 개", n)
	}
}
