// osi-itest-fakes 는 통합 시험(itest)·parity 의 가짜 서비스다 (Python parity/fake_services.py·fake_backend.py 를 옮긴 것).
// 응답 본문·키 순서·문구가 Python 판과 같다 (기대값을 Python 판 시절에 기록했다).
//
//	osi-itest-fakes -services 127.0.0.1:18006 -backend 127.0.0.1:18020
//
// services: auth 서비스 토큰, workspace·state·lock 서비스, TFC API, Google OAuth, GitHub (자세한 것은 각 처리기 주석).
// backend: gateway 의 모든 백엔드 — 받은 요청을 JSON 으로 돌려주고, 토큰 확인·인가 판정·웹훅·SSE·정해 둔 응답을 흉내 낸다.
package main

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"osi/internal/pyjson"
)

func main() {
	services := flag.String("services", "127.0.0.1:18006", "가짜 서비스 주소")
	backend := flag.String("backend", "127.0.0.1:18020", "가짜 백엔드 주소")
	seed := flag.String("seed-aws", "", "주면 이 moto 주소에 상태 버킷·잠금 테이블을 만들고 끝낸다")
	flag.Parse()
	if *seed != "" {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := seedAWS(ctx, *seed); err != nil {
			log.Fatal(err)
		}
		return
	}
	go func() { log.Fatal(http.ListenAndServe(*backend, newBackend())) }()
	log.Fatal(http.ListenAndServe(*services, newServices()))
}

func load(s string) any {
	v, err := pyjson.Loads([]byte(s))
	if err != nil {
		panic(err)
	}
	return v
}

// pyStr 는 Python str() 이다 (f-string 안의 값).
func pyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case string:
		return x
	case pyjson.Int:
		return string(x)
	case float64:
		return pyjson.Float(x)
	}
	return pyjson.Dumps(v)
}

func get(o any, key string) (any, bool) {
	obj, _ := o.(pyjson.Object)
	for _, f := range obj {
		if f.Key == key {
			return f.Value, true
		}
	}
	return nil, false
}

func getStr(o any, key string) string {
	v, _ := get(o, key)
	s, _ := v.(string)
	return s
}

// merge 는 {"a": 1, **body} 다 (같은 키는 뒤가 이긴다, 자리는 처음 나온 곳).
func merge(first pyjson.Object, rest any) pyjson.Object {
	out := append(pyjson.Object{}, first...)
	obj, _ := rest.(pyjson.Object)
	for _, f := range obj {
		replaced := false
		for i := range out {
			if out[i].Key == f.Key {
				out[i].Value, replaced = f.Value, true
			}
		}
		if !replaced {
			out = append(out, f)
		}
	}
	return out
}

// sortKeys 는 json.dumps(..., sort_keys=True) 를 위해 키를 정렬한다.
func sortKeys(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			out = append(out, pyjson.Field{Key: f.Key, Value: sortKeys(f.Value)})
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = sortKeys(e)
		}
		return out
	}
	return v
}

// parseQS 는 Python parse_qs 다 (빈 값은 버린다). 키 순서도 지킨다.
func parseQS(raw string) (map[string][]string, []string) {
	out, order := map[string][]string{}, []string{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == '&' || r == ';' }) {
		k, v, _ := strings.Cut(part, "=")
		k, _ = url.QueryUnescape(strings.ReplaceAll(k, "+", " "))
		v, _ = url.QueryUnescape(strings.ReplaceAll(v, "+", " "))
		if v == "" {
			continue
		}
		if _, ok := out[k]; !ok {
			order = append(order, k)
		}
		out[k] = append(out[k], v)
	}
	return out, order
}

func first(q map[string][]string, key, def string) string {
	if v, ok := q[key]; ok && len(v) > 0 {
		return v[0]
	}
	return def
}

// ── 가짜 서비스 (Python fake_services.py) ──

