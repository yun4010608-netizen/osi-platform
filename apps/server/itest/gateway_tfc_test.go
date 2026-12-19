//go:build integration

package itest

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
	"time"

	"osi/internal/pyjson"
)

// gateway TFC 호환 API /api/v2 (parity/test_gateway_tfc.py 를 옮긴 것). 가짜 백엔드에 경로별 응답을 정해 두고(/test/program)
// 응답과 "백엔드가 받은 요청"(본문 원문까지)이 Python 판 기대값과 같은지 본다. state 서비스는 gateway 가 보낸 본문을 그대로
// 저장하므로 state 업로드 본문은 바이트까지 같아야 한다. 요청 본문은 httpx 처럼 Python json.dumps 바이트로 보낸다.

const (
	gwStateGet = "/api/v1/state/ws-1"
	gwLockPath = "/api/v1/locks/ws-1/lock" // 잠금(POST)·풀기(DELETE)
	gwRunGet   = "/api/v1/runs/run_1"
	gwLogs     = "/api/v1/runs/run_1/logs"
	gwApprove  = "/api/v1/runs/run_1/approve"
	gwRuns     = "/api/v1/runs/"
	gwWsGet    = "/api/v1/workspaces/ws-1"
	gwCSV      = "/api/v2/workspaces/ws-1/current-state-version"
	gwOutputs  = "/api/v2/workspaces/ws-1/current-state-version-outputs"
	gwDownload = "/api/v2/state-versions/sv-ws-1/download"
	gwSVPost   = "/api/v2/workspaces/ws-1/state-versions"
	gwCVPost   = "/api/v2/workspaces/ws-1/configuration-versions"
	gwPlan     = "/api/v2/plans/plan-run_1"
	gwHost     = "https://gateway.example"

	// parity 의 json.dumps(STATE) 바이트
	gwStateJSON = `{"version": 4, "serial": 3, "lineage": "l-1", "z": 1.0, "a": [1e-07, 1e+16, 12345678901234567890123, -0.0], "s": "\u00e9 \u2028 <>& \u007f \"q\" \\", "outputs": {"b": {"value": "x"}, "a": {"value": null}}, "resources": []}`
	// parity 의 B64: base64(json.dumps(STATE, indent=2))
	gwStateB64Indent = "ewogICJ2ZXJzaW9uIjogNCwKICAic2VyaWFsIjogMywKICAibGluZWFnZSI6ICJsLTEiLAogICJ6IjogMS4wLAogICJhIjogWwogICAgMWUtMDcsCiAgICAxZSsxNiwKICAgIDEyMzQ1Njc4OTAxMjM0NTY3ODkwMTIzLAogICAgLTAuMAogIF0sCiAgInMiOiAiXHUwMGU5IFx1MjAyOCA8PiYgXHUwMDdmIFwicVwiIFxcIiwKICAib3V0cHV0cyI6IHsKICAgICJiIjogewogICAgICAidmFsdWUiOiAieCIKICAgIH0sCiAgICAiYSI6IHsKICAgICAgInZhbHVlIjogbnVsbAogICAgfQogIH0sCiAgInJlc291cmNlcyI6IFtdCn0="
	// parity 의 json.dumps(OUTPUTS)
	gwOutputsJSON = `{"outputs": {"s": {"value": 1, "sensitive": true}, "n": 5, "e": {}, "z": {"sensitive": "yes"}, "f": {"sensitive": 0}, "b": {"value": "x"}, "b ": {"value": [1]}}}`
)

var (
	gwState    = gwLoads(gwStateJSON).(pyjson.Object)
	gwOrg      = gwP("GET", "/api/v1/org/", 200, gwKV("slug", "acme", "name", "Acme Inc"))
	gwW        = gwKV("id", "ws-1", "name", "w1", "project_name", "p1", "locked", true)
	gwStatePut = gwP("PUT", gwStateGet, 200, gwKV("id", "v-9", "workspace_id", "ws-1", "serial", 4, "size_bytes", 5,
		"created_at", "2026-01-01T00:00:00Z"))
	gwRunPost = gwP("POST", gwRuns, 200, gwKV("run_id", "abc", "status", "pending", "created_at", "2026-01-01T00:00:00", "message", "m"))
	gwWsP1    = gwP("GET", gwWsGet, 200, gwKV("id", "ws-1", "project_name", "p1"))
)

func gwProgs(p ...pyjson.Object) []pyjson.Object { return p }

// gwSvBody 는 parity 의 sv_body(state, serial=4, **attrs).
func gwSvBody(state, serial any, attrs ...any) pyjson.Object {
	return gwKV("data", gwKV("type", "state-versions", "attributes", gwWith(gwKV("serial", serial, "state", state, "lineage", "l-1"), attrs...)))
}

// gwRunBody 는 parity 의 run_body(ws="ws-1", **attrs).
func gwRunBody(ws any, attrs ...any) pyjson.Object {
	return gwKV("data", gwKV("type", "runs", "attributes", gwKV(attrs...), "relationships",
		gwKV("workspace", gwKV("data", gwKV("type", "workspaces", "id", ws)))))
}

// gwRunResult 는 parity 의 run_result(**kw).
func gwRunResult(kw ...any) pyjson.Object {
	return gwWith(gwKV("id", "run_1", "status", "running", "operation", "plan", "workspace_id", "ws-1",
		"created_at", "2026-01-01T00:00:00", "message", "m"), kw...)
}

func gwB64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

// gwTfcEach 는 parity 의 매개변수 시험이다: 경우마다 하위 시험으로 돌려 기대값의 그 번호와 견준다.
func gwTfcEach[T any](t *testing.T, name string, cases []T, run func(t *testing.T, c *gwCase, tc T)) {
	for i, tc := range cases {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			c := gwStart(t)
			run(t, c, tc)
			c.check(name, strconv.Itoa(i))
		})
	}
}

// gwIssued 는 응답의 data.attributes 에서 gateway 가 낸 URL 의 경로다.
func gwIssued(t *testing.T, r gwResp, key string) string {
	t.Helper()
	u, ok := gwGet(gwDecoded(t, r), "data", "attributes", key).(string)
	if !ok {
		t.Fatalf("%s 가 없다 (%d): %s", key, r.status, r.body)
	}
	return strings.TrimPrefix(u, gwHost)
}

