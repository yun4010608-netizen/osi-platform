//go:build integration

package itest

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/redis/go-redis/v9"

	"osi/internal/fernet"
	"osi/internal/pyjson"
)

// workspace 서비스 시험(parity/test_workspace.py 를 옮긴 것)의 도움 함수. 다른 영역과 겹치지 않게 이름은 ws 로 시작한다.
// 기대값은 Python 판이 낸 값을 구조로 남긴 것이다. parity 가 repr 문자열에 한 치환은 여기서 키·값 문자열 모두에 한다 (wsSubAll·wsNormAll).

var (
	wsErrTime = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{1,6})?\+00:00`) // _view 의 TIME
	wsHex32   = regexp.MustCompile(`\b[0-9a-f]{32}\b`)
	wsPolID   = regexp.MustCompile(`\bpol_[0-9a-f]{12}\b`)
	wsTime    = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?`) // _norm 의 시각
	wsUUID    = regexp.MustCompile(`\b[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\b`)
	wsRunID   = regexp.MustCompile(`\brun_[0-9a-f]{12}\b`)
)

// 주체 헤더 (gateway 가 넣는 X-Subject-*). 없으면 내부 호출이다.
var (
	wsAdmin       = map[string]string{"X-Subject-User": "alice", "X-Subject-Roles": "administrator"}
	wsTeamAAdmin  = map[string]string{"X-Subject-User": "bob", "X-Subject-Roles": "operator", "X-Subject-Teams": "team-a", "X-Subject-Admin-Teams": "team-a"}
	wsTeamCAdmin  = map[string]string{"X-Subject-User": "carol", "X-Subject-Roles": "operator", "X-Subject-Admin-Teams": "team-c"}
	wsOwner       = map[string]string{"X-Subject-User": "owner-u", "X-Subject-Roles": "viewer"}
	wsStranger    = map[string]string{"X-Subject-User": "eve", "X-Subject-Roles": "viewer"}
	wsTeamAMember = map[string]string{"X-Subject-User": "bob", "X-Subject-Roles": "viewer", "X-Subject-Teams": "team-a"}
	wsNoTeam      = map[string]string{"X-Subject-User": "zed", "X-Subject-Roles": "viewer"}
	wsAlice       = map[string]string{"X-Subject-User": "alice", "X-Subject-Roles": "operator"}
	wsBob         = map[string]string{"X-Subject-User": "bob", "X-Subject-Roles": "operator"}
)

// wsFernetKey 는 서비스의 WS_ENCRYPTION_KEY 다 (itest/run.sh).
const wsFernetKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

// wsTuple 은 Python 튜플이다 (repr 이 괄호). 기대값에서는 목록이다.
type wsTuple []any

// wsO 는 키 순서를 지키는 JSON 객체다 (Python dict 리터럴과 같은 순서로 보낸다).
var wsO = pyjson.KV

// wsWith 는 {**base, k: v, …} 다: 있는 키는 자리를 지키고 값만, 없는 키는 뒤에.
func wsWith(base pyjson.Object, pairs ...any) pyjson.Object {
	out := append(pyjson.Object{}, base...)
	for i := 0; i+1 < len(pairs); i += 2 {
		k, found := pairs[i].(string), false
		for j := range out {
			if out[j].Key == k {
				out[j].Value, found = pairs[i+1], true
				break
			}
		}
		if !found {
			out = append(out, pyjson.Field{Key: k, Value: pairs[i+1]})
		}
	}
	return out
}

// wsField 는 객체의 값이다 (객체가 아니거나 키가 없으면 nil).
func wsField(v any, key string) any {
	o, _ := v.(pyjson.Object)
	for _, f := range o {
		if f.Key == key {
			return f.Value
		}
	}
	return nil
}

// wsHas 는 객체에 키가 있는지다.
func wsHas(v any, key string) bool {
	o, _ := v.(pyjson.Object)
	return hasKey(o, key)
}

// wsPut 은 있는 키의 값을 그 자리에서 바꾼다.
func wsPut(v any, key string, val any) {
	o, _ := v.(pyjson.Object)
	for i := range o {
		if o[i].Key == key {
			o[i].Value = val
			return
		}
	}
}