var (
	tfcWorkspaces = load(`[{"id": "tws-a", "attributes": {"name": "net-a", "terraform-version": "1.6.0", "working-directory": "infra", "vcs-repo": {"identifier": "o/r", "branch": "main", "repository-http-url": "https://example.com/o/r"}, "auto-apply": true, "description": "A 네트워크", "execution-mode": "remote", "file-triggers-enabled": true, "trigger-prefixes": ["modules/"], "trigger-patterns": []}}, {"id": "tws-b", "attributes": {"name": "net-b", "auto-apply": false, "file-triggers-enabled": false}}, {"id": "tws-c", "attributes": {"name": "net-c", "description": null, "file-triggers-enabled": true, "trigger-patterns": ["**/*.tf"]}}]`).([]any)
	tfcVars       = load(`{"tws-a": [{"id": "var-1", "attributes": {"key": "region", "value": "ap-northeast-2", "category": "terraform", "hcl": false, "sensitive": false}}, {"id": "var-2", "attributes": {"key": "TOKEN", "value": null, "category": "env", "hcl": false, "sensitive": true, "description": "비밀"}}], "tws-c": []}`)
	tfcState      = map[string]string{"tws-a": `{"version":4,"serial":7,"lineage":"a"}`, "tws-c": `{"version":4,"serial":2,"lineage":"c"}`}
	teams         = load(`[{"id": "team-a", "name": "Alpha"}, {"id": "team-b", "name": ""}, {"id": "team-c"}]`).([]any)
	users         = load(`[{"username": "parity-member", "email": "member@example.com", "name": "Parity Member"}, {"username": "parity-lead", "email": "lead@example.com", "name": "Parity Lead"}]`).([]any)
)

type services struct {
	mu                                                      sync.Mutex
	calls, googleCalls, locked, stateCalls, renameCalls, gh []any
	names                                                   map[string][2]string
	createdOrder                                            []string
	created                                                 map[string]pyjson.Object
	variables                                               map[string]map[string]bool
	log                                                     []any
	projectsCalls                                           int
}

func newServices() http.Handler {
	s := &services{names: map[string][2]string{}, created: map[string]pyjson.Object{}, variables: map[string]map[string]bool{},
		calls: []any{}, googleCalls: []any{}, locked: []any{}, stateCalls: []any{}, renameCalls: []any{}, gh: []any{}, log: []any{}}
	return s
}

// send 는 Python _send 다: 본문은 json.dumps(body) (raw 가 있으면 그대로), Content-Type 은 늘 application/json.
func send(w http.ResponseWriter, status int, body any, headers ...string) {
	var data string
	if raw, ok := body.(rawBody); ok {
		data = string(raw)
	} else {
		data = pyjson.Dumps(body)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		w.Header().Set(headers[i], headers[i+1])
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	io.WriteString(w, data)
}

type rawBody string

func readBody(r *http.Request) []byte {
	b, _ := io.ReadAll(r.Body)
	return b
}

// body 는 Python json.loads(raw or b"{}") 다 (읽지 못하면 nil).
func body(raw []byte) any {
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	v, err := pyjson.Loads(raw)
	if err != nil {
		return nil
	}
	return v
}

func (s *services) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.get(w, r)
	case http.MethodPost:
		s.post(w, r)
	case http.MethodPatch:
		raw := readBody(r)
		if strings.HasSuffix(r.URL.Path, "/vcs-trigger") {
			s.mu.Lock()
			s.log = append(s.log, fmt.Sprintf("trigger %s %s", strings.Split(r.URL.Path, "/")[4], pyjson.Dumps(sortKeys(body(raw)))))
			s.mu.Unlock()
			send(w, 200, pyjson.KV())
			return
		}
		send(w, 404, pyjson.KV("detail", "Not Found"))
	case http.MethodPut:
		raw := readBody(r)
		if rest, ok := strings.CutPrefix(r.URL.Path, "/api/v1/state/"); ok {
			s.mu.Lock()
			s.log = append(s.log, fmt.Sprintf("state %s %d", rest, len(raw)))
			s.mu.Unlock()
			send(w, 200, pyjson.KV("id", "v1"))
			return
		}
		send(w, 404, pyjson.KV("detail", "Not Found"))
	case http.MethodDelete:
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/v1/locks/") && strings.HasSuffix(p, "/lock") {
			q, order := parseQS(r.URL.RawQuery)
			call := pyjson.KV("unlock", strings.Split(p, "/")[4])
			for _, k := range order {
				call = append(call, pyjson.Field{Key: k, Value: q[k][0]})
			}
			s.mu.Lock()
			s.renameCalls = append(s.renameCalls, call)
			s.mu.Unlock()
			send(w, 200, pyjson.KV())
			return
		}
		if id, ok := strings.CutPrefix(p, "/api/v1/workspaces/"); ok {
			s.mu.Lock()
			delete(s.created, id)
			for i, k := range s.createdOrder {
				if k == id {
					s.createdOrder = append(s.createdOrder[:i], s.createdOrder[i+1:]...)
					break
				}
			}
			s.log = append(s.log, "delete "+id)
			s.mu.Unlock()
			w.WriteHeader(204)
			return
		}
		send(w, 404, pyjson.KV("detail", "Not Found"))
	default:
		w.WriteHeader(501)
	}
}