// ── 정적·조직·워크스페이스 ──

func TestGatewayTFCStaticRoutes(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, p := range []string{"/api/v2/ping", "/api/v2/", "/api/v2/organizations/acme/entitlement-set", "/api/v2/account/details"} {
		c.tfc(gw, "GET", p, nil, gwAuth(gwFresh(t, gwUser{})))
	}
	c.tfc(gw, "GET", "/api/v2/ping", nil)
	c.tfc(gw, "GET", "/api/v2/account/details", nil, gwAuth(gwFresh(t, gwUser{Email: "no-at-sign"})))
	c.tfc(gw, "GET", "/api/v2/account/details", nil, gwAuth(gwAPIToken(t, "organization")))
	c.tfc(gw, "POST", "/api/v2/ping", nil, gwAuth(gwFresh(t, gwUser{})))
	c.tfc(gw, "GET", "/api/v2/nope", nil, gwAuth(gwFresh(t, gwUser{})))
	c.check("gateway/tfc/static_routes", "")
}

func TestGatewayTFCOrganization(t *testing.T) {
	gw := base(t, "gateway")
	org := "/api/v1/org/"
	gwTfcEach(t, "gateway/tfc/organization", []pyjson.Object{gwOrg, gwP("GET", org, 500, gwKV("detail", "x")),
		gwP("GET", org, 200, nil, "raw", "nope"), gwP("GET", org, 200, []any{1}), gwP("GET", org, 200, gwKV("slug", nil))},
		func(t *testing.T, c *gwCase, program pyjson.Object) {
			for _, o := range []string{"acme", "Acme%20Inc", "nope"} {
				c.tfc(gw, "GET", "/api/v2/organizations/"+o, gwProgs(program), gwAuth(gwFresh(t, gwUser{})))
			}
		})
}

func TestGatewayTFCWorkspaceByName(t *testing.T) {
	gw := base(t, "gateway")
	const path = "/api/v2/organizations/acme/workspaces/w1"
	gwTfcEach(t, "gateway/tfc/workspace_by_name", []any{
		gwKV("workspaces", []any{gwKV("name", "x"), gwW}, "total", 2), []any{gwW}, gwW, gwKV("workspaces", []any{"s", gwW}),
		gwKV("workspaces", []any{gwW, "s"}), gwKV("workspaces", nil), gwKV("id", "ws-2", "name", "w1", "project", gwKV("name", "p2")),
		gwKV("id", "ws-3", "name", "w1"), gwKV("name", "other"), "text",
	}, func(t *testing.T, c *gwCase, listing any) {
		programs := gwProgs(gwOrg, gwP("GET", "/api/v1/workspaces/", 200, listing))
		for _, tok := range []string{gwFresh(t, gwUser{}), gwAPIToken(t, "workspace", "w1"), gwAPIToken(t, "workspace", "ws-1"),
			gwAPIToken(t, "workspace", "zz"), gwAPIToken(t, "project", "p1"), gwAPIToken(t, "project", "p2"), gwAPIToken(t, "project", "zz")} {
			c.tfc(gw, "GET", path, programs, gwAuth(tok))
		}
		c.tfc(gw, "GET", path, gwProgs(gwOrg, gwP("GET", "/api/v1/workspaces/", 404, pyjson.Object{})), gwAuth(gwFresh(t, gwUser{})))
		c.tfc(gw, "GET", "/api/v2/organizations/nope/workspaces/w1", programs, gwAuth(gwFresh(t, gwUser{})))
	})
}

// CLI 가 state push 전에 맞춰 보는 terraform-version (빈 값은 latest, 문자열이 아니면 Python 은 500).
func TestGatewayTFCWorkspaceTerraformVersion(t *testing.T) {
	gw := base(t, "gateway")
	gwTfcEach(t, "gateway/tfc/workspace_terraform_version", []any{"1.13.1", " 1.11.5\u3000\x1c", "", nil, 0, "latest", " ", 5, []any{"1.0"}},
		func(t *testing.T, c *gwCase, version any) {
			c.tfc(gw, "GET", "/api/v2/organizations/acme/workspaces/w1",
				gwProgs(gwOrg, gwP("GET", "/api/v1/workspaces/", 200, []any{gwWith(gwW, "opentofu_version", version)})), gwAuth(gwFresh(t, gwUser{})))
		})
}

// ── state ──

func TestGatewayTFCCurrentStateVersion(t *testing.T) {
	gw := base(t, "gateway")
	sg := gwStateGet
	gwTfcEach(t, "gateway/tfc/current_state_version", []pyjson.Object{
		gwP("GET", sg, 200, gwKV("serial", 3, "created_at", "2026-01-01T00:00:00", "size", 10, "version_id", "v1")),
		gwP("GET", sg, 200, gwKV("serial", 3)), gwP("GET", sg, 200, gwKV("size_bytes", 7, "created_at", nil)),
		gwP("GET", sg, 404, gwKV("detail", "nf")), gwP("GET", sg, 409, gwKV("detail", gwKV("message", "x"))), gwP("GET", sg, 409, pyjson.Object{}),
		gwP("GET", sg, 400, gwKV("detail", "bad")), gwP("GET", sg, 422, pyjson.Object{}), gwP("GET", sg, 500, nil, "raw", "oops"),
		gwP("GET", sg, 200, nil, "raw", "not json"), gwP("GET", sg, 200, []any{1}), gwP("GET", sg, 400, nil, "raw", "x"),
		gwP("GET", sg, 200, nil, "mode", "drop"),
	}, func(t *testing.T, c *gwCase, program pyjson.Object) {
		c.tfc(gw, "GET", gwCSV, gwProgs(program), gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})))
	})
}

func TestGatewayTFCCurrentStateVersionScope(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	serial := gwP("GET", gwStateGet, 200, gwKV("serial", 1))
	for _, tok := range []string{gwAPIToken(t, "workspace", "ws-1"), gwAPIToken(t, "workspace", "ws-2"), gwAPIToken(t, "project", "p1"),
		gwAPIToken(t, "project", "p2")} {
		c.tfc(gw, "GET", gwCSV, gwProgs(gwWsP1, serial), gwAuth(tok))
	}
	for _, listing := range []any{pyjson.Object{}, []any{1}, gwKV("project_name", "")} {
		c.tfc(gw, "GET", gwCSV, gwProgs(gwP("GET", gwWsGet, 200, listing), serial), gwAuth(gwAPIToken(t, "project", "p2")))
	}
	c.check("gateway/tfc/current_state_version_scope", "")
}

