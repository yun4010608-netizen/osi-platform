//go:build integration

package itest

import (
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"osi/internal/pyjson"
)

// secret 서비스 (parity/test_secret.py 를 옮긴 것).

var (
	secretTime = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?Z$`)
	secretUUID = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
)

// secretNorm 은 uuid(처음 본 순서로 <id1>…, 키도), 시각, 범위 id 를 자리표시로 바꾼다.
type secretNorm struct {
	tag string
	ids map[string]string
}

func (n *secretNorm) str(s string) string {
	if secretTime.MatchString(s) {
		return "<time>"
	}
	if m := secretUUID.FindString(s); m == s && s != "" {
		if _, ok := n.ids[s]; !ok {
			n.ids[s] = "<id" + strconv.Itoa(len(n.ids)+1) + ">"
		}
		return n.ids[s]
	}
	return strings.ReplaceAll(s, n.tag, "<tag>")
}

func (n *secretNorm) norm(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			k := n.str(f.Key)
			out = append(out, pyjson.Field{Key: k, Value: n.norm(f.Value)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = n.norm(e)
		}
		return out
	case string:
		return n.str(x)
	}
	return v
}

func secretScenario(t *testing.T, secretURL, tag string) []any {
	n := &secretNorm{tag: tag, ids: map[string]string{}}
	org, proj, ws := "org-"+tag, "proj-"+tag, "ws-"+tag
	var out []any
	call := func(rq request) map[string]any {
		r := do(t, secretURL, rq)
		body := r.Ordered
		if len(r.Body) == 0 {
			body = ""
		}
		if list, ok := body.([]any); ok && len(list) > 0 {
			if first, ok := list[0].(pyjson.Object); ok && hasKey(first, "name") {
				// ORDER BY created_at 은 초 단위라 같은 초에 만든 것끼리의 순서는 정해지지 않는다
				sort.SliceStable(list, func(i, j int) bool { return getKey(list[i], "name") < getKey(list[j], "name") })
			}
		}
		var location any
		if r.Status == 307 {
			u, _ := url.Parse(r.Header.Get("Location"))
			location = u.Path
		}
		path := secretUUID.ReplaceAllStringFunc(rq.Path, n.str)
		out = append(out, []any{rq.Method, strings.ReplaceAll(path, tag, "<tag>"), r.Status, n.norm(body), location})
		m, _ := r.Decoded.(map[string]any)
		return m
	}
	create := func(name, value, scope, scopeID string, extra map[string]any) map[string]any {
		body := map[string]any{"name": name, "value": value, "scope": scope, "scope_id": scopeID}
		for k, v := range extra {
			body[k] = v
		}
		return call(jsonReq("POST", "/api/v1/secrets/", body))
	}
	list := func(q url.Values) request { return request{Method: "GET", Path: "/api/v1/secrets/", Params: q} }
	wsQ := url.Values{"scope": {"workspace"}, "scope_id": {ws}}
	call(request{Method: "GET", Path: "/health"})
	call(list(wsQ))
	create("A", "org-a", "organization", org, nil)
	create("B", "proj-b", "project", proj, map[string]any{"sensitive": false})
	wsA := create("A", "ws-a 값 \"quoted\" ☃", "workspace", ws, map[string]any{"description": nil})
	wsC := create("C", "ws-c", "workspace", ws, map[string]any{"sensitive": "no", "description": "설명"})
	create("A", "dup", "workspace", ws, nil)
	call(list(wsQ))
	call(request{Method: "GET", Path: "/api/v1/secrets/" + wsA["id"].(string)})
	call(request{Method: "GET", Path: "/api/v1/secrets/" + uuid4()})
	call(jsonReq("PUT", "/api/v1/secrets/"+wsC["id"].(string), map[string]any{"value": "ws-c-rotated"}))
	call(jsonReq("PUT", "/api/v1/secrets/"+uuid4(), map[string]any{"value": "x"}))
	resolve := func(project string) {
		call(jsonReq("POST", "/api/v1/secrets/resolve", map[string]any{"workspace_id": ws, "project_id": project, "organization_id": org}))
	}
	resolve(proj)
	resolve("")
	call(request{Method: "DELETE", Path: "/api/v1/secrets/" + wsA["id"].(string)})
	call(request{Method: "GET", Path: "/api/v1/secrets/" + wsA["id"].(string)})
	call(request{Method: "DELETE", Path: "/api/v1/secrets/" + wsA["id"].(string)})
	resolve(proj)
	call(request{Method: "GET", Path: "/api/v1/secrets/resolve"})
	// 요청 오류 (422)
	call(jsonReq("POST", "/api/v1/secrets/", map[string]any{"name": "n"}))
	call(jsonReq("POST", "/api/v1/secrets/", map[string]any{"name": "n", "value": "v", "scope": "team", "scope_id": "s", "sensitive": "maybe", "description": 5}))
	call(jsonReq("POST", "/api/v1/secrets/", map[string]any{"name": "n", "value": "v", "scope": "workspace", "scope_id": "s", "sensitive": 2}))
	call(jsonReq("POST", "/api/v1/secrets/", map[string]any{"name": "n", "value": "v", "scope": "workspace", "scope_id": "s", "sensitive": nil}))
	call(jsonReq("POST", "/api/v1/secrets/", []any{1}))
	call(list(nil))
	call(list(url.Values{"scope": {"x"}, "scope_id": {"s"}}))
	call(list(url.Values{"scope": {"x"}}))
	call(jsonReq("PUT", "/api/v1/secrets/"+wsC["id"].(string), map[string]any{}))
	call(jsonReq("POST", "/api/v1/secrets/resolve", map[string]any{"workspace_id": "w"}))
	// 끝 슬래시·없는 경로·메서드
	call(request{Method: "GET", Path: "/api/v1/secrets", Params: wsQ})
	call(request{Method: "GET", Path: "/api/v1/nope"})
	call(request{Method: "PATCH", Path: "/api/v1/secrets/" + wsC["id"].(string)})
	return out
}

func hasKey(o pyjson.Object, key string) bool {
	for _, f := range o {
		if f.Key == key {
			return true
		}
	}
	return false
}

func getKey(v any, key string) string {
	o, _ := v.(pyjson.Object)
	for _, f := range o {
		if f.Key == key {
			s, _ := f.Value.(string)
			return s
		}
	}
	return ""
}

func uuid4() string {
	b := randHex(32)
	return b[0:8] + "-" + b[8:12] + "-4" + b[13:16] + "-a" + b[17:20] + "-" + b[20:32]
}

func TestSecretScenario(t *testing.T) {
	golden(t, "secret/scenario", secretScenario(t, base(t, "secret"), "go-"+randHex(8)))
}

// 만들기·풀기·바꾸기·지우기와 저장 행의 형식 (parity 의 두 판 섞기 시험을 Go 판 하나로, 행 형식은 Python 판이 쓴 것과 같아야 한다).
func TestSecretStoredRow(t *testing.T) {
	secretURL, db := base(t, "secret"), mysqlDB(t)
	ws := "ws-row-" + randHex(8)
	made := do(t, secretURL, jsonReq("POST", "/api/v1/secrets/", map[string]any{"name": "GO_ONLY", "value": "고 ☃", "scope": "workspace", "scope_id": ws}))
	if made.Status != 201 {
		t.Fatalf("만들기 %d %s", made.Status, made.Body)
	}
	id := made.Decoded.(map[string]any)["id"].(string)
	body := map[string]any{"workspace_id": ws, "project_id": "", "organization_id": ""}
	if got := do(t, secretURL, jsonReq("POST", "/api/v1/secrets/resolve", body)).Decoded; !jsonEqual(t, got, map[string]any{"GO_ONLY": "고 ☃"}) {
		t.Fatalf("풀기 %v", got)
	}
	if r := do(t, secretURL, jsonReq("PUT", "/api/v1/secrets/"+id, map[string]any{"value": "rotated"})); r.Status != 200 {
		t.Fatalf("바꾸기 %d", r.Status)
	}
	if got := do(t, secretURL, jsonReq("POST", "/api/v1/secrets/resolve", body)).Decoded.(map[string]any)["GO_ONLY"]; got != "rotated" {
		t.Fatalf("바꾼 값 %v", got)
	}
	var raw string
	if err := db.QueryRow("SELECT data FROM secret_values WHERE path LIKE ?", "osi-platform/workspaces/"+ws+"/secrets/%").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	// 키 순서·구분자까지 Python json.dumps 가 쓴 것과 같다 (암호문은 nonce 가 달라 매번 다르다)
	shape := regexp.MustCompile(`"encrypted_value": "[^"]+"`).ReplaceAllString(raw, `"encrypted_value": "…"`)
	shape = strings.ReplaceAll(strings.ReplaceAll(shape, id, "<id>"), "GO_ONLY", "X")
	golden(t, "secret/stored_row", strings.ReplaceAll(shape, ws, "<ws>"))
	if r := do(t, secretURL, request{Method: "DELETE", Path: "/api/v1/secrets/" + id}); r.Status != 204 {
		t.Fatalf("지우기 %d", r.Status)
	}
	var n int
	db.QueryRow("SELECT COUNT(*) FROM secret_values WHERE path LIKE ?", "osi-platform/workspaces/"+ws+"/secrets/%").Scan(&n)
	if n != 0 {
		t.Fatalf("지운 뒤 행 %d", n)
	}
}