// wsKeys 는 객체의 키 순서다.
func wsKeys(v any) []string {
	o, _ := v.(pyjson.Object)
	out := []string{}
	for _, f := range o {
		out = append(out, f.Key)
	}
	return out
}

// wsNum 은 JSON 수다 (Int·float64·int·int64, 수가 아니면 -1).
func wsNum(v any) float64 {
	switch x := v.(type) {
	case pyjson.Int:
		f, _ := strconv.ParseFloat(string(x), 64)
		return f
	case float64:
		return x
	case int:
		return float64(x)
	case int64:
		return float64(x)
	}
	return -1
}

// wsSetup 은 Go workspace 주소와 MySQL 이다. 기본 조직(정렬 없는 LIMIT 1 = 가장 작은 id)을 고정한다 (parity 의 _default_org, CI 128).
func wsSetup(t *testing.T) (string, *sql.DB) {
	t.Helper()
	ws, db := base(t, "workspace"), mysqlDB(t)
	wsExec(t, db, "INSERT IGNORE INTO organizations (id, name, slug, max_concurrent_runs, container_cpu_limit, container_memory_limit_mb,"+
		" container_cpu_request, container_memory_request_mb, execution_timeout_seconds, created_at)"+
		" VALUES ('0-parity-default', 'Parity Default', 'parity-default', 10, 2, 4096, 1, 512, 7200, '2026-12-01 00:00:00')")
	return ws, db
}

// ── 요청 ──

// wsJSON 은 httpx 의 json= 요청이다 (nil 이면 본문 없음, httpx 의 json=None 과 같다).
func wsJSON(method, path string, headers map[string]string, body any) request {
	if body == nil {
		return request{Method: method, Path: path, Headers: headers}
	}
	return request{Method: method, Path: path, JSON: body, HasJSON: true, Headers: headers}
}

// wsReq 는 본문 없는 요청이다.
func wsReq(method, path string, headers map[string]string) request {
	return request{Method: method, Path: path, Headers: headers}
}

// wsContent 는 본문을 그대로 보내는 JSON 요청이다 (깨진 JSON).
func wsContent(method, path, content string, headers map[string]string) request {
	h := map[string]string{"Content-Type": "application/json"}
	for k, v := range headers {
		h[k] = v
	}
	return request{Method: method, Path: path, Content: content, Headers: h}
}

// ── 정규화 (parity 의 _view·_norm) ──

// wsView 는 _view 다: (상태, 본문, Location, Allow 헤더 유무). 오류 봉투의 시각·만든 요청 id 는 자리표시, 깨진 JSON 의 위치는 <pos>,
// 값이 None 인 오류 칸은 뺀다. Location 의 서비스 주소는 <base>.
func wsView(r response, baseURL string) []any {
	var body any = r.Ordered
	if len(r.Body) == 0 {
		body = ""
	}
	if e, ok := wsField(body, "error").(pyjson.Object); ok {
		body = wsWith(body.(pyjson.Object), "error", wsErrorView(e))
	}
	_, allow := r.Header["Allow"]
	return []any{r.Status, body, strings.ReplaceAll(r.Header.Get("Location"), baseURL, "<base>"), allow}
}

func wsErrorView(e pyjson.Object) pyjson.Object {
	err := append(pyjson.Object{}, e...)
	if s, ok := wsField(err, "timestamp").(string); ok {
		err = wsWith(err, "timestamp", wsErrTime.ReplaceAllString(s, "<time>"))
	}
	if s, ok := wsField(err, "request_id").(string); ok {
		err = wsWith(err, "request_id", wsHex32.ReplaceAllString(s, "<hex>"))
	}
	details := []any{}
	list, _ := wsField(err, "details").([]any)
	for _, d := range list {
		if wsField(d, "type") == "json_invalid" {
			d = wsWith(d.(pyjson.Object), "loc", []any{"body", "<pos>"})
		}
		details = append(details, d)
	}
	var dv any = details
	if len(details) == 0 { // [...] or err.get("details")
		dv = wsField(err, "details")
	}
	err = wsWith(err, "details", dv)
	out := pyjson.Object{}
	for _, f := range err {
		if f.Value != nil {
			out = append(out, f)
		}
	}
	return out
}