// cloud 블록의 tofu output: output 이름·민감 여부만 (detailed-type 이 없어 CLI 가 state 전체를 받아 값을 읽는다).
func TestGatewayTFCCurrentStateVersionOutputs(t *testing.T) {
	gw := base(t, "gateway")
	sg := gwStateGet
	gwTfcEach(t, "gateway/tfc/current_state_version_outputs", []pyjson.Object{
		gwP("GET", sg, 200, gwKV("data", gwState)), gwP("GET", sg, 200, gwKV("data", gwStateJSON)),
		gwP("GET", sg, 200, gwKV("data", gwLoads(gwOutputsJSON))),
		gwP("GET", sg, 200, gwKV("data", strings.ReplaceAll(gwOutputsJSON, `"n": 5`, `"n": 5, "n": {"sensitive": true}`))),
		gwP("GET", sg, 200, gwKV("data", "not json")), gwP("GET", sg, 200, gwKV("data", "\ufeff{}")), gwP("GET", sg, 200, gwKV("data", nil)),
		gwP("GET", sg, 200, gwKV("outputs", gwKV("top", pyjson.Object{}))), gwP("GET", sg, 200, gwKV("data", gwKV("outputs", []any{1}))),
		gwP("GET", sg, 200, gwKV("data", gwKV("outputs", nil))), gwP("GET", sg, 200, gwKV("data", []any{1})), gwP("GET", sg, 200, gwKV("data", 5)),
		gwP("GET", sg, 404, gwKV("detail", "State not found")), gwP("GET", sg, 500, pyjson.Object{}), gwP("GET", sg, 409, gwKV("detail", "c")),
		gwP("GET", sg, 400, gwKV("error", gwKV("message", "m"))), gwP("GET", sg, 200, nil, "raw", "x"), gwP("GET", sg, 200, []any{1}),
		gwP("GET", sg, 200, nil, "mode", "drop"),
	}, func(t *testing.T, c *gwCase, program pyjson.Object) {
		c.tfc(gw, "GET", gwOutputs, gwProgs(program), gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})))
	})
}

func TestGatewayTFCCurrentStateVersionOutputsScope(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	data := gwP("GET", gwStateGet, 200, gwKV("data", gwState))
	for _, tok := range []string{gwAPIToken(t, "workspace", "ws-1"), gwAPIToken(t, "workspace", "ws-2"), gwAPIToken(t, "project", "p1"),
		gwAPIToken(t, "project", "p2")} {
		c.tfc(gw, "GET", gwOutputs, gwProgs(gwWsP1, data), gwAuth(tok))
	}
	c.tfc(gw, "GET", gwOutputs, gwProgs(data)) // 토큰 없음
	c.check("gateway/tfc/current_state_version_outputs_scope", "")
}

// 예전 경로(/lock, /unlock)는 CLI 가 부르지 않는다: 없다.
func TestGatewayTFCOldLockPathsAreGone(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, p := range []string{"/api/v2/workspaces/ws-1/lock", "/api/v2/workspaces/ws-1/unlock"} {
		c.tfc(gw, "POST", p, gwProgs(gwP("POST", gwLockPath, 200, pyjson.Object{})), gwAuth(gwFresh(t, gwUser{})))
	}
	c.check("gateway/tfc/old_lock_paths_are_gone", "")
}

// gateway 가 낸 다운로드 URL 은 토큰 없이 받는다 (parity 는 두 판이 낸 URL 을 서로 바꿔 썼다: Go 판 URL 을 두 번).
func TestGatewayTFCDownloadURLsWorkAcrossImplementations(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	issued := c.tfc(gw, "GET", gwCSV, gwProgs(gwP("GET", gwStateGet, 200, gwKV("serial", 3, "created_at", "2026-01-01T00:00:00"))),
		gwAuth(gwFresh(t, gwUser{})))
	data := gwProgs(gwP("GET", gwStateGet, 200, gwKV("data", gwState)))
	url := gwIssued(t, issued, "hosted-state-download-url")
	for range 2 {
		if r := c.tfc(gw, "GET", url, data); r.status != 200 || !jsonEqual(t, gwDecoded(t, r), gwState) {
			t.Errorf("다운로드 %d %s", r.status, r.body)
		}
	}
	ts, sig := gwSigned(t, "state-download", "sv-ws-2", 300)
	c.tfc(gw, "GET", fmt.Sprintf("%s?ts=%d&sig=%s", gwDownload, ts, sig), data) // 다른 리소스의 서명 → 일반 인증 401
	c.tfc(gw, "GET", fmt.Sprintf("%s?ts=%d&sig=%s", gwDownload, time.Now().Unix()-5, sig), data)
	c.check("gateway/tfc/download_urls_work_across_implementations", "")
}

func TestGatewayTFCDownloadWithBearer(t *testing.T) {
	gw := base(t, "gateway")
	sg := gwStateGet
	gwTfcEach(t, "gateway/tfc/download_with_bearer", []pyjson.Object{
		gwP("GET", sg, 200, gwKV("data", gwState)), gwP("GET", sg, 200, gwKV("data", gwStateJSON)),
		gwP("GET", sg, 200, gwKV("data", "not json")), gwP("GET", sg, 200, gwKV("x", 1)), gwP("GET", sg, 200, gwKV("data", nil)),
		gwP("GET", sg, 404, pyjson.Object{}), gwP("GET", sg, 400, gwKV("detail", "d")), gwP("GET", sg, 500, gwKV("detail", "e")),
		gwP("GET", sg, 400, gwKV("error", gwKV("message", "m"))), gwP("GET", sg, 403, gwKV("error", gwKV("message", "m"), "detail", "d")),
		gwP("GET", sg, 400, pyjson.Object{}), gwP("GET", sg, 200, nil, "raw", "nope"), gwP("GET", sg, 200, []any{1}),
		gwP("GET", sg, 200, nil, "raw", `{"data": {"b": 1, "a": 2.50, "b": 3, "c": 1E2}}`),
	}, func(t *testing.T, c *gwCase, program pyjson.Object) {
		c.tfc(gw, "GET", gwDownload, gwProgs(program), gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})))
	})
}

