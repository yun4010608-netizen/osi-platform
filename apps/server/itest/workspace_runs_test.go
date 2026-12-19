//go:build integration

package itest

import (
	"context"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"osi/internal/pyjson"
)

// workspace 서비스 8c: Run 조회·큐 상태·실행 엔진의 상태 갱신, Run 생성·취소·승인·폐기·전체 취소 (parity/test_workspace.py).
// 실행 엔진이 run_queue 를 실제로 소비해 큐에 넣은 Run 의 상태가 비동기로 바뀐다. 그래서 취소·폐기·승인은 큐에 넣지 않은 채 직접 만든
// Run 으로 보고, run_meta 는 실행 엔진이 먼저 지웠으면(<consumed>) 비교하지 않는다.

const wsPlanOut = "tofu plan\n___PLAN_JSON_START___\n" +
	`{"format_version":"1.2","resource_changes":[{"address":"aws_db.a","change":{"actions":["create"],` +
	`"after":{"password":"s3cr3t","name":"db"},"after_sensitive":{"password":true}}}],` +
	`"output_changes":{"pw":{"after":"x","after_sensitive":true}},"configuration":{"k":1}}` +
	"\n___PLAN_JSON_END___\nPlan: 1 to add, 0 to change, 0 to destroy."

var (
	wsApprID = regexp.MustCompile(`\bappr_[0-9a-f]{12}\b`)
	wsRacy   = regexp.MustCompile(`(아닙니다: )[\p{L}\p{N}_]+`) // Python \w (유니코드)
)