// wsCall 은 _call 이다: 요청 하나의 _view 를 _norm 한 것.
func wsCall(t *testing.T, baseURL string, rq request, tag string) []any {
	t.Helper()
	return wsNorm(wsView(do(t, baseURL, rq), baseURL), tag).([]any)
}

// wsNormStr 은 _norm 이 문자열에 하는 일이다: 정책 id·시각·이름표를 자리표시로.
func wsNormStr(s, tag string) string {
	s = wsPolID.ReplaceAllString(s, "<pol>")
	s = wsTime.ReplaceAllString(s, "<time>")
	if tag != "" {
		s = strings.ReplaceAll(s, tag, "<tag>")
	}
	return s
}

// wsNorm 은 _norm 이다: 값의 문자열만 바꾼다 (키는 그대로).
func wsNorm(v any, tag string) any {
	return wsMapStr(v, false, func(s string) string { return wsNormStr(s, tag) })
}

// wsNormAll 은 repr 문자열에 _norm 을 한 것이다: 키도 바꾼다.
func wsNormAll(v any, tag string) any {
	return wsMapStr(v, true, func(s string) string { return wsNormStr(s, tag) })
}

// wsSubAll 은 repr 문자열에 re.sub 한 것이다: 키와 값의 문자열 모두.
func wsSubAll(v any, re *regexp.Regexp, repl string) any {
	return wsMapStr(v, true, func(s string) string { return re.ReplaceAllString(s, repl) })
}

// wsKeyTag 는 기대값용으로 키의 이름표를 자리표시로 바꾼다 (parity 의 _tag_keys).
func wsKeyTag(v any, tag string) any {
	return wsMapKeys(v, func(s string) string { return strings.ReplaceAll(s, tag, "<tag>") })
}

func wsMapStr(v any, keys bool, f func(string) string) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := make(pyjson.Object, 0, len(x))
		for _, fld := range x {
			k := fld.Key
			if keys {
				k = f(k)
			}
			out = append(out, pyjson.Field{Key: k, Value: wsMapStr(fld.Value, keys, f)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = wsMapStr(e, keys, f)
		}
		return out
	case wsTuple:
		out := make(wsTuple, len(x))
		for i, e := range x {
			out[i] = wsMapStr(e, keys, f)
		}
		return out
	case string:
		return f(x)
	}
	return v
}

func wsMapKeys(v any, f func(string) string) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := make(pyjson.Object, 0, len(x))
		for _, fld := range x {
			out = append(out, pyjson.Field{Key: f(fld.Key), Value: wsMapKeys(fld.Value, f)})
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = wsMapKeys(e, f)
		}
		return out
	case wsTuple:
		out := make(wsTuple, len(x))
		for i, e := range x {
			out[i] = wsMapKeys(e, f)
		}
		return out
	}
	return v
}

// wsSortBy 는 sorted(items, key=…) 다 (안정 정렬, 문자열 비교는 코드 포인트 순서).
func wsSortBy(items []any, key func(any) string) []any {
	type kv struct {
		k string
		v any
	}
	tmp := make([]kv, len(items))
	for i, it := range items {
		tmp[i] = kv{key(it), it}
	}
	sort.SliceStable(tmp, func(i, j int) bool { return tmp[i].k < tmp[j].k })
	out := make([]any, len(tmp))
	for i, x := range tmp {
		out[i] = x.v
	}
	return out
}

// wsRepr 는 Python repr 이다 (parity 가 repr 로 정렬한 목록의 순서를 같게 둔다).
func wsRepr(v any) string {
	var b strings.Builder
	wsReprTo(&b, v)
	return b.String()
}

func wsReprTo(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("None")
	case bool:
		if x {
			b.WriteString("True")
		} else {
			b.WriteString("False")
		}
	case string:
		wsReprStr(b, x)
	case pyjson.Int:
		b.WriteString(string(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		b.WriteString(pyjson.Float(x))
	case pyjson.Object:
		b.WriteByte('{')
		for i, f := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			wsReprStr(b, f.Key)
			b.WriteString(": ")
			wsReprTo(b, f.Value)
		}
		b.WriteByte('}')
	case []any:
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			wsReprTo(b, e)
		}
		b.WriteByte(']')
	case wsTuple:
		b.WriteByte('(')
		for i, e := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			wsReprTo(b, e)
		}
		if len(x) == 1 {
			b.WriteByte(',')
		}
		b.WriteByte(')')
	default:
		fmt.Fprint(b, x)
	}
}