func TestGatewayTFCDownloadScope(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, tok := range []string{gwAPIToken(t, "workspace", "ws-1"), gwAPIToken(t, "workspace", "ws-2")} {
		c.tfc(gw, "GET", gwDownload, gwProgs(gwP("GET", gwStateGet, 200, gwKV("data", gwState))), gwAuth(tok))
	}
	c.check("gateway/tfc/download_scope", "")
}

func TestGatewayTFCCreateStateVersion(t *testing.T) {
	gw := base(t, "gateway")
	tricky := strings.ReplaceAll(gwStateJSON, `"version": 4`, `"version": 4, "version": 5`) // 같은 키 두 번
	indent, _ := base64.StdEncoding.DecodeString(gwStateB64Indent)
	sum := md5.Sum(indent)
	md := hex.EncodeToString(sum[:])
	b64 := gwStateB64Indent
	gwTfcEach(t, "gateway/tfc/create_state_version", []any{
		gwSvBody(gwB64(gwStateJSON), 4), gwSvBody(gwB64(tricky), 4),
		gwSvBody(gwStateJSON, 4), gwSvBody(gwState, 4), gwSvBody("hello", 4), gwSvBody("aGVsbG8=", 4), gwSvBody(gwB64("\xff\xfe"), 4),
		gwSvBody(gwState, 0), gwSvBody(gwState, nil), gwSvBody(nil, 4), gwSvBody([]any{1, 2}, 4), gwSvBody(5, 4),
		gwKV("data", gwKV("attributes", gwKV("state", "e30="))), gwKV("data", gwKV("attributes", gwKV("serial", 1, "state", "\ufeff{}"))),
		gwKV("data", nil), gwKV("data", gwKV("attributes", "x")), []any{1}, pyjson.Object{}, "s",
		// tfstate 바이트 그대로 (BOM·들여쓰기도), JSON 객체가 아니면 422, MD5
		gwSvBody(gwB64("\ufeff"+gwStateJSON), 4), gwSvBody(b64, 4), gwSvBody("WzFd", 4), gwSvBody("IjEi", 4),
		gwSvBody("e30", 4), gwSvBody("e30=\n", 4), gwSvBody(" e3 0= ", 4), gwSvBody(b64, 4, "md5", md), gwSvBody(b64, 4, "md5", strings.ToUpper(md)),
		gwSvBody(b64, 4, "md5", strings.Repeat("0", 32)), gwSvBody(b64, 4, "md5", ""), gwSvBody(b64, 4, "md5", nil), gwSvBody(b64, 4, "md5", 123),
		gwSvBody(b64, 4, "md5", []any{md}), gwSvBody(b64, 4, "md5", 0),
	}, func(t *testing.T, c *gwCase, body any) {
		c.tfc(gw, "POST", gwSVPost, gwProgs(gwStatePut), gwAuth(gwFresh(t, gwUser{})), gwJSON(body))
	})
}

func TestGatewayTFCCreateStateVersionEdgeCases(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	tok := gwFresh(t, gwUser{})
	for _, content := range []string{"{", "", "\ufeff" + pyjson.Dumps(gwSvBody(gwState, 4)), "\xff"} {
		c.tfc(gw, "POST", gwSVPost, gwProgs(gwStatePut), gwAuth(tok), gwHeader("Content-Type", "application/json"), gwContent(content))
	}
	body := gwSvBody(gwState, 4)
	sg := gwStateGet
	for _, program := range []pyjson.Object{gwP("PUT", sg, 409, gwKV("detail", gwKV("lock", 1))),
		gwP("PUT", sg, 423, gwKV("detail", "Workspace is locked")), gwP("PUT", sg, 500, nil, "raw", "x"), gwP("PUT", sg, 200, pyjson.Object{}),
		gwP("PUT", sg, 200, gwKV("version_id", nil)), gwP("PUT", sg, 200, gwKV("version_id", 7, "serial", 1.5)),
		gwP("PUT", sg, 200, gwKV("created_at", "2026-01-01T00:00:00")), gwP("PUT", sg, 200, gwKV("created_at", 5, "size_bytes", nil, "serial", nil)),
		gwP("PUT", sg, 400, gwKV("error", gwKV("code", "X", "message", "m"))), gwP("PUT", sg, 409, gwKV("error", gwKV("message", "c")))} {
		c.tfc(gw, "POST", gwSVPost, gwProgs(program), gwAuth(tok), gwJSON(body))
	}
	c.tfc(gw, "POST", gwSVPost, gwProgs(gwStatePut), gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})), gwJSON(body))
	c.tfc(gw, "POST", gwSVPost, gwProgs(gwStatePut), gwAuth(gwAPIToken(t, "workspace", "ws-2")), gwJSON(body))
	c.check("gateway/tfc/create_state_version_edge_cases", "")
}

// ── 잠금 ──

func TestGatewayTFCLock(t *testing.T) {
	gw := base(t, "gateway")
	l := gwLockPath
	gwTfcEach(t, "gateway/tfc/lock", []pyjson.Object{
		gwP("POST", l, 200, gwKV("name", "w1")), gwP("POST", l, 200, pyjson.Object{}),
		gwP("POST", l, 409, gwKV("detail", gwKV("lock_info", gwKV("run_id", "run_7")))),
		gwP("POST", l, 409, gwKV("detail", gwKV("lock_info", gwKV("locked_by", "alice")))), gwP("POST", l, 409, gwKV("detail", gwKV("message", "m"))),
		gwP("POST", l, 409, gwKV("detail", gwKV("lock_info", nil))), gwP("POST", l, 409, gwKV("detail", "held")), gwP("POST", l, 409, gwKV("detail", "")),
		gwP("POST", l, 409, nil, "raw", "x"), gwP("POST", l, 409, gwKV("detail", gwKV("lock_info", "s"))), gwP("POST", l, 409, []any{1}),
		gwP("POST", l, 404, pyjson.Object{}), gwP("POST", l, 500, pyjson.Object{}), gwP("POST", l, 400, gwKV("detail", "b")),
	}, func(t *testing.T, c *gwCase, program pyjson.Object) {
		c.tfc(gw, "POST", "/api/v2/workspaces/ws-1/actions/lock", gwProgs(program), gwAuth(gwFresh(t, gwUser{})))
	})
}

