//go:build integration

package itest

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"osi/internal/pyjson"
)

// workspace 서비스 8d: VCS 제공자·clone 정보, GitHub App manifest, GitHub webhook, 멈춘 queued Run 다시 넣기 (parity/test_workspace.py).
// GitHub 은 가짜 서비스(WS_GITHUB_API_URL=<fake>/github)다.

const wsManifest = "/api/v1/admin/vcs-providers/manifest"

func TestWorkspaceVCSProviders(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "vcs" + randHex(6)
	defer wsExec(t, db, "DELETE FROM vcs_providers WHERE name LIKE ?", "%"+tag) // 중간에 실패해도 다음 실행의 목록을 깨지 않게
	k := wsFernet(t)
	const p = "/api/v1/admin/vcs-providers"
	out, ids := []any{}, map[string]string{}
	call := func(method, path string, headers map[string]string, keep string, body any) {
		r := do(t, ws, wsJSON(method, path, headers, body))
		if keep != "" && r.Status == 201 {
			ids[keep], _ = wsField(r.Ordered, "id").(string)
		}
		out = append(out, wsSubAll(wsNorm(wsView(r, ws), tag), wsUUID, "<uuid>"))
	}
	for _, b := range []any{pyjson.Object{}, wsO("name", "", "app_id", "x", "app_name", "", "private_key_pem", 5, "installation_id", "y")} {
		call("POST", p, nil, "", b)
	}
	good := wsO("name", "gh-"+tag, "app_id", 101, "app_name", "OSI", "private_key_pem", "not a pem", "installation_id", 7,
		"webhook_secret", "whsec", "client_id", "cid", "client_secret", "csec")
	call("POST", p, map[string]string{"X-Subject-User": "alice", "x-user": "mallory"}, "a", good)
	call("POST", p, nil, "", wsWith(good, "app_id", 102))
	call("POST", p, nil, "b", wsO("name", "gh2-"+tag, "app_id", 103, "app_name", "OSI2", "private_key_pem", "x", "installation_id", 8))
	a, b := ids["a"], ids["b"]
	if a == "" || b == "" {
		t.Fatalf("만든 제공자 %v", out[2:5])
	}
	var pemC, hookC, cid, secretC string
	if err := db.QueryRow("SELECT private_key_pem, webhook_secret, client_id, client_secret FROM vcs_providers WHERE id = ?", a).
		Scan(&pemC, &hookC, &cid, &secretC); err != nil {
		t.Fatal(err)
	}
	secrets := []string{wsDecrypt(t, k, pemC), wsDecrypt(t, k, hookC), cid, wsDecrypt(t, k, secretC)}
	for _, path := range []string{p + "/" + a, p + "/nope-" + tag} {
		call("GET", path, nil, "", nil)
	}
	call("PUT", p+"/"+a, nil, "", wsO("name", "gh-new-"+tag, "installation_id", nil, "client_secret", "csec2", "app_name", nil))
	call("PUT", p+"/"+a, nil, "", wsO("name", "gh2-"+tag))
	call("PUT", p+"/"+a, nil, "", wsO("name", "", "app_id", "z"))
	call("PUT", p+"/nope-"+tag, nil, "", wsO("name", "q"))
	var updatedC string
	if err := db.QueryRow("SELECT client_secret FROM vcs_providers WHERE id = ?", a).Scan(&updatedC); err != nil {
		t.Fatal(err)
	}
	updated := wsDecrypt(t, k, updatedC)
	call("POST", p+"/"+a+"/test-connection", nil, "", nil)
	call("POST", p+"/nope-"+tag+"/test-connection", nil, "", nil)
	call("GET", p+"/nope-"+tag+"/repos", nil, "", nil)
	wsExec(t, db, "INSERT INTO vcs_providers (id, name, provider_type, app_id, app_name, private_key_pem, created_at, created_by)"+
		" VALUES (?, ?, 'github_app', 1, 'x', ?, '2026-12-01 00:00:00', 'admin')", "noinst-"+tag, "noinst-"+tag, wsEncrypt(t, k, []byte("not a pem")))
	call("GET", p+"/noinst-"+tag+"/repos", nil, "", nil)
	call("GET", p+"/"+a+"/repos", nil, "", nil) // 깨진 PEM: 서명 전에 실패
	// 목록: 설치 id 없는 행은 GitHub 에서 채우려다 서명에서 실패하고 그대로 (이 실행의 행만)
	r := do(t, ws, wsReq("GET", p, nil))
	list, _ := r.Ordered.([]any)
	mine := []any{}
	for _, x := range list {
		if name, _ := wsField(x, "name").(string); strings.Contains(name, tag) {
			mine = append(mine, x)
		}
	}
	mine = wsSortBy(mine, func(x any) string { s, _ := wsField(x, "name").(string); return s })
	out = append(out, wsSubAll(wsNorm([]any{r.Status, mine}, tag), wsUUID, "<uuid>"))
	// clone 정보: 제공자 없음·깨진 PEM(토큰 빈 값)·지운 워크스페이스·없음, 브랜치 기본 main
	org := "org-" + tag
	wsOrg(t, db, org, org, org)
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", "P-"+tag, "P-"+tag, org)
	wsWorkspaceRow(t, db, "W1-"+tag, "P-"+tag, org, nil, nil, nil)
	wsWorkspaceRow(t, db, "W2-"+tag, "P-"+tag, org, nil, nil, a)
	wsWorkspaceRow(t, db, "WD-"+tag, "P-"+tag, org, "2026-12-01 00:00:00", nil, nil)
	wsExec(t, db, "UPDATE workspaces SET vcs_branch = '', include_submodules = 1 WHERE id = ?", "W1-"+tag)
	for _, wid := range []string{"W1", "W2", "WD", "nope"} {
		call("GET", "/internal/workspaces/"+wid+"-"+tag+"/vcs-clone-info", nil, "", nil)
	}
	call("DELETE", p+"/"+b, nil, "", nil)
	call("DELETE", p+"/"+b, nil, "", nil)
	// Go 가 암호화한 비밀값을 Fernet 으로 풀 수 있다 (Python 판과 같은 형식)
	if !jsonEqual(t, map[string]any{"secrets": secrets, "updated": updated},
		map[string]any{"secrets": []any{"not a pem", "whsec", "cid", "csec"}, "updated": "csec2"}) {
		t.Errorf("비밀값 %v %q", secrets, updated)
	}
	if wsField(out[2].([]any)[1], "created_by") != "alice" {
		t.Errorf("만든 사람 %v", out[2])
	}
	golden(t, "workspace/vcs_providers", out)
}