// wsReprStr 는 Python str 의 repr 이다: ' 만 있으면 " 로 감싸고, 제어 문자는 \x··, 출력할 수 없는 글자는 \x·\u·\U.
func wsReprStr(b *strings.Builder, s string) {
	q := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		q = '"'
	}
	b.WriteByte(q)
	for _, r := range s {
		switch {
		case r == rune(q) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r < ' ' || r == 0x7f:
			fmt.Fprintf(b, `\x%02x`, r)
		case r < 0x7f || unicode.IsPrint(r):
			b.WriteRune(r)
		case r <= 0xff:
			fmt.Fprintf(b, `\x%02x`, r)
		case r <= 0xffff:
			fmt.Fprintf(b, `\u%04x`, r)
		default:
			fmt.Fprintf(b, `\U%08x`, r)
		}
	}
	b.WriteByte(q)
}

// wsText 는 값을 JSON 글로 쓴다 (한글·<>& 그대로). parity 가 repr 문자열에서 찾던 부분 문자열을 여기서 찾는다.
func wsText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprint(v)
	}
	return b.String()
}

// wsGoldenValue 는 기대값 파일의 값이다 (실행 엔진과 겨루는 칸처럼 golden 으로 바로 비교하지 않는 것).
func wsGoldenValue(t *testing.T, name string) any {
	t.Helper()
	raw, err := os.ReadFile("testdata/golden/" + name + ".json")
	if err != nil {
		t.Fatalf("기대값 %s 가 없다 (PARITY_RECORD 로 Python 판에서 기록한다): %v", name, err)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// ── MySQL ──

func wsExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.Exec(q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

// wsSQL 은 parity 의 _sql 결과처럼 행(튜플)의 목록이다: 문자열 칸은 str, 정수 칸은 int, NULL 은 None.
func wsSQL(t *testing.T, db *sql.DB, q string, args ...any) []any {
	t.Helper()
	rows, err := db.Query(q, args...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		t.Fatal(err)
	}
	out := []any{}
	for rows.Next() {
		vals := make([]any, len(types))
		ptrs := make([]any, len(types))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		row := make(wsTuple, len(vals))
		for i, v := range vals {
			switch x := v.(type) {
			case []byte:
				if strings.Contains(types[i].DatabaseTypeName(), "INT") {
					n, _ := strconv.ParseInt(string(x), 10, 64)
					row[i] = n
				} else {
					row[i] = string(x)
				}
			case uint64:
				row[i] = int64(x)
			default:
				row[i] = x
			}
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// wsSaveRows 는 표의 행을 드라이버 값 그대로 남기고, 돌려주는 함수가 지운 뒤 다시 넣는다 (전역 설정을 시험 전으로 되돌린다).
func wsSaveRows(t *testing.T, db *sql.DB, table, where string) func() {
	t.Helper()
	rows, err := db.Query("SELECT * FROM " + table + " WHERE " + where)
	if err != nil {
		t.Fatal(err)
	}
	cols, _ := rows.Columns()
	var saved [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		saved = append(saved, vals)
	}
	rows.Close()
	return func() {
		wsExec(t, db, "DELETE FROM "+table+" WHERE "+where)
		for _, row := range saved {
			wsExec(t, db, "INSERT INTO "+table+" VALUES (?"+strings.Repeat(", ?", len(row)-1)+")", row...)
		}
	}
}

// wsOrg 는 시험용 조직이다 (parity 가 판마다 넣는 것과 같은 칸).
func wsOrg(t *testing.T, db *sql.DB, id, name, slug string) {
	t.Helper()
	wsExec(t, db, "INSERT INTO organizations (id, name, slug, max_concurrent_runs, container_cpu_limit, container_memory_limit_mb,"+
		" container_cpu_request, container_memory_request_mb, execution_timeout_seconds)"+
		" VALUES (?, ?, ?, 3, '1', 512, '0.5', 256, 3600)", id, name, slug)
}

// wsSeed 는 _seed 다: 조직·프로젝트·워크스페이스·Run·변수·게이트·사용자 권한.
func wsSeed(t *testing.T, db *sql.DB, tag string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, k := range []string{"org", "p", "q", "w", "w2", "r", "r2", "r3", "v1", "v2", "v3", "t1", "t2"} {
		ids[k] = k + "-" + tag
	}
	wsOrg(t, db, ids["org"], "org "+tag, "org-"+tag)
	for _, pid := range []string{ids["p"], ids["q"]} {
		wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", pid, pid, ids["org"])
	}
	for _, wp := range [][2]string{{ids["w"], ids["p"]}, {ids["w2"], ids["q"]}} {
		wsExec(t, db, "INSERT INTO workspaces (id, name, project_id, organization_id, trigger_type, trigger_enabled, file_trigger_enabled,"+
			" file_trigger_patterns, pr_trigger_enabled, auto_apply_mode, include_submodules, approval_required,"+
			" required_approvals, plan_ai_summary_enabled) VALUES (?, ?, ?, ?, 'vcs', 0, 0, '[]', 0, 'disabled', 0, 0, 1, 0)",
			wp[0], wp[0], wp[1], ids["org"])
	}
	// Run: project_id 있음 / 없음(워크스페이스로 푼다) / 워크스페이스도 없음(외래 키를 끄고 넣는다, 이 접속에만)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=0"); err != nil {
		t.Fatal(err)
	}
	for _, r := range [][3]any{{ids["r"], ids["w"], ids["p"]}, {ids["r2"], ids["w"], nil}, {ids["r3"], "gone-" + tag, nil}} {
		if _, err := conn.ExecContext(ctx, "INSERT INTO runs (id, workspace_id, project_id, operation, status, triggered_by, is_speculative,"+
			" queue_position, priority, plan_ai_summary_status, policy_status, created_by)"+
			" VALUES (?, ?, ?, 'plan', 'completed', 'api', 0, 0, 0, 'none', 'none', 'system')", r[0], r[1], r[2]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.ExecContext(ctx, "SET FOREIGN_KEY_CHECKS=1"); err != nil { // 풀에 돌려주기 전에
		t.Fatal(err)
	}
	for _, v := range [][3]string{{ids["v1"], "workspace", ids["w"]}, {ids["v2"], "project", ids["p"]}, {ids["v3"], "organization", ids["org"]}} {
		wsExec(t, db, "INSERT INTO variables (id, `key`, category, scope, scope_id, project_id) VALUES (?, 'K', 'terraform', ?, ?, ?)",
			v[0], v[1], v[2], nil)
	}
	wsExec(t, db, "INSERT INTO project_access (id, project_id, team_id, access_level) VALUES (?, ?, ?, 'read')", uuid4(), ids["p"], ids["t1"])
	wsExec(t, db, "INSERT INTO project_user_permission (id, project_id, username, permission_level) VALUES (?, ?, 'u-plan', 'plan')",
		uuid4(), ids["p"])
	wsExec(t, db, "INSERT INTO workspace_user_permission (id, workspace_id, username, permission_level) VALUES (?, ?, 'u-plan', 'admin')",
		uuid4(), ids["w"])
	wsExec(t, db, "INSERT INTO project_user_permission (id, project_id, username, permission_level) VALUES (?, ?, 'u-odd', 'owner')",
		uuid4(), ids["p"])
	return ids
}

// wsWorkspaceRow 는 _workspace_row 다 (deleted·role·provider 는 nil 이면 NULL).
func wsWorkspaceRow(t *testing.T, db *sql.DB, wid, pid, org string, deleted, role, provider any) {
	t.Helper()
	wsExec(t, db, "INSERT INTO workspaces (id, name, description, vcs_repo_url, vcs_branch, opentofu_version, working_directory, tags, project_id,"+
		" organization_id, oidc_role_arn, vcs_provider_id, trigger_type, trigger_enabled, file_trigger_enabled, file_trigger_patterns,"+
		" pr_trigger_enabled, auto_apply_mode, include_submodules, approval_required, required_approvals, plan_ai_summary_enabled,"+
		" created_at, updated_at, deleted_at) VALUES (?, ?, 'd', 'https://example.com/r.git', 'main', '1.11.5', 'infra', '[\"a\"]',"+
		" ?, ?, ?, ?, 'branch', 1, 0, '[]', 1, 'disabled', 0, 0, 1, 0, '2026-12-01 00:00:00', '2026-12-01 00:00:00', ?)",
		wid, wid, pid, org, role, provider, deleted)
}

// wsInsertRun 은 _insert_run 이다. extra 는 칸·값을 번갈아 (같은 칸이면 값만 바꾼다).
func wsInsertRun(t *testing.T, db *sql.DB, rid, wid, status, created, createdBy string, extra ...any) {
	t.Helper()
	cols := wsWith(wsO("id", rid, "workspace_id", wid, "operation", "plan", "status", status, "triggered_by", "api", "is_speculative", 0,
		"queue_position", 0, "priority", 0, "plan_ai_summary_status", "none", "policy_status", "none", "created_by", createdBy,
		"created_at", created), extra...)
	names, args := []string{}, []any{}
	for _, f := range cols {
		names, args = append(names, f.Key), append(args, f.Value)
	}
	wsExec(t, db, "INSERT INTO runs ("+strings.Join(names, ", ")+") VALUES (?"+strings.Repeat(", ?", len(args)-1)+")", args...)
}

// wsControlSeed 는 _control_seed 다: 역할 ARN 이 있는 프로젝트의 W, 역할 ARN 이 없는 WN.
func wsControlSeed(t *testing.T, db *sql.DB, tag string, approvalRequired, required int) map[string]string {
	t.Helper()
	org, p, w, wn := "org-"+tag, "P-"+tag, "W-"+tag, "WN-"+tag
	wsOrg(t, db, org, org, org)
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id, default_role_arn) VALUES (?, ?, ?, 'arn:aws:iam::123456789012:role/P')", p, p, org)
	wsWorkspaceRow(t, db, w, p, org, nil, nil, nil)
	wsExec(t, db, "UPDATE workspaces SET approval_required = ?, required_approvals = ? WHERE id = ?", approvalRequired, required, w)
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", "PN-"+tag, "PN-"+tag, org)
	wsWorkspaceRow(t, db, wn, "PN-"+tag, org, nil, nil, nil)
	return map[string]string{"org": org, "P": p, "W": w, "WN": wn}
}

// wsFernet 은 서비스와 같은 키다.
func wsFernet(t *testing.T) fernet.Key {
	t.Helper()
	k, err := fernet.ParseKey(wsFernetKey)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func wsDecrypt(t *testing.T, k fernet.Key, token string) string {
	t.Helper()
	b, err := k.Decrypt(token)
	if err != nil {
		t.Fatalf("복호화 %q: %v", token, err)
	}
	return string(b)
}

func wsEncrypt(t *testing.T, k fernet.Key, plain []byte) string {
	t.Helper()
	s, err := k.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// ── Valkey·가짜 서비스 ──

func wsRedis(t *testing.T) *redis.Client {
	t.Helper()
	opt, err := redis.ParseURL(base(t, "redis"))
	if err != nil {
		t.Fatal(err)
	}
	rd := redis.NewClient(opt)
	t.Cleanup(func() { rd.Close() })
	return rd
}

// wsRunMeta 는 run_meta 해시를 (키, 값) 정렬 목록으로 (값의 이름표는 자리표시), 없으면 <consumed> 다 (실행 엔진이 이미 지웠다).
func wsRunMeta(t *testing.T, rd *redis.Client, runID, tag string) any {
	t.Helper()
	meta, err := rd.HGetAll(context.Background(), "run_meta:"+runID).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(meta) == 0 {
		return "<consumed>"
	}
	keys := make([]string, 0, len(meta))
	for k := range meta {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := []any{}
	for _, k := range keys {
		out = append(out, []any{k, strings.ReplaceAll(meta[k], tag, "<tag>")})
	}
	return out
}

// wsFakeList 는 가짜 서비스가 남긴 목록이다 (GET /calls·/test/state-calls·/test/github-calls).
func wsFakeList(t *testing.T, fake, path string) []any {
	t.Helper()
	list, ok := do(t, fake, wsReq("GET", path, nil)).Ordered.([]any)
	if !ok {
		t.Fatalf("가짜 서비스 %s 가 목록이 아니다", path)
	}
	return list
}

// ── GitHub webhook (8d-3) ──

// wsHookSetup 은 _hook_setup 이다: 제공자 둘(prov·prov2, 비밀 wh-·wh2-)과 같은 저장소를 여러 모양으로 가리키는 워크스페이스.
func wsHookSetup(t *testing.T, db *sql.DB, tag string, installation any, pem []byte) {
	t.Helper()
	k := wsFernet(t)
	org, pid := "org-"+tag, "P-"+tag
	wsOrg(t, db, org, org, org)
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", pid, pid, org)
	for _, p := range [][2]string{{"prov-" + tag, "wh-" + tag}, {"prov2-" + tag, "wh2-" + tag}} {
		wsExec(t, db, "INSERT INTO vcs_providers (id, name, provider_type, app_id, app_name, private_key_pem, webhook_secret, installation_id, created_at,"+
			" created_by) VALUES (?, ?, 'github_app', 1, 'x', ?, ?, ?, '2026-12-01 00:00:00', 'admin')",
			p[0], p[0], wsEncrypt(t, k, pem), wsEncrypt(t, k, []byte(p[1])), installation)
	}
	repo := "https://github.com/org-" + tag + "/repo"
	type row struct {
		wid, url, branch, wd string
		trig, ftrig          int
		pats                 []any
		deleted              any
	}
	rows := []row{
		{"WA", repo + ".git", "main", "infra", 1, 0, []any{}, nil},
		{"WB", "https://GitHub.com/Org-" + tag + "/Repo/", "", "infra", 1, 0, []any{}, nil},
		{"WC", repo, "dev", "infra", 1, 0, []any{}, nil},
		{"WD", repo, "main", "infra", 1, 1, []any{"infra/mod"}, nil},
		{"WE", repo, "main", "infra", 1, 1, []any{"docs/**"}, nil},
		{"WF", repo, "main", "other", 1, 0, []any{}, nil},
		{"WG", repo, "main", "infra", 0, 0, []any{}, nil},
		{"WH", repo, "main", "infra", 1, 0, []any{}, "2026-12-01 00:00:00"},
		{"WI", repo + "-infra", "main", "infra", 1, 0, []any{}, nil}, // Python LIKE 가 이것도 맞춰 같은 제공자로 둔다
	}
	for _, r := range rows {
		wid := r.wid + "-" + tag
		wsWorkspaceRow(t, db, wid, pid, org, r.deleted, nil, "prov-"+tag)
		wsExec(t, db, "UPDATE workspaces SET vcs_repo_url = ?, vcs_branch = ?, working_directory = ?, trigger_enabled = ?,"+
			" file_trigger_enabled = ?, file_trigger_patterns = ? WHERE id = ?", r.url, r.branch, r.wd, r.trig, r.ftrig, pyjson.Dumps(r.pats), wid)
	}
}

// wsHook 은 gateway 가 넘기는 webhook 이다. 원문은 Python json.dumps(payload) 와 같은 바이트, secret 이 있으면 그 원문에 서명한다.
// raw·bodyPayload 를 주면 서명한 원문과 본문의 payload 를 따로 둔다.
func wsHook(t *testing.T, baseURL, event, delivery string, payload any, secret string, gatewayVerified bool, raw []byte, bodyPayload any) response {
	t.Helper()
	if raw == nil {
		raw = []byte(pyjson.Dumps(payload))
	}
	sig := ""
	if secret != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(raw)
		sig = "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	p := payload
	if bodyPayload != nil {
		p = bodyPayload
	}
	return do(t, baseURL, wsJSON("POST", "/internal/webhooks/github", nil, wsO("event_type", event, "delivery_id", delivery, "payload", p,
		"signature", sig, "raw_body_b64", base64.StdEncoding.EncodeToString(raw), "gateway_verified", gatewayVerified)))
}

// wsSortedRuns 는 created_runs 를 workspace_id 순으로 둔 객체다.
func wsSortedRuns(v any) any {
	o, ok := v.(pyjson.Object)
	if !ok {
		return v
	}
	runs, ok := wsField(o, "created_runs").([]any)
	if !ok {
		return v
	}
	return wsWith(o, "created_runs", wsSortBy(runs, func(x any) string { s, _ := wsField(x, "workspace_id").(string); return s }))
}