func TestGatewayTFCUnlock(t *testing.T) {
	gw := base(t, "gateway")
	l := gwLockPath
	gwTfcEach(t, "gateway/tfc/unlock", []pyjson.Object{
		gwP("DELETE", l, 200, gwKV("name", "w1")), gwP("DELETE", l, 403, gwKV("detail", gwKV("lock_info", gwKV("run_id", "run_7")))),
		gwP("DELETE", l, 409, gwKV("detail", "held")), gwP("DELETE", l, 403, nil, "raw", "x"), gwP("DELETE", l, 404, pyjson.Object{}),
	}, func(t *testing.T, c *gwCase, program pyjson.Object) {
		c.tfc(gw, "POST", "/api/v2/workspaces/ws-1/actions/unlock", gwProgs(program), gwAuth(gwFresh(t, gwUser{})))
	})
}

func TestGatewayTFCLockOwnerAndRoles(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	ok := gwProgs(gwP("POST", gwLockPath, 200, gwKV("name", "w1")), gwP("DELETE", gwLockPath, 200, pyjson.Object{}))
	for _, action := range []string{"lock", "unlock"} {
		path := "/api/v2/workspaces/ws-1/" + action
		c.tfc(gw, "POST", path, ok, gwAuth(gwUser{Roles: []string{"operator"}, Email: "mail@example.com",
			Extra: map[string]any{"name": "", "username": ""}}.token(t)))
		c.tfc(gw, "POST", path, ok, gwAuth(gwUser{Roles: []string{"operator"},
			Extra: map[string]any{"sub": "", "email": "", "name": "", "username": ""}}.token(t)))
		c.tfc(gw, "POST", path, ok, gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})))
		c.tfc(gw, "POST", path, ok, gwAuth(gwFresh(t, gwUser{Roles: []string{"administrator"}})))
		c.tfc(gw, "POST", path, ok, gwAuth(gwAPIToken(t, "workspace", "ws-2")))
	}
	c.check("gateway/tfc/lock_owner_and_roles", "")
}

// ── 설정 버전 ──

// 만들기·올리기·조회 (parity 는 판을 바꿔 가며, 상태는 Redis 에 함께).
func TestGatewayTFCConfigurationVersionsAcrossImplementations(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	// 같은 Redis 를 앞서 쓴 parity 의 cv-nope 올리기가 남긴 상태를 지운다 (없는 CV 조회를 보는 시험이다)
	gwRedis(t).Del(context.Background(), "cv_status:cv-nope")
	created := c.tfc(gw, "POST", gwCVPost, gwProgs(gwP("GET", gwWsGet, 200, gwKV("id", "ws-1"))), gwAuth(gwFresh(t, gwUser{})))
	upload := gwIssued(t, created, "upload-url")
	id, _ := gwGet(gwDecoded(t, created), "data", "id").(string)
	host := gwHeader("Host", "gateway.example")
	r := gwSend(t, gw, "PUT", upload, gwContent(strings.Repeat("tarball", 1000)), host)
	if r.status != 200 || gwGet(gwDecoded(t, r), "data", "attributes", "status") != "uploaded" {
		t.Fatalf("올리기 %d %s", r.status, r.body)
	}
	r = gwSend(t, gw, "GET", "/api/v2/configuration-versions/"+id, host, gwAuth(gwFresh(t, gwUser{})))
	if gwGet(gwDecoded(t, r), "data", "attributes", "status") != "uploaded" {
		t.Fatalf("조회 %d %s", r.status, r.body)
	}
	c.tfc(gw, "GET", "/api/v2/configuration-versions/cv-nope", nil, gwAuth(gwFresh(t, gwUser{})))
	c.tfc(gw, "GET", "/api/v2/configuration-versions/cv-nope", nil)
	c.tfc(gw, "PUT", "/api/v2/configuration-versions/cv-nope/upload?ts=1&sig=00", nil, gwContent("x"))
	c.tfc(gw, "PUT", "/api/v2/configuration-versions/cv-nope/upload", nil, gwContent("x"), gwAuth(gwFresh(t, gwUser{})))
	c.check("gateway/tfc/configuration_versions_across_implementations", "")
}

func TestGatewayTFCConfigurationVersionMissingWorkspace(t *testing.T) {
	gw := base(t, "gateway")
	gwTfcEach(t, "gateway/tfc/configuration_version_missing_workspace", []pyjson.Object{gwP("GET", gwWsGet, 404, pyjson.Object{}),
		gwP("GET", gwWsGet, 200, pyjson.Object{}), gwP("GET", gwWsGet, 200, nil, "raw", "x"), gwP("GET", gwWsGet, 200, []any{1}),
		gwP("GET", gwWsGet, 200, nil, "mode", "drop")},
		func(t *testing.T, c *gwCase, program pyjson.Object) {
			c.tfc(gw, "POST", gwCVPost, gwProgs(program), gwAuth(gwFresh(t, gwUser{})))
		})
}

func TestGatewayTFCConfigurationVersionRoles(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, tok := range []string{gwFresh(t, gwUser{Roles: []string{"viewer"}}), gwAPIToken(t, "workspace", "ws-2"), gwAPIToken(t, "project", "p2"),
		gwAPIToken(t, "project", "p1")} {
		c.tfc(gw, "POST", gwCVPost, gwProgs(gwWsP1), gwAuth(tok))
	}
	c.check("gateway/tfc/configuration_version_roles", "")
}

// ── Run ──

func TestGatewayTFCCreateRun(t *testing.T) {
	gw := base(t, "gateway")
	bodies := []any{
		gwRunBody("ws-1"), gwRunBody("ws-1", "auto-apply", true), gwRunBody("ws-1", "is-destroy", true),
		gwRunBody("ws-1", "auto-apply", "yes", "message", "x"), gwRunBody(""), gwRunBody(nil), gwRunBody(5),
		gwKV("data", gwKV("relationships", pyjson.Object{})), gwKV("data", gwKV("relationships", nil)), gwKV("data", []any{1}), []any{1},
		gwKV("data", gwKV("attributes", nil, "relationships", gwKV("workspace", gwKV("data", gwKV("id", "ws-1"))))),
	}
	// 올린 설정으로 도는 Run(CLI 원격 실행)은 거절. 비어 있으면 VCS 로 도는 보통 Run
	for _, cv := range []any{gwKV("data", gwKV("type", "configuration-versions", "id", "cv-1")), pyjson.Object{}, nil, "x", 0} {
		bodies = append(bodies, gwKV("data", gwKV("type", "runs", "relationships",
			gwKV("workspace", gwKV("data", gwKV("id", "ws-1")), "configuration-version", cv))))
	}
	bodies = append(bodies, gwKV("data", gwKV("relationships", gwKV("workspace", gwKV("data", gwKV("id", "")),
		"configuration-version", gwKV("data", gwKV("id", "cv-1"))))))
	gwTfcEach(t, "gateway/tfc/create_run", bodies, func(t *testing.T, c *gwCase, body any) {
		c.tfc(gw, "POST", "/api/v2/runs", gwProgs(gwRunPost), gwAuth(gwFresh(t, gwUser{})), gwJSON(body))
	})
}