func (s *services) get(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	q, _ := parseQS(r.URL.RawQuery)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case p == "/calls":
		send(w, 200, s.calls)
	case p == "/google/calls":
		send(w, 200, s.googleCalls)
	case p == "/google/userinfo":
		code := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer at|")
		if !strings.HasPrefix(code, "ok:") {
			send(w, 401, pyjson.KV("error", "invalid_token"))
			return
		}
		parts := strings.SplitN(code, ":", 4)
		for len(parts) < 4 {
			parts = append(parts, "")
		}
		send(w, 200, pyjson.KV("id", "1", "email", parts[2], "verified_email", parts[1] == "1", "name", parts[3]))
	case p == "/test/log":
		send(w, 200, s.log)
	case strings.HasPrefix(p, "/tfc/api/v2/"):
		s.tfc(w, r, strings.TrimPrefix(p, "/tfc/api/v2"), q)
	case strings.HasPrefix(p, "/tfc/state/"):
		if r.Header.Get("Authorization") != "Bearer good-key" {
			send(w, 401, pyjson.KV())
			return
		}
		state, ok := tfcState[strings.TrimPrefix(p, "/tfc/state/")]
		if !ok {
			state = "{}"
		}
		send(w, 200, rawBody(state))
	case p == "/api/v1/locks": // 첫 항목이 boom 이면 실패
		status := 200
		if len(s.locked) > 0 && getStr(s.locked[0], "workspace_id") == "boom" {
			status = 500
		}
		send(w, status, s.locked)
	case p == "/test/github-calls":
		send(w, 200, s.gh)
	case strings.HasPrefix(p, "/github/repos/") && strings.HasSuffix(p, "/files"): // PR 바뀐 파일: 둘째 쪽에 infra/late.tf
		s.gh = append(s.gh, pyjson.KV("pr_files", p, "page", first(q, "page", ""), "auth", headerOrNil(r, "Authorization")))
		var files []any
		switch first(q, "page", "1") {
		case "1":
			for i := range 100 {
				files = append(files, pyjson.KV("filename", fmt.Sprintf("docs/f%d.md", i)))
			}
		case "2":
			files = []any{pyjson.KV("filename", "infra/late.tf")}
		default:
			files = []any{}
		}
		send(w, 200, files)
	case strings.HasPrefix(p, "/github/users/"): // user- 로 시작하면 개인 계정, boom 이면 실패
		name := strings.Split(p, "/")[3]
		s.gh = append(s.gh, pyjson.KV("user", name))
		if name == "boom" {
			send(w, 500, pyjson.KV("message", "boom"))
			return
		}
		kind := "Organization"
		if strings.HasPrefix(name, "user-") {
			kind = "User"
		}
		send(w, 200, pyjson.KV("login", name, "type", kind))
	case p == "/test/rename-calls":
		send(w, 200, s.renameCalls)
	case p == "/test/state-calls":
		send(w, 200, s.stateCalls)
	case p == "/api/v1/admin/teams":
		send(w, 200, teams)
	case strings.HasPrefix(p, "/api/v1/admin/teams/"):
		team := strings.TrimPrefix(p, "/api/v1/admin/teams/")
		if team == "team-boom" {
			send(w, 500, pyjson.KV("detail", "boom"))
			return
		}
		status := 404
		for _, t := range teams {
			if getStr(t, "id") == team {
				status = 200
			}
		}
		send(w, status, pyjson.KV())
	case p == "/api/v1/admin/users":
		send(w, 200, users)
	case p == "/api/v1/workspaces":
		send(w, 307, nil, "Location", "/api/v1/workspaces/?"+r.URL.RawQuery)
	case p == "/api/v1/workspaces/":
		project, name := first(q, "project_id", ""), first(q, "name", "")
		found := []any{}
		for _, id := range s.createdOrder {
			ws := s.created[id]
			if getStr(ws, "project_id") == project && getStr(ws, "name") == name {
				found = append(found, ws)
			}
		}
		// 진짜 workspace 서비스의 WorkspaceListResponse 모양 (배열이 아니다)
		send(w, 200, pyjson.KV("workspaces", found, "total", len(found), "status_counts", pyjson.KV()))
	case strings.HasPrefix(p, "/api/v1/workspaces/"):
		id := strings.TrimPrefix(p, "/api/v1/workspaces/")
		if strings.HasPrefix(id, "missing-") {
			send(w, 404, pyjson.KV("detail", "Workspace not found"))
			return
		}
		org, name := "parity-org", id
		if n, ok := s.names[id]; ok {
			org, name = n[0], n[1]
		}
		send(w, 200, pyjson.KV("id", id, "name", name, "organization_name", org))
	case p == "/api/v1/projects/":
		name := first(q, "name", "")
		projects := []any{}
		if name == "Parity Project" {
			projects = []any{pyjson.KV("id", "proj-x", "name", name)}
		}
		send(w, 200, pyjson.KV("projects", projects))
	case strings.HasPrefix(p, "/api/v1/projects/"):
		project := strings.TrimPrefix(p, "/api/v1/projects/")
		if strings.HasPrefix(project, "missing-") {
			send(w, 404, pyjson.KV("detail", "Project not found"))
			return
		}
		send(w, 200, pyjson.KV("id", project, "organization_id", "org-1"))
	default:
		send(w, 404, pyjson.KV("detail", "Not Found"))
	}
}