func TestWorkspaceManifest(t *testing.T) {
	ws, _ := wsSetup(t)
	ctx := context.Background()
	rd := wsRedis(t)
	tag := "mf" + randHex(6)
	stateRe := regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
	createdRe := regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?$`)
	out := []any{}
	call := func(path string, body pyjson.Object) {
		r := do(t, ws, wsJSON("POST", wsManifest+path, nil, body))
		var v any = wsNorm(wsView(r, ws), tag)
		m, _ := r.Decoded.(map[string]any)
		if st, has := m["state"]; r.Status == 200 && has {
			state, _ := st.(string)
			if !stateRe.MatchString(state) {
				t.Errorf("state %q", state)
			}
			raw, err := rd.Get(ctx, "github_manifest_state:"+state).Result()
			if err != nil {
				t.Fatalf("state 기록 %v", err)
			}
			var rec map[string]any
			if err := json.Unmarshal([]byte(raw), &rec); err != nil {
				t.Fatal(err)
			}
			ttl := rd.TTL(ctx, "github_manifest_state:"+state).Val()
			if ttl < 590*time.Second || ttl > 600*time.Second || rec["organization"] != wsField(body, "organization") {
				t.Errorf("state 기록 %v ttl %v", rec, ttl)
			}
			if s, _ := rec["created_at"].(string); !createdRe.MatchString(s) {
				t.Errorf("created_at %v", rec)
			}
			v = wsMapStr(v, true, func(s string) string { return strings.ReplaceAll(s, state, "<state>") })
		}
		out = append(out, v)
	}
	cb := "https://osi.example.com/settings/vcs/callback"
	for _, b := range []pyjson.Object{{}, wsO("organization", "", "account_type", "Team", "callback_url", 5),
		wsO("organization", strings.Repeat("x", 256), "callback_url", cb),
		wsO("organization", "acme-"+tag, "account_type", "Organization", "callback_url", cb),
		wsO("organization", "user-"+tag, "account_type", "User", "callback_url", "HTTP://u@localhost:3000/cb?x=1#y"),
		wsO("organization", "아주아주아주아주아주아주긴조직이름-"+tag, "account_type", "Organization", "callback_url", "mailto:x"),
		wsO("organization", "o", "account_type", "User", "callback_url", "http://[::1/cb")} {
		call("/prepare", b)
	}
	for _, b := range []pyjson.Object{{}, wsO("code", 5, "state", nil), wsO("code", "x", "state", "nope-"+tag)} {
		call("/callback", b)
	}
	golden(t, "workspace/manifest", out)
}

// 콜백의 교환·저장 (설계 결함 6 고침): 가짜 GitHub 의 code 교환. parity 는 state 를 Python prepare 로 만들어 섞여 도는 경우도 봤다.
func TestWorkspaceManifestCallback(t *testing.T) {
	ws, db := wsSetup(t)
	fake := base(t, "fake")
	ctx := context.Background()
	rd := wsRedis(t)
	k := wsFernet(t)
	tag := "mc" + randHex(6)
	defer wsExec(t, db, "DELETE FROM vcs_providers WHERE name LIKE ?", "%"+tag+"%")
	prepare := func() string {
		r := do(t, ws, wsJSON("POST", wsManifest+"/prepare", nil, wsO("organization", "acme-"+tag, "account_type", "Organization",
			"callback_url", "https://osi.example.com/cb")))
		state, _ := wsField(r.Ordered, "state").(string)
		if r.Status != 200 || state == "" {
			t.Fatalf("prepare %d %s", r.Status, r.Body)
		}
		return state
	}
	// post 는 고루틴에서도 부른다 (t.Fatal 을 쓰지 않는다)
	post := func(code, state string) (map[string]any, error) {
		raw, _ := json.Marshal(map[string]any{"code": code, "state": state})
		req, _ := http.NewRequest("POST", ws+wsManifest+"/callback", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Subject-User", "alice")
		req.Header.Set("x-user", "mallory")
		resp, err := (&http.Client{Timeout: 60 * time.Second}).Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != 200 {
			return nil, &wsStatusErr{resp.StatusCode, string(body)}
		}
		var m map[string]any
		return m, json.Unmarshal(body, &m)
	}
	cb := func(code, state string) map[string]any {
		t.Helper()
		m, err := post(code, state)
		if err != nil {
			t.Fatalf("콜백 %s: %v", code, err)
		}
		return m
	}
	exchanges := func(code string) []any {
		out := []any{}
		for _, c := range wsFakeList(t, fake, "/test/github-calls") {
			if wsField(c, "conversions") == code {
				out = append(out, c)
			}
		}
		return out
	}
	appID := func(code string) int64 {
		sum := sha1.Sum([]byte(code))
		n, _ := strconv.ParseInt(hex.EncodeToString(sum[:])[:7], 16, 64)
		return n
	}
	type provider struct {
		name                              string
		appID                             int64
		createdBy, pem, hook, cid, secret string
		installation                      sql.NullInt64
	}
	row := func(pid string) provider {
		var p provider
		var pemC, hookC, secretC string
		if err := db.QueryRow("SELECT name, app_id, created_by, private_key_pem, webhook_secret, client_id, client_secret, installation_id"+
			" FROM vcs_providers WHERE id = ?", pid).Scan(&p.name, &p.appID, &p.createdBy, &pemC, &hookC, &p.cid, &secretC, &p.installation); err != nil {
			t.Fatal(err)
		}
		p.pem, p.hook, p.secret = wsDecrypt(t, k, pemC), wsDecrypt(t, k, hookC), wsDecrypt(t, k, secretC)
		return p
	}
	blocker := func(name string) {
		wsExec(t, db, "INSERT INTO vcs_providers (id, name, provider_type, app_id, app_name, private_key_pem, created_at, created_by)"+
			" VALUES (?, ?, 'github_app', 1, 'x', 'x', '2026-12-01 00:00:00', 'admin')", uuid4(), name)
	}
	done := map[string]any{"success": true, "message": "GitHub App이 성공적으로 생성되고 등록되었습니다."}
	failed := func(msg string) map[string]any {
		return map[string]any{"success": false, "provider_id": nil, "message": msg}
	}

	// 성공: 만든 사람은 인증 주체, 비밀 칸은 암호문, state·교환 결과·처리 표시는 지우고 결과를 하루 남긴다. 같은 콜백은 같은 결과 (교환 한 번)
	s1, code := prepare(), "ok-"+tag
	r := cb(code, s1)
	pid, _ := r["provider_id"].(string)
	rest := map[string]any{}
	for key, v := range r {
		if key != "provider_id" {
			rest[key] = v
		}
	}
	if !jsonEqual(t, rest, done) || !wsUUID.MatchString(pid) || len(pid) != 36 {
		t.Fatalf("성공 %v", r)
	}
	want := provider{"osi-app-" + code, appID(code), "alice", "-----BEGIN RSA PRIVATE KEY-----\nfake-" + code + "\n-----END RSA PRIVATE KEY-----\n",
		"wh-" + code, "cid-" + code, "cs-" + code, sql.NullInt64{}}
	if got := row(pid); got != want {
		t.Errorf("저장한 제공자 %+v", got)
	}
	for _, p := range []string{"github_manifest_state:", "github_manifest_creds:", "github_manifest_claim:"} {
		if rd.Exists(ctx, p+s1).Val() != 0 {
			t.Errorf("%s 가 남았다", p)
		}
	}
	if got, ttl := rd.Get(ctx, "github_manifest_result:"+s1).Val(), rd.TTL(ctx, "github_manifest_result:"+s1).Val(); got != pid ||
		ttl <= 86000*time.Second || ttl > 86400*time.Second {
		t.Errorf("결과 %q ttl %v", got, ttl)
	}
	if again := cb(code, s1); !jsonEqual(t, again, map[string]any{"success": true, "message": done["message"], "provider_id": pid}) ||
		!jsonEqual(t, exchanges(code), []any{map[string]any{"conversions": code, "auth": nil}}) {
		t.Errorf("같은 콜백 %v 교환 %v", again, exchanges(code))
	}
	// 없는 state
	if got := cb("x", "nope-"+tag); !jsonEqual(t, got, failed("유효하지 않거나 만료된 state입니다.")) {
		t.Errorf("없는 state %v", got)
	}
	// 교환 실패는 state 를 남겨 다시 할 수 있다
	s2 := prepare()
	if got := cb("bad-"+tag, s2); !jsonEqual(t, got, failed("GitHub API 오류: 422")) {
		t.Errorf("교환 실패 %v", got)
	}
	if rd.Exists(ctx, "github_manifest_state:"+s2).Val() == 0 || cb("ok2-"+tag, s2)["success"] != true {
		t.Error("교환 실패 뒤 다시 하지 못했다")
	}
	// 같은 콜백이 동시에 두 번 (새로 고침·이중 호출): 교환 한 번, 같은 제공자
	s3, code := prepare(), "slow-"+tag
	var (
		mu   sync.Mutex
		got  []map[string]any
		errs []error
		wg   sync.WaitGroup
	)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m, err := post(code, s3)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs = append(errs, err)
				return
			}
			got = append(got, m)
		}()
	}
	wg.Wait()
	if len(errs) > 0 || len(got) != 2 || !jsonEqual(t, got[0], got[1]) || got[0]["success"] != true || len(exchanges(code)) != 1 {
		t.Errorf("동시 콜백 %v %v 교환 %d", got, errs, len(exchanges(code)))
	}
	// 저장 실패(이름 둘 다 겹침): 교환 결과를 남겨 두었다가, 막던 행을 지우고 다시 보내면 교환 없이 저장한다
	s4, code := prepare(), "blk-"+tag
	blocker("osi-app-" + code)
	blocker("osi-app-" + code + "-" + strconv.FormatInt(appID(code), 10))
	if got := cb(code, s4); !jsonEqual(t, got, failed("VCS Provider 생성에 실패했습니다.")) {
		t.Errorf("저장 실패 %v", got)
	}
	if rd.Exists(ctx, "github_manifest_creds:"+s4).Val() == 0 || rd.Exists(ctx, "github_manifest_state:"+s4).Val() == 0 {
		t.Error("저장 실패 뒤 교환 결과·state 가 없다")
	}
	wsExec(t, db, "DELETE FROM vcs_providers WHERE name = ?", "osi-app-"+code)
	r = cb(code, s4)
	if pid, _ := r["provider_id"].(string); r["success"] != true || row(pid).name != "osi-app-"+code || len(exchanges(code)) != 1 {
		t.Errorf("다시 저장 %v", r)
	}
	// 이름 하나만 겹치면 App id 를 붙여 저장한다
	s5, code := prepare(), "dup-"+tag
	blocker("osi-app-" + code)
	r = cb(code, s5)
	if pid, _ := r["provider_id"].(string); r["success"] != true || row(pid).name != "osi-app-"+code+"-"+strconv.FormatInt(appID(code), 10) {
		t.Errorf("이름 겹침 %v", r)
	}
}

type wsStatusErr struct {
	status int
	body   string
}

func (e *wsStatusErr) Error() string { return strconv.Itoa(e.status) + " " + e.body }

// GitHub webhook: 거부(본문·서명), push(저장소 주소 정규화·브랜치·작업 디렉터리·파일 패턴·꺼진 트리거·지운 워크스페이스), 중복 delivery,
// 지원하지 않는 이벤트, PR(바뀐 파일을 모르면 거르지 않는다), gateway 가 전역 비밀로 확인한 것. Run 은 고정 칸만 본다.
func TestWorkspaceWebhook(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "wh" + randHex(6)
	wsHookSetup(t, db, tag, nil, []byte("not a pem"))
	secret := "wh-" + tag
	push := wsO("ref", "refs/heads/main", "after", "abc123", "repository", wsO("full_name", "Org-"+tag+"/Repo"),
		"head_commit", wsO("message", "고친 것", "timestamp", "2026-12-18T10:00:00+09:00",
			"author", wsO("name", "Alice", "email", "a@example.com", "username", "alice")),
		"sender", wsO("login", "alice-gh"),
		"commits", []any{wsO("added", []any{"infra/a.tf"}, "modified", []any{"README.md"}, "removed", []any{}),
			wsO("added", []any{"infra/a.tf"}, "modified", []any{"infra/mod/b.tf"})})
	view := func(r response) any {
		return wsNormAll(wsSubAll([]any{r.Status, wsSortedRuns(r.Ordered)}, wsRunID, "<run>"), tag)
	}
	hook := func(event, delivery string, payload pyjson.Object, secret string, verified bool) any {
		return view(wsHook(t, ws, event, delivery, payload, secret, verified, nil, nil))
	}
	responses := []any{wsNorm(wsView(do(t, ws, wsJSON("POST", "/internal/webhooks/github", nil, []any{1})), ws), tag)} // 본문이 객체가 아님
	responses = append(responses,
		hook("push", "d0-"+tag, push, "", false),      // 서명 없음
		hook("push", "d1-"+tag, push, "wrong", false), // 틀린 서명
		hook("push", "d2-"+tag, push, secret, false),  // 처리
		hook("push", "d2-"+tag, push, secret, false),  // 같은 delivery
		hook("issues", "d3-"+tag, wsWith(push, "action", "opened"), secret, false))
	pr := wsO("action", "opened", "number", 7, "pull_request", wsO("base", wsO("ref", "main"), "head", wsO("sha", "def456")),
		"repository", wsO("full_name", "org-"+tag+"/repo"), "sender", wsO("login", "bob"))
	responses = append(responses, hook("pull_request", "d4-"+tag, pr, secret, false)) // 설치 없음 → 바뀐 파일 모름
	// gateway 가 전역 비밀로 확인해 넘긴 것 (Go 는 gateway_verified 를 믿지 않고 전역 비밀을 본다)
	responses = append(responses, hook("push", "d5-"+tag, wsWith(push, "after", ""), "parity-webhook-secret", true))

	runs := []any{}
	for _, row := range wsSQL(t, db, "SELECT workspace_id, operation, triggered_by, created_by, user_id, organization_id, project_id, vcs_metadata,"+
		" is_speculative, auto_apply, priority, plan_ai_summary_status, policy_status FROM runs WHERE workspace_id LIKE ?", "%-"+tag) {
		tu := row.(wsTuple)
		if s, ok := tu[7].(string); ok && s != "" {
			v, err := pyjson.Loads([]byte(s))
			if err != nil {
				t.Fatal(err)
			}
			tu[7] = v
		}
		runs = append(runs, wsNormAll(tu, tag))
	}
	runs = wsSortBy(runs, wsRepr) // parity 는 정규화한 repr 문자열을 정렬했다
	events := []any{}
	for _, row := range wsSQL(t, db, "SELECT delivery_id, event_type, status, result, error_message, retry_count"+
		" FROM webhook_events WHERE delivery_id LIKE ? ORDER BY delivery_id", "%"+tag+"%") {
		tu := row.(wsTuple)
		var result any
		if s, ok := tu[3].(string); ok && s != "" {
			v, err := pyjson.Loads([]byte(s))
			if err != nil {
				t.Fatal(err)
			}
			result = wsSortedRuns(v)
		}
		events = append(events, wsNormAll(wsSubAll([]any{tu[0], tu[1], tu[2], result, tu[4], tu[5]}, wsRunID, "<run>"), tag))
	}
	if wsField(responses[3].([]any)[1], "status") != "processed" || len(runs) == 0 {
		t.Errorf("push 처리 %v, Run %d", responses[3], len(runs))
	}
	golden(t, "workspace/webhook", map[string]any{"responses": responses, "runs": runs, "events": events})
}

// Go 판만: gateway_verified 를 믿지 않음(결함 2), 다른 저장소 제공자를 고르지 않음(결함 3), 본문 payload 바꿔치기, PR 바뀐 파일(가짜 GitHub).
func TestWorkspaceWebhookChecks(t *testing.T) {
	ws, db := wsSetup(t)
	fake := base(t, "fake")
	tag := "wg" + randHex(6)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	wsHookSetup(t, db, tag, 42, pemBytes)
	push := wsO("ref", "refs/heads/main", "after", "abc", "repository", wsO("full_name", "org-"+tag+"/repo"),
		"commits", []any{wsO("added", []any{"infra/a.tf"})})
	rejected := map[string]any{"status": "rejected", "reason": "signature_verification_failed"}
	// 결함 2: 본문의 gateway_verified 를 믿지 않는다
	if r := wsHook(t, ws, "push", "g1-"+tag, push, "wrong", true, nil, nil); !jsonEqual(t, r.Decoded, rejected) {
		t.Errorf("gateway_verified %s", r.Body)
	}
	// 결함 3: 저장소 이름이 다른 저장소의 앞부분이어도(org/repo ⊂ org/repo-infra) 그 제공자 비밀을 쓰지 않는다
	wsExec(t, db, "UPDATE workspaces SET vcs_provider_id = ? WHERE id = ?", "prov2-"+tag, "WI-"+tag)
	short := wsWith(push, "repository", wsO("full_name", "org-"+tag+"/repo"))
	if r := wsHook(t, ws, "push", "g2-"+tag, short, "wh2-"+tag, false, nil, nil); !jsonEqual(t, r.Decoded, rejected) {
		t.Errorf("다른 저장소의 비밀 %s", r.Body)
	}
	// 서명한 원문과 다른 payload 를 본문에 넣어도 원문으로 처리한다 (원문: 작업 디렉터리 밖 파일만 바뀜 → Run 없음)
	signed := wsWith(push, "commits", []any{wsO("added", []any{"docs/x.md"})})
	r := wsHook(t, ws, "push", "g3-"+tag, signed, "wh-"+tag, false, []byte(pyjson.Dumps(signed)), push)
	if m, _ := r.Decoded.(map[string]any); m["status"] != "processed" || !jsonEqual(t, m["created_runs"], []any{}) {
		t.Errorf("원문으로 처리 %s", r.Body)
	}
	// PR: 설치 토큰으로 바뀐 파일을 둘째 쪽까지 받아 거른다. 바뀐 파일은 docs/f0~99.md(첫 쪽)·infra/late.tf(둘째 쪽):
	// WD(infra/mod)·WE(docs/**, 작업 디렉터리 infra 밖)는 아니다 → Run 없음 (파일을 모르면 둘 다 만든다, TestWorkspaceWebhook)
	pr := wsO("action", "opened", "number", 9, "pull_request", wsO("base", wsO("ref", "main"), "head", wsO("sha", "f00")),
		"repository", wsO("full_name", "org-"+tag+"/repo"), "sender", wsO("login", "bob"))
	r = wsHook(t, ws, "pull_request", "g4-"+tag, pr, "wh-"+tag, false, nil, nil)
	if m, _ := r.Decoded.(map[string]any); m["status"] != "processed" || !jsonEqual(t, m["created_runs"], []any{}) {
		t.Errorf("PR 바뀐 파일 %s", r.Body)
	}
	pages := []any{}
	for _, c := range wsFakeList(t, fake, "/test/github-calls") {
		if s, _ := wsField(c, "pr_files").(string); strings.Contains(s, "org-"+tag) {
			pages = append(pages, wsField(c, "page"))
			if wsField(c, "auth") != "token inst-token" {
				t.Errorf("설치 토큰 %v", c)
			}
		}
	}
	if !jsonEqual(t, pages, []any{"1", "2"}) {
		t.Errorf("바뀐 파일 쪽 %v", pages)
	}
	// 둘째 쪽에만 있는 infra/late.tf 를 WD 패턴으로 하면 WD 만 만든다
	wsExec(t, db, "UPDATE workspaces SET file_trigger_patterns = ? WHERE id = ?", `["infra/late.tf"]`, "WD-"+tag)
	r = wsHook(t, ws, "pull_request", "g5-"+tag, pr, "wh-"+tag, false, nil, nil)
	created := []any{}
	m, _ := r.Decoded.(map[string]any)
	list, _ := m["created_runs"].([]any)
	for _, x := range list {
		created = append(created, x.(map[string]any)["workspace_id"])
	}
	if !jsonEqual(t, created, []any{"WD-" + tag}) {
		t.Errorf("둘째 쪽 파일 %s", r.Body)
	}
}

// 발행 표시 없이 멈춘 queued Run 다시 넣기 (결정 2). 서비스는 WS_REQUEUE_AFTER_SECONDS=1800 이라 시험 중 만든 queued Run 은
// 건드리지 않는다. 40분 전 Run 으로 본다.
func TestWorkspaceRequeue(t *testing.T) {
	_, db := wsSetup(t)
	ctx := context.Background()
	rd := wsRedis(t)
	tag := "rq" + randHex(6)
	org, pid := "org-"+tag, "P-"+tag
	wsOrg(t, db, org, org, org)
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", pid, pid, org)
	wsWorkspaceRow(t, db, "W-"+tag, pid, org, nil, nil, nil)
	ids := map[string]string{}
	for _, r := range []struct {
		key     string
		minutes int
	}{{"stale", 40}, {"marked", 40}, {"old", 2 * 24 * 60}, {"fresh", 1}} {
		ids[r.key] = "run_" + randHex(12)
		wsExec(t, db, "INSERT INTO runs (id, workspace_id, operation, status, triggered_by, user_id, organization_id, project_id, auto_apply, priority,"+
			" queue_position, created_by, created_at, is_speculative, plan_ai_summary_status, policy_status)"+
			" VALUES (?, ?, 'plan', 'queued', 'api', 'alice', ?, ?, 'false', 0, 0, 'alice',"+
			" UTC_TIMESTAMP() - INTERVAL ? MINUTE, 0, 'none', 'none')", ids[r.key], "W-"+tag, org, pid, r.minutes)
	}
	rd.Set(ctx, "run_enqueued:"+ids["marked"], "1", 600*time.Second)
	exists := func(key string) int64 { return rd.Exists(ctx, key).Val() }
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline) && exists("run_enqueued:"+ids["stale"]) == 0; {
		time.Sleep(2 * time.Second)
	}
	// 발행 표시는 발행이 확인된 뒤에만 남는다 (run_meta 는 실행 엔진이 끝내며 지우므로 보지 않는다)
	if exists("run_enqueued:"+ids["stale"]) == 0 || exists("run_requeue:"+ids["stale"]) == 0 {
		t.Fatal("40분 멈춘 queued Run 을 다시 넣지 않았다")
	}
	// 표시가 있는 Run·하루 넘은 Run·기다리는 시간이 안 된 Run 은 다시 넣으려 하지도 않는다 (처리 표시 없음)
	for _, k := range []string{"marked", "old", "fresh"} {
		if exists("run_requeue:"+ids[k]) != 0 {
			t.Errorf("%s 를 다시 넣으려 했다", k)
		}
	}
	for _, k := range []string{"old", "fresh"} {
		if exists("run_enqueued:"+ids[k]) != 0 {
			t.Errorf("%s 를 다시 넣었다", k)
		}
	}
}