func TestGatewayTFCCreateRunResults(t *testing.T) {
	gw := base(t, "gateway")
	gwTfcEach(t, "gateway/tfc/create_run_results", []pyjson.Object{gwKV("run_id", "run-1"),
		gwKV("run_id", "run_x", "created_at", "2026-01-01T00:00:00+09:00"), pyjson.Object{}, gwKV("run_id", nil, "status", nil, "created_at", 5)},
		func(t *testing.T, c *gwCase, result pyjson.Object) {
			c.tfc(gw, "POST", "/api/v2/runs", gwProgs(gwP("POST", gwRuns, 200, result)), gwAuth(gwFresh(t, gwUser{})), gwJSON(gwRunBody("ws-1")))
		})
}

// CLI(TFC) Run 생성도 인증한 주체를 X-Subject-User 로 넘긴다 (본문 user_id 는 비어 있다). 클라이언트 헤더는 지운다.
func TestGatewayTFCCreateRunCarriesTheAuthenticatedSubject(t *testing.T) {
	gw := base(t, "gateway")
	v, _ := gwTfcRun(t, gw, gwAllow, "POST", "/api/v2/runs", gwProgs(gwRunPost), gwAuth(gwFresh(t, gwUser{Username: "cli-op"})),
		gwHeader("X-Subject-User", "mallory"), gwJSON(gwRunBody("ws-1")))
	calls, _ := v[1].([]any)
	var posted []any
	for _, call := range calls {
		if gwGet(call, "method") == "POST" && gwGet(call, "path") == gwRuns {
			posted = append(posted, call)
		}
	}
	if len(posted) != 1 || gwGet(posted[0], "headers", "x-subject-user") != "cli-op" {
		t.Errorf("백엔드가 받은 요청 %v", calls)
	}
}

func TestGatewayTFCCreateRunErrorsAndRoles(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	programs := []pyjson.Object{gwP("POST", gwRuns, 409, gwKV("detail", "c")), gwP("POST", gwRuns, 500, pyjson.Object{}),
		gwP("POST", gwRuns, 200, nil, "raw", "x"), gwP("POST", gwRuns, 200, nil, "mode", "drop")}
	// workspace 서비스 오류 꼴 {"error": {"message"}} 의 이유를 보인다
	for _, status := range []int{400, 409, 422} {
		for _, body := range []pyjson.Object{
			gwKV("error", gwKV("code", "BAD_REQUEST", "message", "OIDC 역할 ARN 이 없습니다", "status", 400)),
			gwKV("detail", "d", "error", gwKV("message", "m")), gwKV("detail", nil, "error", gwKV("message", "m")),
			gwKV("error", gwKV("message", 5)), gwKV("error", gwKV("message", nil)), gwKV("error", "x"), gwKV("error", nil), gwKV("error", []any{}),
		} {
			programs = append(programs, gwP("POST", gwRuns, status, body))
		}
	}
	for _, program := range programs {
		c.tfc(gw, "POST", "/api/v2/runs", gwProgs(program), gwAuth(gwFresh(t, gwUser{})), gwJSON(gwRunBody("ws-1")))
	}
	for _, tok := range []string{gwFresh(t, gwUser{Roles: []string{"viewer"}}), gwAPIToken(t, "workspace", "ws-2")} {
		c.tfc(gw, "POST", "/api/v2/runs", gwProgs(gwRunPost), gwAuth(tok), gwJSON(gwRunBody("ws-1")))
	}
	c.tfc(gw, "POST", "/api/v2/runs", gwProgs(gwRunPost), gwAuth(gwFresh(t, gwUser{})), gwHeader("Content-Type", "application/json"),
		gwContent("nope"))
	c.check("gateway/tfc/create_run_errors_and_roles", "")
}

func TestGatewayTFCGetRun(t *testing.T) {
	gw := base(t, "gateway")
	var results []pyjson.Object
	for _, s := range []any{"queued", "pending", "running", "needs_confirmation", "completed", "failed", "cancelled", "weird", nil} {
		for _, op := range []string{"plan", "apply"} {
			results = append(results, gwRunResult("status", s, "operation", op))
		}
	}
	results = append(results, gwRunResult("status", "completed", "apply_output", "  \n\x1c"),
		gwRunResult("status", "completed", "apply_output", "Apply complete!"), gwRunResult("id", 5), gwRunResult("id", nil),
		gwRunResult("workspace_id", nil), pyjson.Object{})
	gwTfcEach(t, "gateway/tfc/get_run", results, func(t *testing.T, c *gwCase, result pyjson.Object) {
		c.tfc(gw, "GET", "/api/v2/runs/run_1", gwProgs(gwP("GET", gwRunGet, 200, result)), gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})))
	})
}

func TestGatewayTFCGetRunFollowsApplyRun(t *testing.T) {
	gw := base(t, "gateway")
	const apply = "/api/v1/runs/apply_1"
	var programs []pyjson.Object
	for _, s := range []string{"completed", "running", "queued", "failed", "other"} {
		programs = append(programs, gwP("GET", apply, 200, gwKV("status", s)))
	}
	programs = append(programs, gwP("GET", apply, 500, pyjson.Object{}), gwP("GET", apply, 200, nil, "raw", "x"), gwP("GET", apply, 200, []any{1}),
		gwP("GET", apply, 200, nil, "mode", "drop"))
	result := gwRunResult("status", "completed", "apply_run_id", "apply_1")
	gwTfcEach(t, "gateway/tfc/get_run_follows_apply_run", programs, func(t *testing.T, c *gwCase, program pyjson.Object) {
		c.tfc(gw, "GET", "/api/v2/runs/run_1", gwProgs(gwP("GET", gwRunGet, 200, result), program), gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})))
	})
}