func headerOrNil(r *http.Request, key string) any {
	if v, ok := r.Header[http.CanonicalHeaderKey(key)]; ok && len(v) > 0 {
		return v[0]
	}
	return nil
}

func (s *services) tfc(w http.ResponseWriter, r *http.Request, path string, q map[string][]string) {
	if r.Header.Get("Authorization") != "Bearer good-key" {
		send(w, 401, pyjson.KV("errors", []any{pyjson.KV("status", "401", "title", "unauthorized")}))
		return
	}
	page, _ := strconv.Atoi(first(q, "page[number]", "1"))
	size, _ := strconv.Atoi(first(q, "page[size]", "20"))
	switch {
	case path == "/organizations":
		send(w, 200, pyjson.KV("data", []any{pyjson.KV("id", "parity-org", "attributes", pyjson.KV("name", "parity-org", "email", "o@example.com"))}))
	case path == "/organizations/parity-org/projects":
		s.projectsCalls++
		if s.projectsCalls%2 == 1 { // 홀수 번째마다 429 (Retry-After 를 지켜 다시 받는다)
			send(w, 429, pyjson.KV("errors", []any{}), "Retry-After", "0.1")
			return
		}
		send(w, 200, load(`{"data": [{"id": "prj-1", "attributes": {"name": "Parity Project", "description": "설명", "workspace-count": 2}}, {"id": "prj-2", "attributes": {"name": "Other"}, "relationships": {"workspaces": {"data": [{"id": "tws-c"}]}}}]}`))
	case path == "/organizations/parity-org/workspaces":
		ws := tfcWorkspaces
		if f, ok := q["filter[project][id]"]; ok && len(f) == 1 && f[0] == "prj-2" {
			ws = nil
			for _, w := range tfcWorkspaces {
				if getStr(w, "id") == "tws-c" {
					ws = append(ws, w)
				}
			}
		}
		lo, hi := (page-1)*size, page*size
		chunk := []any{}
		for i := range ws {
			if i >= lo && i < hi {
				chunk = append(chunk, ws[i])
			}
		}
		total := max(1, (len(ws)+size-1)/size)
		send(w, 200, pyjson.KV("data", chunk, "meta", pyjson.KV("pagination", pyjson.KV("current-page", page, "total-pages", total))))
	case strings.HasPrefix(path, "/workspaces/"):
		parts := strings.Split(path, "/")
		id := parts[2]
		var found any
		for _, w := range tfcWorkspaces {
			if getStr(w, "id") == id {
				found = w
			}
		}
		switch {
		case found == nil:
			send(w, 404, pyjson.KV("errors", []any{pyjson.KV("status", "404", "title", "not found")}))
		case len(parts) == 3:
			send(w, 200, pyjson.KV("data", found))
		case parts[3] == "current-state-version":
			state, ok := tfcState[id]
			if !ok {
				send(w, 404, pyjson.KV("errors", []any{}))
				return
			}
			serial, _ := get(load(state), "serial")
			send(w, 200, pyjson.KV("data", pyjson.KV("id", "sv-"+id, "attributes", pyjson.KV("serial", serial, "created-at", "2026-10-01T00:00:00Z",
				"hosted-state-download-url", "http://"+r.Host+"/tfc/state/"+id, "size", len(state)))))
		case parts[3] == "vars":
			vars, ok := get(tfcVars, id)
			if !ok {
				vars = []any{}
			}
			send(w, 200, pyjson.KV("data", vars))
		case parts[3] == "runs":
			send(w, 200, pyjson.KV("data", []any{pyjson.KV("id", "run-1", "attributes", pyjson.KV("status", "applied")),
				pyjson.KV("id", "run-2", "attributes", pyjson.KV("status", "errored"))}))
		default:
			send(w, 404, pyjson.KV())
		}
	default:
		send(w, 404, pyjson.KV("errors", []any{}))
	}
}