func TestWorkspaceRunReadsAndQueueStatus(t *testing.T) {
	ws, db := wsSetup(t)
	ctx := context.Background()
	tag := "run" + randHex(6)
	org, P, Q := "org-"+tag, "P-"+tag, "Q-"+tag
	wsOrg(t, db, org, org, org)
	for _, pid := range []string{P, Q} {
		wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", pid, pid, org)
	}
	wsExec(t, db, "INSERT INTO project_access (id, project_id, team_id, access_level) VALUES (?, ?, ?, 'read')", "pa-"+tag, P, "team-"+tag)
	W1, W2, WD := "W1-"+tag, "W2-"+tag, "WD-"+tag
	wsWorkspaceRow(t, db, W1, P, org, nil, nil, nil)
	wsWorkspaceRow(t, db, W2, Q, org, nil, nil, nil)
	wsWorkspaceRow(t, db, WD, P, org, "2026-12-02 00:00:00", nil, nil)
	r1, r2, r3, r4 := "r1-"+tag, "r2-"+tag, "r3-"+tag, "r4-"+tag
	wsInsertRun(t, db, r1, W1, "completed", "2026-12-01 01:00:00", "alice-"+tag, "plan_output", "plan", "resources_to_add", nil,
		"vcs_metadata", `{"commit_sha": "abc", "b": 1, "nested": {"z": 1, "a": [1, 2]}}`, "estimated_monthly_cost", "10.00",
		"cost_delta", "-2.50", "approval_status", nil, "started_at", "2026-12-01 01:00:01", "completed_at", "2026-12-01 01:02:00",
		"duration_seconds", 119)
	wsInsertRun(t, db, r2, W1, "needs_confirmation", "2026-12-02 01:00:00", "bob-"+tag, "approval_status", "pending", "resources_to_add", 2)
	wsInsertRun(t, db, r3, W2, "failed", "2026-12-03 01:00:00", "alice-"+tag, "error_message", "boom", "policy_status", "failed")
	wsInsertRun(t, db, r4, WD, "running", "2026-12-04 01:00:00", "bob-"+tag)
	for _, a := range [][4]string{{"a2", "2026-12-02 02:00:00", "carol", "approved"}, {"a1", "2026-12-02 01:30:00", "dave", "rejected"}} {
		wsExec(t, db, "INSERT INTO approvals (id, run_id, approver_id, approver_email, status, comment, created_at, responded_at)"+
			" VALUES (?, ?, ?, ?, ?, NULL, ?, ?)", a[0]+"-"+tag, r2, a[2], a[2], a[3], a[1], a[1])
	}
	member := map[string]string{"X-Subject-User": "m", "X-Subject-Roles": "viewer", "X-Subject-Teams": "team-" + tag}
	reads := []any{}
	same := func(path string, headers map[string]string) []any {
		v := wsCall(t, ws, wsReq("GET", path, headers), tag)
		reads = append(reads, v)
		return v
	}
	// 목록: 필터, 날짜, 쪽, 팀 범위(그 팀이 게이트를 가진 프로젝트의 Run 만), 범위 검증 (빈칸은 httpx 처럼 %20)
	for _, q := range []string{"?workspace_id=" + W1, "?workspace_id=" + W1 + "&status=completed", "?created_by=alice-" + tag,
		"?created_by=bob-" + tag + "&date_from=2026-12-03", "?created_by=alice-" + tag + "&date_to=2026-12-02T00:00:00",
		"?created_by=alice-" + tag + "&date_from=2026-12-01T01:00:00&date_to=2026-12-03%2001:00:00", "?workspace_id=" + W1 + "&limit=1&offset=1",
		"?limit=0", "?limit=201", "?offset=-1", "?workspace_id=&created_by=alice-" + tag} {
		same("/api/v1/runs/"+q, nil)
	}
	if scoped := same("/api/v1/runs/?created_by=bob-"+tag, member); wsNum(wsField(scoped[1], "total")) != 2 {
		t.Errorf("팀 범위 %v", scoped)
	}
	same("/api/v1/runs/?created_by=bob-"+tag, wsNoTeam)
	for _, rid := range []string{r1, r2, "nope-" + tag} {
		same("/api/v1/runs/"+rid, nil)
	}
	for _, rid := range []string{r2, r1, "nope-" + tag} {
		same("/api/v1/runs/"+rid+"/approvals", nil)
	}
	// 큐 상태: Redis 해시 순서를 지킨다, 승인 대기 워크스페이스
	rd := wsRedis(t)
	keys := []string{"active_runs", "active_run_owners", "pending_workspaces"}
	saved := map[string]map[string]string{}
	for _, k := range keys {
		saved[k] = rd.HGetAll(ctx, k).Val()
	}
	defer func() {
		for k, v := range saved {
			rd.Del(ctx, k)
			if len(v) > 0 {
				rd.HSet(ctx, k, v)
			}
		}
	}()
	for _, k := range keys {
		rd.Del(ctx, k)
	}
	same("/api/v1/runs/queue/status", nil)
	rd.HSet(ctx, "active_runs", "rA-"+tag, W1, "rB-"+tag, W2, "rC-"+tag, W1)
	rd.HSet(ctx, "pending_workspaces", W1, r2, W2, "rB-"+tag)
	body := same("/api/v1/runs/queue/status", nil)[1]
	if wsNum(wsField(body, "active_count")) != 3 || !reflect.DeepEqual(wsKeys(wsField(body, "workspace_queues")), []string{W1, W2}) {
		t.Errorf("큐 상태 %v", body) // 키는 _norm 이 바꾸지 않는다
	}
	// 실행 중 목록 비우기
	rd.Del(ctx, "active_runs", "active_run_owners")
	rd.HSet(ctx, "active_runs", "rA-"+tag, W1, "rB-"+tag, W2)
	rd.HSet(ctx, "active_run_owners", "rA-"+tag, "i1")
	first := wsCall(t, ws, wsReq("DELETE", "/api/v1/runs/queue/active", nil), tag)
	if n := rd.Exists(ctx, "active_runs", "active_run_owners").Val(); n != 0 {
		t.Errorf("비운 뒤 키 %d", n)
	}
	second := wsCall(t, ws, wsReq("DELETE", "/api/v1/runs/queue/active", nil), tag)
	// 두 판이 같은 이름표를 쓰던 시험이라 키(workspace_queues 등)에 이름표가 남는다: 기대값에서는 키도 자리표시
	golden(t, "workspace/run_reads", map[string]any{"reads": wsKeyTag(reads, tag), "active_reset": []any{first, second}})
}