func TestGatewayTFCGetRunErrorsAndScope(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, program := range []pyjson.Object{gwP("GET", gwRunGet, 404, pyjson.Object{}), gwP("GET", gwRunGet, 500, pyjson.Object{}),
		gwP("GET", gwRunGet, 200, gwRunResult("apply_output", 5)), gwP("GET", gwRunGet, 200, nil, "raw", "x"), gwP("GET", gwRunGet, 200, nil, "mode", "drop")} {
		c.tfc(gw, "GET", "/api/v2/runs/run_1", gwProgs(program), gwAuth(gwFresh(t, gwUser{})))
	}
	for _, tok := range []string{gwAPIToken(t, "workspace", "ws-1"), gwAPIToken(t, "workspace", "ws-2")} {
		c.tfc(gw, "GET", "/api/v2/runs/run_1", gwProgs(gwP("GET", gwRunGet, 200, gwRunResult())), gwAuth(tok))
	}
	c.check("gateway/tfc/get_run_errors_and_scope", "")
}

func TestGatewayTFCGetPlan(t *testing.T) {
	gw := base(t, "gateway")
	gwTfcEach(t, "gateway/tfc/get_plan", []any{"queued", "pending", "running", "completed", "needs_confirmation", "applying", "policy_blocked",
		"failed", "cancelled", "x", nil}, func(t *testing.T, c *gwCase, status any) {
		c.tfc(gw, "GET", gwPlan, gwProgs(gwP("GET", gwRunGet, 200, gwRunResult("status", status))), gwAuth(gwFresh(t, gwUser{Roles: []string{"viewer"}})))
	})
}

func TestGatewayTFCGetPlanErrorsAndScope(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, program := range []pyjson.Object{gwP("GET", gwRunGet, 404, pyjson.Object{}), gwP("GET", gwRunGet, 503, pyjson.Object{}),
		gwP("GET", gwRunGet, 200, nil, "mode", "drop"), gwP("GET", gwRunGet, 200, nil, "raw", "x")} {
		c.tfc(gw, "GET", gwPlan, gwProgs(program), gwAuth(gwFresh(t, gwUser{})))
	}
	c.tfc(gw, "GET", gwPlan, gwProgs(gwP("GET", gwRunGet, 200, gwRunResult())), gwAuth(gwAPIToken(t, "workspace", "ws-2")))
	c.check("gateway/tfc/get_plan_errors_and_scope", "")
}

// gateway 가 낸 plan 로그 URL 은 토큰 없이 읽는다 (parity 는 두 판이 낸 URL 을 서로 바꿔 썼다: Go 판 URL 을 두 번).
func TestGatewayTFCPlanLogURLsWorkAcrossImplementations(t *testing.T) {
	gw := base(t, "gateway")
	gwTfcEach(t, "gateway/tfc/plan_log_urls_work_across_implementations", []pyjson.Object{
		gwP("GET", gwLogs, 200, gwKV("logs", "line1\nline2 한글\n")), gwP("GET", gwLogs, 200, gwKV("logs", "", "stdout", "out")),
		gwP("GET", gwLogs, 200, pyjson.Object{}), gwP("GET", gwLogs, 404, nil, "raw", "nope 한글"), gwP("GET", gwLogs, 500, gwKV("detail", "x")),
		gwP("GET", gwLogs, 200, nil, "raw", "x"), gwP("GET", gwLogs, 200, gwKV("logs", 5)), gwP("GET", gwLogs, 200, gwKV("logs", nil, "stdout", nil)),
		gwP("GET", gwLogs, 200, nil, "mode", "drop"),
	}, func(t *testing.T, c *gwCase, program pyjson.Object) {
		issued := c.tfc(gw, "GET", gwPlan, gwProgs(gwP("GET", gwRunGet, 200, gwRunResult())), gwAuth(gwFresh(t, gwUser{})))
		url := gwIssued(t, issued, "log-read-url")
		for range 2 {
			for _, q := range []string{"", "?offset=0&limit=65536", "?offset=3", "?offset=-2", "?limit=2", "?offset=1&offset=4", "?offset=x", "?offset="} {
				c.tfc(gw, "GET", url+q, gwProgs(program))
			}
		}
	})
}

func TestGatewayTFCPlanLogSignature(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	ts, sig := gwSigned(t, "plan-log", "plan-run_2", 300)
	logs := gwProgs(gwP("GET", gwLogs, 200, gwKV("logs", "x")))
	for _, p := range []string{fmt.Sprintf("%s/log/%d-%s", gwPlan, ts, sig), gwPlan + "/log/garbage", fmt.Sprintf("%s/log/%d", gwPlan, ts)} {
		c.tfc(gw, "GET", p, logs)
		c.tfc(gw, "GET", p, logs, gwAuth(gwFresh(t, gwUser{})))
	}
	c.check("gateway/tfc/plan_log_signature", "")
}

func TestGatewayTFCApply(t *testing.T) {
	gw := base(t, "gateway")
	a := gwApprove
	gwTfcEach(t, "gateway/tfc/apply", []pyjson.Object{
		gwP("POST", a, 200, pyjson.Object{}), gwP("POST", a, 202, gwKV("approvals", 1, "required_approvals", 2)), gwP("POST", a, 202, pyjson.Object{}),
		gwP("POST", a, 202, nil, "raw", "x"), gwP("POST", a, 409, gwKV("detail", "x")), gwP("POST", a, 403, gwKV("detail", gwKV("m", 1))),
		gwP("POST", a, 500, nil, "raw", "x"), gwP("POST", a, 400, gwKV("error", gwKV("message", "m"))),
		gwP("POST", a, 409, gwKV("error", gwKV("message", 1))), gwP("POST", a, 400, []any{1}), gwP("POST", a, 200, nil, "mode", "drop"),
	}, func(t *testing.T, c *gwCase, program pyjson.Object) {
		c.tfc(gw, "POST", "/api/v2/runs/run_1/actions/apply", gwProgs(program),
			gwAuth(gwFresh(t, gwUser{Teams: []string{"t-2", "t-1"}, AdminTeams: []string{"t-3"}})))
	})
}