func (s *services) post(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	raw := readBody(r)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case p == "/internal/users/batch":
		ids := map[string]bool{}
		if list, ok := get(body(raw), "user_ids"); ok {
			for _, id := range asList(list) {
				if s, ok := id.(string); ok {
					ids[s] = true
				}
			}
		}
		out := []any{}
		for _, u := range users {
			if name := getStr(u, "username"); ids[name] {
				out = append(out, merge(pyjson.KV("id", name), u))
			}
		}
		send(w, 200, out)
	case p == "/internal/policy/validate":
		rego := getStr(body(raw), "rego")
		switch {
		case strings.Contains(rego, "explode"):
			send(w, 500, pyjson.KV("detail", "boom"))
		case strings.Contains(rego, "invalid"):
			send(w, 200, pyjson.KV("valid", false, "error", "rego_parse_error: unexpected token"))
		default:
			send(w, 200, pyjson.KV("valid", true))
		}
	case strings.HasPrefix(p, "/github/app/installations/") && strings.HasSuffix(p, "/access_tokens"):
		s.gh = append(s.gh, pyjson.KV("installation_token", strings.Split(p, "/")[4]))
		send(w, 201, pyjson.KV("token", "inst-token", "expires_at", "2099-01-01T00:00:00Z"))
	case strings.HasPrefix(p, "/github/app-manifests/") && strings.HasSuffix(p, "/conversions"):
		// bad… 는 422, slow… 는 1초 뒤 (동시 콜백 시험). App id 는 code 로 정해진다
		code := strings.Split(p, "/")[3]
		s.gh = append(s.gh, pyjson.KV("conversions", code, "auth", headerOrNil(r, "Authorization")))
		if strings.HasPrefix(code, "bad") {
			send(w, 422, pyjson.KV("message", "Validation Failed"))
			return
		}
		if strings.HasPrefix(code, "slow") {
			s.mu.Unlock()
			time.Sleep(time.Second)
			s.mu.Lock()
		}
		sum := sha1.Sum([]byte(code))
		appID, _ := strconv.ParseInt(hex.EncodeToString(sum[:])[:7], 16, 64)
		send(w, 201, pyjson.KV("id", appID, "slug", "osi-app-"+code, "name", "osi-app-"+code, "client_id", "cid-"+code,
			"client_secret", "cs-"+code, "webhook_secret", "wh-"+code,
			"pem", "-----BEGIN RSA PRIVATE KEY-----\nfake-"+code+"\n-----END RSA PRIVATE KEY-----\n"))
	case strings.HasPrefix(p, "/api/v1/locks/") && strings.HasSuffix(p, "/lock"): // 워크스페이스 id 에 busy 가 있으면 409
		ws, b := strings.Split(p, "/")[4], body(raw)
		s.renameCalls = append(s.renameCalls, merge(pyjson.KV("lock", ws), b))
		if strings.Contains(ws, "busy") {
			send(w, 409, pyjson.KV("detail", pyjson.KV("message", "locked", "run_id", "run_other")))
			return
		}
		send(w, 200, merge(pyjson.KV("workspace_id", ws), b))
	case p == "/api/v1/state/rename-organization": // 새 이름에 fail 이 있으면 500
		b := body(raw)
		s.renameCalls = append(s.renameCalls, pyjson.KV("rename_org", b))
		if v, _ := get(b, "new_org_name"); strings.Contains(pyStr(v), "fail") {
			send(w, 500, rawBody("S3 copy failed"))
			return
		}
		list, _ := get(b, "workspaces")
		send(w, 200, pyjson.KV("moved", len(asList(list))))
	case p == "/test/locks":
		list, _ := body(raw).([]any)
		if list == nil {
			list = []any{}
		}
		s.locked = list
		send(w, 200, pyjson.KV())
	case p == "/api/v1/state/rename":
		b := body(raw)
		s.stateCalls = append(s.stateCalls, pyjson.KV("rename", b))
		status := 200
		if v, _ := get(b, "new_workspace_name"); strings.Contains(pyStr(v), "fail") {
			status = 500
		}
		send(w, status, pyjson.KV())
	case strings.HasPrefix(p, "/api/v1/state/") && strings.HasSuffix(p, "/invalidate"):
		s.stateCalls = append(s.stateCalls, pyjson.KV("invalidate", strings.Split(p, "/")[4]))
		send(w, 200, pyjson.KV())
	case p == "/internal/service-token":
		b := body(raw)
		s.calls = append(s.calls, b)
		if strings.Contains(getStr(b, "issuer_url"), "fail") {
			send(w, 500, pyjson.KV("detail", "boom"))
			return
		}
		send(w, 200, pyjson.KV("token", "parity-web-identity-token"))
	case p == "/google/token":
		form, order := parseQS(string(raw))
		call := pyjson.KV("content_type", headerOrNil(r, "Content-Type"))
		for _, k := range order {
			call = append(call, pyjson.Field{Key: k, Value: form[k][0]})
		}
		s.googleCalls = append(s.googleCalls, call)
		switch code := first(form, "code", ""); code {
		case "bad":
			send(w, 400, pyjson.KV("error", "invalid_grant"))
		case "noat":
			send(w, 200, pyjson.KV("token_type", "Bearer"))
		default:
			send(w, 200, pyjson.KV("access_token", "at|"+code, "token_type", "Bearer"))
		}
	case p == "/test/workspaces":
		b := body(raw)
		s.names[getStr(b, "id")] = [2]string{getStr(b, "org"), getStr(b, "name")}
		send(w, 200, pyjson.KV())
	case p == "/api/v1/workspaces":
		send(w, 307, nil, "Location", "/api/v1/workspaces/")
	case p == "/api/v1/workspaces/":
		b := body(raw)
		pv, _ := get(b, "project_id")
		nv, _ := get(b, "name")
		id := "pws-" + pyStr(pv) + "-" + pyStr(nv)
		if _, ok := s.created[id]; !ok {
			s.createdOrder = append(s.createdOrder, id)
		}
		s.created[id] = merge(pyjson.KV("id", id), b)
		repo, dir := "", ""
		if v, ok := get(b, "vcs_repo_url"); ok {
			repo = pyStr(v)
		}
		if v, ok := get(b, "working_directory"); ok {
			dir = pyStr(v)
		}
		s.log = append(s.log, fmt.Sprintf("create %s %s %s", id, repo, dir))
		send(w, 201, s.created[id])
	case strings.HasSuffix(p, "/variables"):
		id, b := strings.Split(p, "/")[4], body(raw)
		key, _ := get(b, "key")
		seen := s.variables[id]
		if seen == nil {
			seen = map[string]bool{}
			s.variables[id] = seen
		}
		if seen[pyStr(key)] {
			send(w, 409, pyjson.KV("detail", "exists"))
			return
		}
		seen[pyStr(key)] = true
		value, _ := get(b, "value")
		sensitive, _ := get(b, "sensitive")
		s.log = append(s.log, fmt.Sprintf("var %s %s=%s sensitive=%s", id, pyStr(key), pyStr(value), pyStr(sensitive)))
		send(w, 201, pyjson.KV())
	default:
		send(w, 404, pyjson.KV("detail", "Not Found"))
	}
}