// 실행 엔진의 상태 PATCH: 출력의 민감 값 가리기, 끝난 Run 은 같은 상태로만.
func TestWorkspaceRunStatusUpdates(t *testing.T) {
	ws, db := wsSetup(t)
	tag := "rst" + randHex(6)
	org, P, W := "org-"+tag, "P-"+tag, "W-"+tag
	wsOrg(t, db, org, org, org)
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", P, P, org)
	wsWorkspaceRow(t, db, W, P, org, nil, nil, nil)
	run, other := "r-"+tag, "o-"+tag
	wsInsertRun(t, db, run, W, "queued", "2026-12-05 00:00:00", "system")
	wsInsertRun(t, db, other, W, "cancelled", "2026-12-05 00:00:01", "system", "completed_at", "2026-12-05 00:00:02")
	path := "/api/v1/runs/" + run + "/status"
	steps := []any{pyjson.Object{}, wsO("status", "bogus", "resources_to_add", "x"), wsO("status", "running"),
		wsO("status", "needs_confirmation", "plan_output", wsPlanOut, "resources_to_add", 1), wsO("status", "applying"),
		wsO("status", "completed", "apply_output", "Apply complete!", "resources_to_add", 1, "resources_to_change", 2, "resources_to_destroy", 3),
		wsO("status", "completed", "error_message", "late note", "resources_to_destroy", nil), wsO("status", "failed")}
	res := []any{}
	for _, b := range steps {
		v := wsCall(t, ws, wsJSON("PATCH", path, nil, b), tag)
		if wsHas(v[1], "duration_seconds") { // 초 경계에 따라 0·1
			if wsField(v[1], "duration_seconds") != nil {
				wsPut(v[1], "duration_seconds", "<dur>")
			}
		}
		res = append(res, v)
	}
	res = append(res, wsCall(t, ws, wsJSON("PATCH", "/api/v1/runs/"+other+"/status", nil, wsO("status", "running")), tag))
	res = append(res, wsCall(t, ws, wsJSON("PATCH", "/api/v1/runs/"+other+"/status", nil, wsO("status", "cancelled", "error_message", "x")), tag))
	res = append(res, wsCall(t, ws, wsJSON("PATCH", "/api/v1/runs/nope-"+tag+"/status", nil, wsO("status", "running")), tag))
	if strings.Contains(wsText(res), "s3cr3t") || strings.Contains(wsText(res[3]), "configuration") {
		t.Errorf("민감 값이 남았다 %v", res[3])
	}
	golden(t, "workspace/run_status_updates", res)
}

// Run 생성: 응답만 본다 (큐에 넣은 Run 은 실행 엔진이 가져간다).
func TestWorkspaceRunCreate(t *testing.T) {
	ws, db := wsSetup(t)
	rd := wsRedis(t)
	tag := "rcr" + randHex(6)
	ids := wsControlSeed(t, db, tag, 0, 1)
	res := []any{}
	for _, b := range []any{pyjson.Object{},
		wsO("workspace_id", ids["W"], "operation", "deploy", "priority", 2, "target_resources", "x", "auto_apply", "maybe", "vcs_metadata", []any{1}),
		wsO("workspace_id", ids["W"], "operation", "plan", "priority", -1), wsO("workspace_id", ids["W"], "operation", "apply"),
		wsO("workspace_id", "nope-"+tag, "operation", "plan"), wsO("workspace_id", ids["WN"], "operation", "plan"),
		wsO("workspace_id", ids["W"], "operation", "plan", "target_resources", []any{"aws_s3_bucket.ok", "bad address"})} {
		res = append(res, wsCall(t, ws, wsJSON("POST", "/api/v1/runs/", nil, b), tag))
	}
	golden(t, "workspace/run_create", res)
	r := do(t, ws, wsJSON("POST", "/api/v1/runs/", wsAlice, wsO("workspace_id", ids["W"], "operation", "destroy", "user_id", "spoofed",
		"priority", 1, "auto_apply", true, "target_resources", []any{"module.net.aws_vpc.main"},
		"vcs_metadata", wsO("commit_sha", "abc", "b", []any{1, wsO("z", 2)}), "triggered_by", "ui")))
	body, ok := r.Ordered.(pyjson.Object)
	runID, _ := wsField(body, "run_id").(string)
	if !ok || runID == "" {
		t.Fatalf("destroy 생성 %d %s", r.Status, r.Body)
	}
	meta := wsRunMeta(t, rd, runID, tag)
	// 응답의 상태는 큐에 넣은 뒤 DB 에서 다시 읽는다: 실행 엔진이 먼저 가져가면 queued 가 아닐 수 있다
	body = wsWith(body, "run_id", "<run>", "queue_position", "<pos>", "status", "<status>")
	got := []any{r.Status, wsNorm(body, tag), meta}
	want, _ := wsGoldenValue(t, "workspace/run_create_destroy").([]any)
	if len(want) == 3 && (want[2] == "<consumed>" || meta == "<consumed>") { // 실행 엔진이 이미 처리해 run_meta 를 지웠다: 응답만
		if !jsonEqual(t, got[:2], want[:2]) {
			t.Errorf("destroy 응답이 Python 판과 다르다\n--- Python\n%v\n--- Go\n%v", want[:2], got[:2])
		}
		return
	}
	golden(t, "workspace/run_create_destroy", got)
}

