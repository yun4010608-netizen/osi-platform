//go:build integration

package itest

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"

	"osi/internal/pyjson"
)

// 조직 이름 바꾸기 (8e-1, parity 의 test_org_rename·test_org_rename_resume·test_org_rename_leftover_lock_go).

// wsSortKeys 는 json.dumps(..., sort_keys=True) 를 위해 객체 키를 정렬한다.
func wsSortKeys(v any) any {
	switch x := v.(type) {
	case pyjson.Object:
		out := pyjson.Object{}
		for _, f := range x {
			out = append(out, pyjson.Field{Key: f.Key, Value: wsSortKeys(f.Value)})
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].Key < out[j].Key })
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = wsSortKeys(e)
		}
		return out
	}
	return v
}

// 기본 조직의 이름을 바꿨다가 되돌린다: 검증 422, 같은 이름, 실행 중인 Run 409(dict 의 str()), state 실패 502, 성공, 되돌리기와 잠금·state 호출.
func TestWorkspaceOrgRename(t *testing.T) {
	ws, db := wsSetup(t)
	fake := base(t, "fake")
	tag, org := "rn"+randHex(6), "0-parity-default"
	before := len(wsFakeList(t, fake, "/test/rename-calls"))
	var out []any
	put := func(body any) { out = append(out, wsCall(t, ws, wsJSON("PUT", "/api/v1/org/", nil, body), tag)) }
	for _, b := range []any{wsO("name", 5), wsO("name", "a/b"), wsO("name", "   "), wsO(), wsO("name", "Parity Default"), wsO("description", "x")} {
		put(b)
	}
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", "P-rn-"+tag, "P-rn-"+tag, org)
	wsWorkspaceRow(t, db, "busy-rn-"+tag, "P-rn-"+tag, org, nil, nil, nil)
	put(wsO("name", "Renamed "+tag)) // 실행 중인 Run → 409 (잡은 잠금은 풀고 pending 을 지운다)
	wsExec(t, db, "DELETE FROM workspaces WHERE id = ?", "busy-rn-"+tag)
	wsExec(t, db, "DELETE FROM projects WHERE id = ?", "P-rn-"+tag)
	put(wsO("name", "fail "+tag)) // state 실패 → 502, 되돌린다
	out = append(out, wsSQL(t, db, "SELECT name, pending_name FROM organizations WHERE id = ?", org)[0])
	put(wsO("name", "  Renamed "+tag+"  ")) // 성공 (앞뒤 공백은 지운다)
	put(wsO("name", "Renamed "+tag))        // 같은 이름
	put(wsO("name", "Parity Default"))      // 되돌리기
	var calls []any
	for _, c := range wsFakeList(t, fake, "/test/rename-calls")[before:] {
		if ro, ok := wsField(c, "rename_org").(pyjson.Object); ok { // 워크스페이스 목록 순서는 판마다 다르다
			list, _ := wsField(ro, "workspaces").([]any)
			sorted := wsSortBy(append([]any{}, list...), func(w any) string { s, _ := wsField(w, "id").(string); return s })
			c = wsWith(c.(pyjson.Object), "rename_org", wsWith(ro, "workspaces", sorted))
		}
		calls = append(calls, wsNorm(c, tag))
	}
	calls = wsSortBy(calls, func(c any) string { return pyjson.Dumps(wsSortKeys(c)) })
	golden(t, "workspace/org_rename", map[string]any{"responses": out, "calls": calls})
}

// 끊긴 이름 바꾸기(pending_name 만 남음)를 이어받기 루프가 한 번만 끝낸다.
func TestWorkspaceOrgRenameResume(t *testing.T) {
	_, db := wsSetup(t)
	fake := base(t, "fake")
	tag := "rr" + randHex(6)
	org := "org-" + tag
	wsExec(t, db, "INSERT INTO organizations (id, name, pending_name, slug, max_concurrent_runs, container_cpu_limit, container_memory_limit_mb,"+
		" container_cpu_request, container_memory_request_mb, execution_timeout_seconds) VALUES (?, ?, ?, ?, 3, '1', 512, '0.5', 256, 3600)",
		org, "Old "+tag, "New "+tag, org)
	wsExec(t, db, "INSERT INTO projects (id, name, organization_id) VALUES (?, ?, ?)", "P-"+tag, "P-"+tag, org)
	wsWorkspaceRow(t, db, "W-"+tag, "P-"+tag, org, nil, nil, nil)
	pending := func() any {
		return wsSQL(t, db, "SELECT pending_name FROM organizations WHERE id = ?", org)[0].(wsTuple)[0]
	}
	for deadline := time.Now().Add(3 * time.Minute); pending() != nil && time.Now().Before(deadline); {
		time.Sleep(3 * time.Second)
	}
	if row := wsSQL(t, db, "SELECT name, pending_name FROM organizations WHERE id = ?", org)[0].(wsTuple); row[0] != "New "+tag || row[1] != nil {
		t.Fatalf("이어받지 않았다: %v", row)
	}
	var moves []any
	unlocked := false
	for _, c := range wsFakeList(t, fake, "/test/rename-calls") {
		raw, _ := json.Marshal(unordered(c))
		if !strings.Contains(string(raw), org) {
			continue
		}
		if ro, ok := wsField(c, "rename_org").(pyjson.Object); ok {
			moves = append(moves, ro)
		}
		if wsField(c, "unlock") == "W-"+tag && wsField(c, "run_id") == "org-rename:"+org && wsField(c, "user_id") == "system" {
			unlocked = true
		}
	}
	if len(moves) != 1 || wsField(moves[0], "old_org_name") != "Old "+tag || !unlocked {
		t.Fatalf("옮기기 %v, 풀기 %v", moves, unlocked)
	}
}

// 설계 결함 5: 끝난 이름 바꾸기가 남긴 org-rename: 잠금을 이어받기 루프가 푼다.
func TestWorkspaceOrgRenameLeftoverLock(t *testing.T) {
	_, db := wsSetup(t)
	fake := base(t, "fake")
	tag := "rl" + randHex(6)
	org := "org-" + tag
	wsExec(t, db, "INSERT INTO organizations (id, name, slug, max_concurrent_runs, container_cpu_limit, container_memory_limit_mb,"+
		" container_cpu_request, container_memory_request_mb, execution_timeout_seconds) VALUES (?, ?, ?, 3, '1', 512, '0.5', 256, 3600)", org, org, org)
	do(t, fake, jsonReq("POST", "/test/locks", []any{map[string]any{"workspace_id": "W-" + tag, "run_id": "org-rename:" + org}}))
	defer do(t, fake, jsonReq("POST", "/test/locks", []any{}))
	found := func() bool {
		for _, c := range wsFakeList(t, fake, "/test/rename-calls") {
			if wsField(c, "unlock") == "W-"+tag && wsField(c, "run_id") == "org-rename:"+org && wsField(c, "user_id") == "system" {
				return true
			}
		}
		return false
	}
	for deadline := time.Now().Add(75 * time.Second); !found() && time.Now().Before(deadline); {
		time.Sleep(2 * time.Second)
	}
	if !found() {
		t.Fatal("남은 잠금을 풀지 않았다")
	}
}