func asList(v any) []any {
	l, _ := v.([]any)
	return l
}

// ── 가짜 백엔드 (Python fake_backend.py) ──

var (
	backendLogged = []string{"authorization", "content-type", "x-subject-user", "x-subject-roles", "x-subject-teams", "x-subject-admin-teams"}
	// 비교에서 뺄 헤더: 판마다 다를 수 있는 전송 정보
	backendSkip = map[string]bool{"host": true, "content-length": true, "user-agent": true, "accept-encoding": true, "connection": true, "accept": true}
)

type backendState struct {
	mu         sync.Mutex
	tokens     map[string]any
	decision   any
	authzCalls []any
	webhooks   []any
	counts     map[string]int
	failed     map[string]bool
	programs   map[string]any
	requests   []any
}

func newBackend() http.Handler {
	return &backendState{tokens: map[string]any{}, counts: map[string]int{}, failed: map[string]bool{}, programs: map[string]any{},
		decision:   load(`{"allow": true, "reason": "granted", "effective_permissions": ["read", "plan", "apply", "admin"]}`),
		authzCalls: []any{}, webhooks: []any{}, requests: []any{}}
}

// bsend 는 fake_backend 의 _send 다: json.dumps(body, ensure_ascii=False), 204·304 에는 본문·Content-Type 이 없다.
func bsend(w http.ResponseWriter, status int, body any, ctype string, headers [][2]string) {
	var data string
	if raw, ok := body.(rawBody); ok {
		data = string(raw)
	} else {
		data, _ = pyjson.DumpsUnicode(body)
	}
	if status != 204 && status != 304 {
		w.Header().Set("Content-Type", ctype)
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	}
	for _, h := range headers {
		w.Header().Add(h[0], h[1])
	}
	w.WriteHeader(status)
	if status != 204 && status != 304 {
		io.WriteString(w, data)
	}
}

