package execution

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"osi/internal/pyjson"
)

const testRego = "package osi.policy\n\ndeny[msg] { input.x == 1; msg := \"x\" }\n"

// fakeOpa 는 하위 명령(capabilities·check·eval)마다 정한 결과를 내고, 받은 인자·환경을 기록하는 opa 다.
// 실제 opa 로 하는 확인은 TestPolicySandboxWithRealOpa 와 통합 시험(itest)이 한다.
type fakeOpa struct {
	dir string
}

func newFakeOpa(t *testing.T) (*fakeOpa, *policyEngine) {
	t.Helper()
	f := &fakeOpa{dir: t.TempDir()}
	caps := `{"builtins":[{"name":"http.send"},{"name":"count"},{"name":"opa.runtime"},{"name":"net.lookup_ip_addr"},` +
		`{"name":"crypto.x509.parse_and_verify_certificates"},{"name":"crypto.x509.parse_and_verify_certificates_with_options"},` +
		`{"name":"regex.match"}],"allow_net":null,"features":["rego_v1"]}`
	f.set("capabilities", 0, caps, "")
	f.set("check", 0, "", "")
	f.set("eval", 0, `{"result":[{"expressions":[{"value":["x"]}]}]}`, "")
	script := `#!/bin/sh
d=` + f.dir + `
printf '%s\n' "$*" >> "$d/calls"
env | sort | tr '\n' ' ' >> "$d/calls"; echo >> "$d/calls"
[ -f "$d/$1.sleep" ] && sleep "$(cat "$d/$1.sleep")"
cat "$d/$1.out"; cat "$d/$1.err" >&2
exit "$(cat "$d/$1.code")"
`
	if err := os.WriteFile(filepath.Join(f.dir, "opa"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SECRET_MYSQL_PASSWORD", "must-not-leak")
	return f, &policyEngine{opa: filepath.Join(f.dir, "opa"), timeout: 5 * time.Second, maxOutput: 1_000_000}
}

func (f *fakeOpa) set(cmd string, code int, out, errOut string) {
	os.WriteFile(filepath.Join(f.dir, cmd+".code"), []byte{byte('0' + code)}, 0o644)
	os.WriteFile(filepath.Join(f.dir, cmd+".out"), []byte(out), 0o644)
	os.WriteFile(filepath.Join(f.dir, cmd+".err"), []byte(errOut), 0o644)
}

// calls 는 (인자, 환경) 목록이다.
func (f *fakeOpa) calls(t *testing.T) [][2]string {
	data, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	var out [][2]string
	for i := 0; i+1 < len(lines); i += 2 {
		out = append(out, [2]string{lines[i], lines[i+1]})
	}
	return out
}

func subcommands(calls [][2]string) []string {
	var out []string
	for _, c := range calls {
		out = append(out, strings.Fields(c[0])[0])
	}
	return out
}

func TestRestrictCapabilitiesDropsDeniedBuiltinsAndNetwork(t *testing.T) {
	caps, _ := pyjson.Loads([]byte(`{"builtins":[{"name":"http.send"},{"name":"count"}],"allow_net":null,"features":["rego_v1"]}`))
	restricted, err := restrictCapabilities(caps)
	if err != nil {
		t.Fatal(err)
	}
	if got := pyjson.Dumps(restricted); got != `{"builtins": [{"name": "count"}], "allow_net": [], "features": ["rego_v1"]}` {
		t.Errorf("%s", got)
	}
	if pyjson.Dumps(caps) != `{"builtins": [{"name": "http.send"}, {"name": "count"}], "allow_net": null, "features": ["rego_v1"]}` {
		t.Errorf("원본을 바꿨다: %s", pyjson.Dumps(caps))
	}
}

func TestCheckAndEvalUseRestrictedCapabilitiesAndPathOnlyEnv(t *testing.T) {
	f, e := newFakeOpa(t)
	ctx := context.Background()
	if ok, msg := e.ValidateRego(ctx, testRego); !ok {
		t.Fatalf("검증 실패: %v", *msg)
	}
	result := e.EvaluatePolicies(ctx, []Policy{{ID: "p1", Name: "p", Rego: testRego, EnforcementLevel: "mandatory", Enabled: true}}, `{"x": 1}`)
	if result.Status != "blocked" || !reflect.DeepEqual(result.Violations[0].Messages, []string{"x"}) {
		t.Errorf("%+v", result)
	}
	calls := f.calls(t)
	if got := subcommands(calls); !reflect.DeepEqual(got, []string{"capabilities", "check", "eval"}) {
		t.Fatalf("%v", got)
	}
	capsPath := func(args string) string {
		fields := strings.Fields(args)
		for i, a := range fields {
			if a == "--capabilities" {
				return fields[i+1]
			}
		}
		return ""
	}
	if capsPath(calls[1][0]) == "" || capsPath(calls[1][0]) != capsPath(calls[2][0]) {
		t.Errorf("capabilities: %q %q", calls[1][0], calls[2][0])
	}
	var written struct{ Builtins []struct{ Name string } }
	data, _ := os.ReadFile(capsPath(calls[1][0]))
	json.Unmarshal(data, &written)
	for _, b := range written.Builtins {
		if deniedBuiltins[b.Name] {
			t.Errorf("금지 함수가 남았다: %s", b.Name)
		}
	}
	if len(written.Builtins) != 2 {
		t.Errorf("%s", data)
	}
	for _, c := range calls {
		for _, kv := range strings.Fields(c[1]) {
			if name, _, _ := strings.Cut(kv, "="); name != "PATH" && name != "PWD" && name != "SHLVL" && name != "_" && name != "OLDPWD" {
				t.Errorf("opa 에 넘긴 환경 변수 %s", name) // PWD·SHLVL·_ 는 sh 가 스스로 만든다
			}
		}
		if strings.Contains(c[1], "must-not-leak") {
			t.Error("비밀값이 opa 환경에 있다")
		}
	}
}

func TestCapabilitiesAreBuiltOnceAndRebuiltWhenFileIsGone(t *testing.T) {
	f, e := newFakeOpa(t)
	ctx := context.Background()
	e.ValidateRego(ctx, testRego)
	e.ValidateRego(ctx, testRego)
	count := func() int { return strings.Count(strings.Join(subcommands(f.calls(t)), " "), "capabilities") }
	if count() != 1 {
		t.Fatalf("%v", subcommands(f.calls(t)))
	}
	os.Remove(e.capsPath)
	e.ValidateRego(ctx, testRego)
	if count() != 2 {
		t.Fatalf("%v", subcommands(f.calls(t)))
	}
}

func TestSandboxFailureRejectsSaveAndBlocksMandatory(t *testing.T) {
	f, e := newFakeOpa(t)
	f.set("capabilities", 1, "", "boom")
	ctx := context.Background()
	ok, msg := e.ValidateRego(ctx, testRego)
	if ok || *msg != "정책 샌드박스를 준비하지 못했습니다: boom" {
		t.Errorf("%v %v", ok, *msg)
	}
	result := e.EvaluatePolicies(ctx, []Policy{
		{ID: "m", Name: "m", Rego: testRego, EnforcementLevel: "mandatory", Enabled: true},
		{ID: "a", Name: "a", Rego: testRego, EnforcementLevel: "ADVISORY", Enabled: true},
		{ID: "off", Name: "off", Rego: testRego, Enabled: false},
	}, `{"x": 1}`)
	if result.Status != "blocked" || result.Evaluated != 2 || len(result.Violations) != 2 {
		t.Fatalf("%+v", result)
	}
	if result.Violations[1].EnforcementLevel != "advisory" || !strings.Contains(*result.Violations[1].Error, "샌드박스") {
		t.Errorf("%+v", result.Violations[1])
	}
	sandbox := `\uc815\ucc45 \uc0cc\ub4dc\ubc15\uc2a4\ub97c \uc900\ube44\ud558\uc9c0 \ubabb\ud588\uc2b5\ub2c8\ub2e4: boom`
	want := `{"status": "blocked", "evaluated": 2, "violations": [{"policy_id": "m", "policy_name": "m", "enforcement_level": "mandatory", ` +
		`"messages": [], "error": "` + sandbox + `"}, {"policy_id": "a", "policy_name": "a", "enforcement_level": "advisory", "messages": [], ` +
		`"error": "` + sandbox + `"}]}`
	if got := pyjson.Dumps(result.Object()); got != want {
		t.Errorf("%s", got)
	}
	for _, s := range subcommands(f.calls(t)) {
		if s != "capabilities" {
			t.Errorf("샌드박스 없이 %s 를 돌렸다", s)
		}
	}
}

func TestPolicyStatuses(t *testing.T) {
	f, e := newFakeOpa(t)
	ctx := context.Background()
	advisory := []Policy{{ID: "a", Rego: testRego, EnforcementLevel: "advisory", Enabled: true}}
	if got := e.EvaluatePolicies(ctx, advisory, "{}").Status; got != "warned" {
		t.Errorf("advisory 위반: %s", got)
	}
	f.set("eval", 0, `{"result":[{"expressions":[{"value":[]}]}]}`, "")
	if got := e.EvaluatePolicies(ctx, advisory, "{}"); got.Status != "passed" || got.Violations != nil {
		t.Errorf("위반 없음: %+v", got)
	}
	f.set("eval", 2, "", "rego_type_error: x")
	if got := e.EvaluatePolicies(ctx, []Policy{{ID: "m", Rego: testRego, Enabled: true}}, "{}"); got.Status != "blocked" ||
		*got.Violations[0].Error != "rego_type_error: x" || got.Violations[0].EnforcementLevel != "mandatory" {
		t.Errorf("평가 오류: %+v", got)
	}
	f.set("eval", 0, strings.Repeat(" ", 11), "")
	e.maxOutput = 10
	if got := e.EvaluatePolicies(ctx, advisory, "{}"); *got.Violations[0].Error != "정책 평가 출력이 허용 크기를 초과했습니다." {
		t.Errorf("큰 출력: %+v", got)
	}
}

func TestValidateRegoRules(t *testing.T) {
	f, e := newFakeOpa(t)
	ctx := context.Background()
	for _, c := range []struct {
		rego string
		ok   bool
		msg  string
	}{
		{"  \n　", false, "Rego 정책이 비어 있습니다."},
		{"package other\n", false, "정책 패키지는 반드시 `package osi.policy` 여야 합니다 (위반 규칙 deny 는 data.osi.policy.deny 로 평가됩니다)."},
		{"package osi.policyé\n", false, "정책 패키지는 반드시 `package osi.policy` 여야 합니다 (위반 규칙 deny 는 data.osi.policy.deny 로 평가됩니다)."},
		{"# c\n\n  package\tosi.policy.sub\n", true, ""},
		{"x := 1\npackage osi.policy", true, ""},
	} {
		ok, msg := e.ValidateRego(ctx, c.rego)
		if ok != c.ok || (!ok && *msg != c.msg) {
			t.Errorf("%q: %v %v", c.rego, ok, msg)
		}
	}
	f.set("check", 1, "", "  1 error occurred: policy.rego:3: rego_parse_error  \n")
	if _, msg := e.ValidateRego(ctx, testRego); *msg != "1 error occurred: policy.rego:3: rego_parse_error" {
		t.Errorf("%q", *msg)
	}
	f.set("check", 1, "", "")
	if _, msg := e.ValidateRego(ctx, testRego); *msg != "Rego 컴파일 오류" {
		t.Errorf("%q", *msg)
	}
	os.WriteFile(filepath.Join(f.dir, "check.sleep"), []byte("3"), 0o644)
	e.timeout = 500 * time.Millisecond
	if _, msg := e.ValidateRego(ctx, testRego); *msg != "Rego 검증 시간 초과" {
		t.Errorf("%q", *msg)
	}
	e.opa = filepath.Join(f.dir, "nope")
	e.capsPath = ""
	if _, msg := e.ValidateRego(ctx, testRego); *msg != "정책 샌드박스를 준비하지 못했습니다: opa 바이너리를 찾을 수 없습니다." {
		t.Errorf("%q", *msg)
	}
}

func TestParseDenyOutput(t *testing.T) {
	for _, c := range []struct {
		out  string
		want []string
	}{
		{`{"result":[{"expressions":[{"value":["b","a","b"]}]},{"expressions":[{"value":["a","c"]}]}]}`, []string{"b", "a", "c"}},
		{`{"result":[{"expressions":[{"value":{"k1":"v","k2":1}}]}]}`, []string{"v", "1"}},
		{`{"result":[{"expressions":[{"value":[{"msg":"m"},true,1.5,null]}]}]}`, []string{"{'msg': 'm'}", "True", "1.5", "None"}},
		{`{"result":[{"expressions":[{"value":"one"}]}]}`, []string{"one"}},
		{`{"result":[{"expressions":[{"value":0}]}]}`, []string{}},
		{`{}`, []string{}},
		{`not json`, []string{}},
	} {
		if got := parseDenyOutput([]byte(c.out)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q", c.out, got)
		}
	}
}

// TestPolicySandboxWithRealOpa 는 실제 opa 로 샌드박스를 본다 (Python scripts/check_policy_sandbox.py 와 같은 확인).
// OSI_TEST_OPA 가 opa 경로일 때만 돈다 (CI parity 작업).
func TestPolicySandboxWithRealOpa(t *testing.T) {
	opa := os.Getenv("OSI_TEST_OPA")
	if opa == "" {
		t.Skip("OSI_TEST_OPA 가 없다")
	}
	e := &policyEngine{opa: opa, timeout: 20 * time.Second, maxOutput: 1_000_000}
	ctx := context.Background()
	probes := map[string]string{
		"http.send":          `x := http.send({"method": "get", "url": "http://127.0.0.1:8006/health"})`,
		"net.lookup_ip_addr": `x := net.lookup_ip_addr("localhost")`,
		"opa.runtime":        "x := opa.runtime()",
		"crypto.x509.parse_and_verify_certificates":              `x := crypto.x509.parse_and_verify_certificates("")`,
		"crypto.x509.parse_and_verify_certificates_with_options": `x := crypto.x509.parse_and_verify_certificates_with_options("", {})`,
	}
	if len(probes) != len(deniedBuiltins) {
		t.Fatalf("시험 목록과 금지 목록이 다르다")
	}
	starters, _ := filepath.Glob("../../../../policies/*.rego")
	if len(starters) == 0 {
		t.Fatal("스타터 정책이 없다")
	}
	for _, path := range starters {
		rego, _ := os.ReadFile(path)
		if ok, msg := e.ValidateRego(ctx, string(rego)); !ok {
			t.Errorf("스타터 정책 컴파일 실패 %s: %s", path, *msg)
		}
	}
	for name, rule := range probes {
		if !deniedBuiltins[name] {
			t.Errorf("금지 목록에 없는 시험 %s", name)
		}
		rego := "package osi.policy\n\n" + rule + "\n"
		if ok, _ := e.ValidateRego(ctx, rego); ok {
			t.Errorf("금지 함수가 저장 검증을 통과했다: %s", name)
		}
		stored := e.EvaluatePolicies(ctx, []Policy{{ID: name, Name: name, Rego: rego, EnforcementLevel: "mandatory", Enabled: true}}, "{}")
		if stored.Status != "blocked" || stored.Violations[0].Error == nil {
			t.Errorf("금지 함수를 쓰는 저장된 정책이 평가를 통과했다: %s %+v", name, stored)
		}
	}
	deny := "package osi.policy\n\nimport rego.v1\n\ndeny contains \"x is 1\" if input.x == 1\n"
	plain := e.EvaluatePolicies(ctx, []Policy{{ID: "plain", Name: "plain", Rego: deny, EnforcementLevel: "mandatory", Enabled: true}}, `{"x": 1}`)
	if plain.Status != "blocked" || !reflect.DeepEqual(plain.Violations[0].Messages, []string{"x is 1"}) {
		t.Errorf("평범한 정책: %+v", plain)
	}
	v0 := "package osi.policy\n\ndeny[msg] { input.x == 1; msg := \"v0\" }\n"
	if got := e.EvaluatePolicies(ctx, []Policy{{ID: "v0", Rego: v0, EnforcementLevel: "advisory", Enabled: true}}, `{"x": 1}`); got.Status != "warned" ||
		!reflect.DeepEqual(got.Violations[0].Messages, []string{"v0"}) {
		t.Errorf("v0 문법 정책: %+v", got)
	}
}