// 취소·다중 승인·단일 승인·폐기와 DB·Redis 정리.
func TestWorkspaceRunControl(t *testing.T) {
	ws, db := wsSetup(t)
	ctx := context.Background()
	rd := wsRedis(t)
	tag := "rct" + randHex(6)
	W := wsControlSeed(t, db, tag, 1, 2)["W"]
	single := wsControlSeed(t, db, tag+"s", 0, 1)["W"]
	runs := map[string]string{}
	for _, r := range []struct {
		k, status, wid string
		extra          []any
	}{
		{"q", "queued", W, nil}, {"r", "running", W, []any{"container_id", "c-" + tag}},
		{"n", "needs_confirmation", W, []any{"container_id", "cn-" + tag, "user_id", "u1"}},
		{"a", "applying", W, nil}, {"d", "completed", W, nil},
		{"v", "needs_confirmation", W, nil}, {"old", "needs_confirmation", W, []any{"created_at", "2020-01-01 00:00:00"}},
		{"s1", "needs_confirmation", single, nil}, {"ap", "needs_confirmation", W, []any{"operation", "apply"}},
		{"x", "needs_confirmation", W, nil},
	} {
		rid := r.k + "-" + tag
		runs[r.k] = rid
		wsInsertRun(t, db, rid, r.wid, r.status, "2026-12-13 00:00:00", "system", r.extra...)
	}
	rd.HSet(ctx, "pending_workspaces", W, runs["n"])
	rd.HSet(ctx, "active_runs", runs["r"], W)
	out := []any{}
	call := func(method, path string, headers map[string]string, racy bool) {
		var v any = wsCall(t, ws, wsReq(method, path, headers), tag)
		if racy { // apply 가 큐에 들어간 뒤라 실행 엔진이 이미 상태를 바꿨을 수 있다 (running·failed …)
			v = wsSubAll(v, wsRacy, "${1}<status>")
		}
		out = append(out, wsSubAll(v, wsApprID, "<appr>")) // 승인 기록 id 는 무작위
	}
	exists := func(key string) bool { return rd.Exists(ctx, key).Val() > 0 }
	// 취소: 끝난 Run 400, 상태별 정리 (취소 표시·실행 중 목록·승인 대기), 없음 404
	for _, k := range []string{"q", "r", "n", "a", "d"} {
		call("POST", "/api/v1/runs/"+runs[k]+"/cancel", nil, false)
	}
	call("POST", "/api/v1/runs/"+runs["q"]+"/cancel", nil, false)
	call("POST", "/api/v1/runs/nope-"+tag+"/cancel", nil, false)
	marks := []any{}
	for _, k := range []string{"q", "r", "n", "a"} {
		marks = append(marks, exists("run_cancelled:"+runs[k]))
	}
	out = append(out, []any{"cancel marks", marks, rd.HExists(ctx, "active_runs", runs["r"]).Val(), rd.HExists(ctx, "pending_workspaces", W).Val()})
	// 다중 승인(2명): 주체 없음 403, 오래된 plan 400, 첫 표 202, 같은 사람 409, 둘째 표 → applying, 다시 승인 400
	call("POST", "/api/v1/runs/"+runs["v"]+"/approve", nil, false)
	call("POST", "/api/v1/runs/"+runs["old"]+"/approve", wsAlice, false)
	call("POST", "/api/v1/runs/"+runs["v"]+"/approve", wsAlice, false)
	call("POST", "/api/v1/runs/"+runs["v"]+"/approve", wsAlice, false)
	call("POST", "/api/v1/runs/"+runs["v"]+"/approve", wsBob, false)
	call("POST", "/api/v1/runs/"+runs["v"]+"/approve", wsBob, true)
	call("GET", "/api/v1/runs/"+runs["v"]+"/approvals", nil, false)
	// 단일 승인: 결정 기록, apply Run 은 승인할 수 없다, 없음
	call("POST", "/api/v1/runs/"+runs["s1"]+"/approve", wsAlice, false)
	call("GET", "/api/v1/runs/"+runs["s1"]+"/approvals", nil, false)
	call("POST", "/api/v1/runs/"+runs["ap"]+"/approve", wsAlice, false)
	call("POST", "/api/v1/runs/nope-"+tag+"/approve", wsAlice, false)
	// 폐기: 대기 상태만, 결정 기록, 다시 폐기 400
	call("POST", "/api/v1/runs/"+runs["x"]+"/discard", wsBob, false)
	call("POST", "/api/v1/runs/"+runs["x"]+"/discard", wsBob, false)
	call("GET", "/api/v1/runs/"+runs["x"]+"/approvals", nil, false)
	call("POST", "/api/v1/runs/"+runs["d"]+"/discard", nil, false)
	five := []any{runs["q"], runs["r"], runs["n"], runs["a"], runs["x"]}
	out = append(out, []any{"rows", wsSQL(t, db, "SELECT status, approval_status, apply_started_at IS NOT NULL, completed_at IS NOT NULL FROM runs"+
		" WHERE id IN (?, ?, ?, ?, ?) ORDER BY FIELD(id, ?, ?, ?, ?, ?)", append(five, five...)...)})
	// 승인된 v 의 상태는 실행 엔진이 바꾼다: 실행 엔진이 건드리지 않는 칸만
	out = append(out, []any{"approved", wsSQL(t, db, "SELECT approval_status, apply_started_at IS NOT NULL FROM runs WHERE id = ?", runs["v"])})
	golden(t, "workspace/run_control", out)
	meta := []any{"apply meta", wsRunMeta(t, rd, runs["s1"], tag)}
	want, _ := wsGoldenValue(t, "workspace/run_control_apply_meta").([]any)
	if len(want) == 2 && (want[1] == "<consumed>" || meta[1] == "<consumed>") {
		return // apply 를 실행 엔진이 이미 처리해 run_meta 를 지웠다
	}
	golden(t, "workspace/run_control_apply_meta", meta)
}