func dropConn(w http.ResponseWriter) {
	if hj, ok := w.(http.Hijacker); ok {
		if conn, _, err := hj.Hijack(); err == nil {
			conn.Close()
		}
	}
}

func (b *backendState) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p, raw := r.URL.Path, readBody(r)
	js := func() any { v, _ := pyjson.Loads(raw); return v }
	if id := r.Header.Get("X-Echo-Id"); id != "" {
		b.mu.Lock()
		b.counts[id]++
		b.mu.Unlock()
	}
	ok := func(v any) { bsend(w, 200, v, "application/json", nil) }
	b.mu.Lock()
	switch {
	case r.Method == "POST" && p == "/test/tokens":
		for _, f := range asObject(js()) {
			b.tokens[f.Key] = f.Value
		}
		b.mu.Unlock()
		ok(pyjson.KV())
		return
	case r.Method == "POST" && p == "/test/authz":
		b.decision = js()
		b.mu.Unlock()
		ok(pyjson.KV())
		return
	case r.Method == "POST" && p == "/test/reset":
		b.authzCalls, b.webhooks, b.requests = []any{}, []any{}, []any{}
		b.counts, b.failed, b.programs = map[string]int{}, map[string]bool{}, map[string]any{}
		b.mu.Unlock()
		ok(pyjson.KV())
		return
	case r.Method == "POST" && p == "/test/program":
		prog := js()
		b.programs[getStr(prog, "method")+" "+getStr(prog, "path")] = prog
		b.mu.Unlock()
		ok(pyjson.KV())
		return
	case p == "/test/requests":
		defer b.mu.Unlock()
		ok(b.requests)
		return
	case p == "/test/authz-calls":
		defer b.mu.Unlock()
		ok(b.authzCalls)
		return
	case p == "/test/webhooks":
		defer b.mu.Unlock()
		ok(b.webhooks)
		return
	case strings.HasPrefix(p, "/test/count/"):
		n := b.counts[strings.TrimPrefix(p, "/test/count/")]
		b.mu.Unlock()
		ok(pyjson.KV("count", n))
		return
	case p == "/health":
		b.mu.Unlock()
		ok(pyjson.KV("status", "ok"))
		return
	}
	if !strings.HasPrefix(p, "/internal/") {
		headers := pyjson.Object{}
		for _, k := range backendLogged {
			if v := headerOrNil(r, k); v != nil {
				headers = append(headers, pyjson.Field{Key: k, Value: v})
			}
		}
		b.requests = append(b.requests, pyjson.KV("method", r.Method, "path", p, "query", r.URL.RawQuery,
			"body", strings.ToValidUTF8(string(raw), "�"), "headers", headers))
	}
	prog, programmed := b.programs[r.Method+" "+p]
	b.mu.Unlock()
	if programmed {
		switch getStr(prog, "mode") {
		case "drop":
			dropConn(w)
			return
		case "sleep":
			time.Sleep(12 * time.Second)
		}
		status := 200
		if v, ok := get(prog, "status"); ok {
			if n, err := strconv.Atoi(pyStr(v)); err == nil {
				status = n
			}
		}
		var out any = rawBody("")
		if v, ok := get(prog, "raw"); ok {
			out = rawBody(pyStr(v))
		} else {
			v, _ := get(prog, "json")
			s, _ := pyjson.DumpsUnicode(v)
			out = rawBody(s)
		}
		ctype := "application/json"
		if v := getStr(prog, "content_type"); v != "" {
			ctype = v
		}
		bsend(w, status, out, ctype, nil)
		return
	}
	switch {
	case p == "/internal/token/verify":
		b.mu.Lock()
		subject, found := b.tokens[getStr(js(), "token_hash")]
		b.mu.Unlock()
		if !found {
			bsend(w, 401, pyjson.KV("detail", "유효하지 않은 API 토큰입니다"), "application/json", nil)
			return
		}
		if e, has := get(subject, "error"); has {
			bsend(w, 401, pyjson.KV("detail", e), "application/json", nil)
			return
		}
		ok(subject)
		return
	case p == "/internal/authorize":
		b.mu.Lock()
		b.authzCalls = append(b.authzCalls, js())
		d := b.decision
		b.mu.Unlock()
		switch status, _ := get(d, "status"); pyStr(status) {
		case "500":
			bsend(w, 500, pyjson.KV("detail", "boom"), "application/json", nil)
			return
		case "down":
			dropConn(w)
			return
		}
		ok(d)
		return
	case p == "/internal/webhooks/github":
		b.mu.Lock()
		b.webhooks = append(b.webhooks, js())
		b.mu.Unlock()
		bsend(w, 202, pyjson.KV("accepted", true), "application/json", nil)
		return
	case strings.HasSuffix(p, "/logs/stream"):
		if strings.Contains(p, "/missing-") {
			bsend(w, 404, pyjson.KV("detail", "Run not found"), "application/json", nil)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(200)
		flusher, _ := w.(http.Flusher)
		for i := range 3 {
			fmt.Fprintf(w, "data: line %d\n\n", i)
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(50 * time.Millisecond)
		}
		return
	}
	if fail := r.Header.Get("X-Echo-Fail"); fail != "" {
		b.mu.Lock()
		firstTry := !b.failed[fail]
		b.failed[fail] = true
		b.mu.Unlock()
		if firstTry {
			bsend(w, 503, pyjson.KV("detail", "first try fails"), "application/json", nil)
			return
		}
	}
	status := 200
	if v := r.Header.Get("X-Echo-Status"); v != "" {
		status, _ = strconv.Atoi(v)
	}
	var headers [][2]string
	cookies, _ := strconv.Atoi(r.Header.Get("X-Echo-Cookies"))
	for i := range cookies {
		headers = append(headers, [2]string{"Set-Cookie", fmt.Sprintf("c%d=v%d; Path=/; HttpOnly", i, i)})
	}
	headers = append(headers, [2]string{"X-Backend", "echo"})
	var echoBody any
	if len(raw) > 0 {
		if v, err := pyjson.Loads(raw); err == nil {
			echoBody = v
		} else {
			echoBody = strings.ToValidUTF8(string(raw), "�")
		}
	}
	// Python 은 sorted(headers.items()) 의 소문자 키 (같은 이름은 마지막 값)
	keys := make([]string, 0, len(r.Header))
	for k := range r.Header {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	echoHeaders := pyjson.Object{}
	for _, k := range keys {
		lk := strings.ToLower(k)
		if backendSkip[lk] {
			continue
		}
		vals := r.Header[k]
		echoHeaders = append(echoHeaders, pyjson.Field{Key: lk, Value: vals[len(vals)-1]})
	}
	bsend(w, status, pyjson.KV("method", r.Method, "path", p, "query", r.URL.RawQuery, "headers", echoHeaders, "body", echoBody),
		"application/json", headers)
}

func asObject(v any) pyjson.Object {
	o, _ := v.(pyjson.Object)
	return o
}
