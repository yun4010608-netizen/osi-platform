//go:build integration

package itest

import (
	"context"
	"database/sql"
	"regexp"
	"strings"
	"testing"
)

// execution 시험의 도우미 (parity/test_execution.py 의 _insert·_set_status·_response).

var (
	// 정책 검증 오류에 나오는 opa 임시 파일 경로
	execRegoPath = regexp.MustCompile(`/[^\s:]*opa-[^/\s]+/policy\.rego`)
	// 깨진 JSON 의 422 는 위치·메시지만 다르다 (옮기기 전 Python 판과)
	execJSONInvalid = regexp.MustCompile(`("type":"json_invalid","loc":\["body",)\d+(\],"msg":"JSON decode error","input":\{\},"ctx":\{"error":)"[^"]*"`)
)

// execInsert 는 워크스페이스 없이 Run 행만 넣는다. output·errMsg·container 가 nil 이면 NULL.
func execInsert(t *testing.T, db *sql.DB, runID, status, operation string, output, errMsg, container any) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Conn(ctx) // 외래 키 검사는 이 연결에서만 끈다
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "SET SESSION FOREIGN_KEY_CHECKS=0"); err != nil {
		t.Fatal(err)
	}
	defer conn.ExecContext(ctx, "SET SESSION FOREIGN_KEY_CHECKS=1")
	_, err = conn.ExecContext(ctx, "INSERT INTO runs (id, workspace_id, operation, status, triggered_by, is_speculative, queue_position, priority,"+
		" plan_ai_summary_status, policy_status, created_by, output, error_message, container_id)"+
		" VALUES (?, 'ws-parity', ?, ?, 'api', 0, 0, 0, 'none', 'none', 'parity', ?, ?, ?)",
		runID, operation, status, output, errMsg, container)
	if err != nil {
		t.Fatal(err)
	}
}

// execSetStatus 는 Run 상태를 바꾼다 (고루틴에서 부르므로 t 대신 오류를 돌려준다).
func execSetStatus(db *sql.DB, runID, status string) error {
	_, err := db.Exec("UPDATE runs SET status = ? WHERE id = ?", status, runID)
	return err
}

// execResponse 는 (상태 코드, 고른 헤더, 본문 문자열)이다. 실행마다 다른 tag·opa 경로·JSON 오류 위치는 자리표시로.
func execResponse(r response, tag string) []any {
	text := strings.ReplaceAll(string(r.Body), tag, "<tag>")
	text = execRegoPath.ReplaceAllString(text, "<policy.rego>")
	text = execJSONInvalid.ReplaceAllString(text, `${1}<pos>${2}"<error>"`)
	headers := map[string]any{}
	for _, k := range []string{"content-type", "cache-control", "x-accel-buffering", "allow"} {
		var v any // 없으면 None
		if vs := r.Header.Values(k); len(vs) > 0 {
			v = strings.Join(vs, ", ") // httpx 처럼 여러 값은 ", " 로 잇는다
		}
		headers[k] = v
	}
	return []any{r.Status, headers, text}
}