// 전체 취소: 다른 시험이 남긴 활성 Run 은 먼저 한 번 비우고 이 실행의 Run 만 넣어 본다.
func TestWorkspaceRunCancelAll(t *testing.T) {
	ws, db := wsSetup(t)
	ctx := context.Background()
	rd := wsRedis(t)
	do(t, ws, wsReq("POST", "/api/v1/runs/queue/cancel-all", nil))
	tag := "rca" + randHex(6)
	W := wsControlSeed(t, db, tag, 0, 1)["W"]
	for _, r := range []struct {
		k, status string
		extra     []any
	}{{"q", "queued", nil}, {"r", "running", []any{"container_id", "c-" + tag}}, {"n", "needs_confirmation", nil},
		{"p", "pending", []any{"container_id", "cp-" + tag}}, {"d", "completed", nil}} {
		wsInsertRun(t, db, r.k+"-"+tag, W, r.status, "2026-12-13 00:00:00", "system", r.extra...)
	}
	rd.HSet(ctx, "pending_workspaces", W, "n-"+tag)
	rd.HSet(ctx, "active_runs", "r-"+tag, W, "p-"+tag, W)
	res := []any{wsCall(t, ws, wsReq("POST", "/api/v1/runs/queue/cancel-all", nil), tag)}
	res = append(res, wsSQL(t, db, "SELECT status FROM runs WHERE id IN (?, ?, ?, ?, ?) ORDER BY id",
		"q-"+tag, "r-"+tag, "n-"+tag, "p-"+tag, "d-"+tag))
	res = append(res, []any{rd.HExists(ctx, "pending_workspaces", W).Val(), rd.Exists(ctx, "active_runs").Val()})
	if b := res[0].([]any)[1]; wsNum(wsField(b, "cancelled_count")) != 4 || wsNum(wsField(b, "cleaned_pods")) != 2 {
		t.Errorf("전체 취소 %v", res[0])
	}
	golden(t, "workspace/run_cancel_all", res)
}