func TestGatewayTFCApplyRoles(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	for _, tok := range []string{gwFresh(t, gwUser{Roles: []string{"viewer"}}), gwAPIToken(t, "workspace", "ws-2")} {
		c.tfc(gw, "POST", "/api/v2/runs/run_1/actions/apply", gwProgs(gwP("POST", gwApprove, 200, pyjson.Object{})), gwAuth(tok))
	}
	c.check("gateway/tfc/apply_roles", "")
}

// ── 팀 강제 · 닿지 않는 백엔드 · 시간 초과 ──

func TestGatewayTFCTeamEnforcement(t *testing.T) {
	cases := []struct {
		method, path string
		programs     []pyjson.Object
		body         any
	}{
		{"GET", gwCSV, gwProgs(gwP("GET", gwStateGet, 200, gwKV("serial", 1))), nil},
		{"GET", gwDownload, gwProgs(gwP("GET", gwStateGet, 200, gwKV("data", gwState))), nil},
		{"GET", gwOutputs, gwProgs(gwP("GET", gwStateGet, 200, gwKV("data", gwState))), nil},
		{"POST", gwSVPost, gwProgs(gwStatePut), gwSvBody(gwState, 4)},
		{"POST", "/api/v2/workspaces/ws-1/actions/lock", gwProgs(gwP("POST", gwLockPath, 200, pyjson.Object{})), nil},
		{"POST", "/api/v2/workspaces/ws-1/actions/unlock", gwProgs(gwP("DELETE", gwLockPath, 200, pyjson.Object{})), nil},
		{"POST", gwCVPost, gwProgs(gwP("GET", gwWsGet, 200, gwKV("id", "ws-1"))), nil},
		{"POST", "/api/v2/runs", gwProgs(gwRunPost), gwRunBody("ws-1")},
		{"POST", "/api/v2/runs", gwProgs(gwRunPost), gwRunBody("ws-1", "auto-apply", true)},
		{"GET", "/api/v2/runs/run_1", gwProgs(gwP("GET", gwRunGet, 200, gwRunResult())), nil},
		{"GET", gwPlan, gwProgs(gwP("GET", gwRunGet, 200, gwRunResult())), nil},
		{"POST", "/api/v2/runs/run_1/actions/apply", gwProgs(gwP("POST", gwApprove, 200, pyjson.Object{})), nil},
	}
	decisions := []struct {
		name string
		body pyjson.Object
	}{
		{"deny", gwKV("allow", false, "reason", "no_team_grant", "effective_permissions", []any{"read"})},
		{"allow", gwAllow},
		{"not_found", gwKV("allow", false, "reason", "not_found", "effective_permissions", []any{})},
		{"error500", gwKV("status", 500)},
	}
	for di, d := range decisions {
		for mi, mode := range []string{"enforce", "fail_open", "shadow"} {
			t.Run(mode+"-"+d.name, func(t *testing.T) {
				gw, c := base(t, gwTeam[mode]), gwStart(t)
				c.authz = d.body
				for _, role := range []string{"operator", "viewer", "administrator"} {
					tok := gwFresh(t, gwUser{Roles: []string{role}, Teams: []string{"t-1"}}) // 사람마다 새 이메일: 판정 캐시(15초)가 섞이지 않는다
					for _, tc := range cases {
						opts := []gwOpt{gwAuth(tok)}
						if tc.body != nil {
							opts = append(opts, gwJSON(tc.body))
						}
						c.tfc(gw, tc.method, tc.path, tc.programs, opts...)
					}
				}
				c.check("gateway/tfc/team_enforcement", fmt.Sprintf("%d-%d", di, mi))
			})
		}
	}
}

func TestGatewayTFCUnreachableBackends(t *testing.T) {
	dead, c := base(t, "gateway_33"), gwStart(t) // state·lock·execution·workspace 주소가 닫힌 포트
	ts, sig := gwSigned(t, "plan-log", "plan-run_1", 300)
	for _, tc := range []struct {
		method, path string
		body         any
	}{
		{"GET", gwCSV, nil}, {"GET", gwPlan, nil}, {"GET", gwOutputs, nil}, {"GET", "/api/v2/organizations/acme", nil},
		{"GET", "/api/v2/organizations/acme/workspaces/w1", nil}, {"POST", gwCVPost, nil}, {"POST", "/api/v2/runs", gwRunBody("ws-1")},
		{"POST", "/api/v2/runs/run_1/actions/apply", nil}, {"POST", "/api/v2/workspaces/ws-1/actions/lock", nil},
		{"GET", fmt.Sprintf("%s/log/%d-%s", gwPlan, ts, sig), nil}, {"GET", "/api/v2/runs/run_1", nil}, {"GET", gwWsGet, nil},
	} {
		opts := []gwOpt{gwAuth(gwFresh(t, gwUser{}))}
		if tc.body != nil {
			opts = append(opts, gwJSON(tc.body))
		}
		c.tfc(dead, tc.method, tc.path, nil, opts...)
	}
	c.tfc(dead, "GET", gwCSV, nil, gwAuth(gwAPIToken(t, "project", "p1")))
	c.check("gateway/tfc/unreachable_backends", "")
}

func TestGatewayTFCBackendTimeout(t *testing.T) {
	gw, c := base(t, "gateway"), gwStart(t)
	sleep := gwProgs(gwP("GET", gwStateGet, 200, pyjson.Object{}, "mode", "sleep"))
	c.tfc(gw, "GET", gwCSV, sleep, gwAuth(gwFresh(t, gwUser{})))
	c.tfc(gw, "GET", gwOutputs, sleep, gwAuth(gwFresh(t, gwUser{})))
	c.check("gateway/tfc/backend_timeout", "")
}

// 이 파일의 STATE 가 Python json.dumps 와 같은 바이트로 다시 써진다 (요청 본문이 Python 판과 같아야 한다).
func TestGatewayTFCStateBytes(t *testing.T) {
	if got := pyjson.Dumps(gwState); got != gwStateJSON {
		t.Fatalf("STATE 를 다시 쓴 바이트가 다르다\n%s\n%s", got, gwStateJSON)
	}
	if a, _ := gwGet(gwState, "a").([]any); len(a) != 4 || !math.Signbit(a[3].(float64)) {
		t.Fatalf("-0.0 이 아니다: %v", a)
	}
}
