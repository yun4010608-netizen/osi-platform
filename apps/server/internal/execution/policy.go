package execution

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"osi/internal/pyjson"
)

// 정책(OPA/Rego) 검증·평가 (Python execution/services/policy_evaluator.py).
//
// 이미지에 든 opa 바이너리를 서버 프로세스에서 돌린다. 입력은 `tofu show -json` 의 plan JSON.
// 규약: package osi.policy, 위반 규칙 deny[msg] (문자열 집합), 쿼리 data.osi.policy.deny.
// mandatory 정책의 위반·평가 오류는 차단(blocked), advisory 는 경고(warned).
//
// 샌드박스: 정책은 plan JSON 만 보고 판단한다. opa 는 서버와 같은 컨테이너에서 돌아서, 네트워크·프로세스 환경에 닿는
// 내장 함수를 두면 정책 하나로 서버 안 토큰 발급기(127.0.0.1)를 부르거나 환경 변수의 비밀값을 deny 메시지로 빼낼 수 있다.
// 그래서 그런 함수를 뺀 capabilities 로 검증·평가하고(없는 함수는 컴파일 오류), 환경 변수도 PATH 만 넘긴다.

const policyQuery = "data.osi.policy.deny"

// OPA 1.x 는 Rego v1 문법만 받는다. 이미 저장된 정책은 OPA 0.x(v0 문법)로 검증했으므로 v0 호환 모드로 읽는다.
const opaCompatFlag = "--v0-compatible"

// deniedBuiltins 는 정책에서 쓰지 못하게 하는 내장 함수다: 네트워크, 프로세스 환경, 인증서 체인 검증.
var deniedBuiltins = map[string]bool{
	"http.send":          true,
	"net.lookup_ip_addr": true,
	"opa.runtime":        true,
	"crypto.x509.parse_and_verify_certificates":              true,
	"crypto.x509.parse_and_verify_certificates_with_options": true,
}

// packageRE 는 v1 패키지 규약이다 (끝의 \b 는 packageOK 가 Python 처럼 유니코드 단어 글자로 본다).
var packageRE = regexp.MustCompile(`(?m)^[` + pyWS + `]*package[` + pyWS + `]+osi\.policy`)

func packageOK(rego string) bool {
	for _, m := range packageRE.FindAllStringIndex(rego, -1) {
		r, _ := utf8.DecodeRuneInString(rego[m[1]:])
		if m[1] == len(rego) || !(unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_') {
			return true
		}
	}
	return false
}

// Policy 는 평가할 정책 하나다 (workspace 서비스의 유효 정책 목록 항목).
type Policy struct {
	ID, Name, Rego, EnforcementLevel string
	Enabled                          bool
}

type PolicyViolation struct {
	PolicyID, PolicyName, EnforcementLevel string
	Messages                               []string
	Error                                  *string // 평가 오류 (fail-closed 판단에 쓴다)
}

type PolicyCheckResult struct {
	Status     string // passed | blocked | warned
	Violations []PolicyViolation
	Evaluated  int
}

func (r PolicyCheckResult) Blocked() bool { return r.Status == "blocked" }

// Object 는 Python PolicyCheckResult.to_dict() 다.
func (r PolicyCheckResult) Object() pyjson.Object {
	violations := make([]any, len(r.Violations))
	for i, v := range r.Violations {
		messages := v.Messages
		if messages == nil {
			messages = []string{}
		}
		var e any
		if v.Error != nil {
			e = *v.Error
		}
		violations[i] = pyjson.KV("policy_id", v.PolicyID, "policy_name", v.PolicyName,
			"enforcement_level", v.EnforcementLevel, "messages", messages, "error", e)
	}
	return pyjson.KV("status", r.Status, "evaluated", r.Evaluated, "violations", violations)
}

type policyEngine struct {
	opa       string
	timeout   time.Duration
	maxOutput int

	mu       sync.Mutex
	capsPath string // 프로세스마다 한 번 만든 capabilities 파일 (인스턴스끼리 나눌 상태가 아니다)
}

type sandboxError struct{ msg string }

func (e sandboxError) Error() string { return e.msg }

var errOpaMissing = errors.New("opa 바이너리를 찾을 수 없습니다.")

// run 은 opa 를 PATH 만 넘긴 환경으로 돌린다. 시간이 넘으면 죽이고 context.DeadlineExceeded.
func (e *policyEngine) run(ctx context.Context, stdin []byte, args ...string) (int, []byte, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, e.timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.opa, args...)
	cmd.WaitDelay = time.Second // 죽인 뒤 출력 파이프를 붙든 자식이 있어도 기다리지 않는다 (Python 은 kill 뒤 바로 돌아온다)
	path, ok := os.LookupEnv("PATH")
	if !ok {
		path = "/bin:/usr/bin" // Python os.defpath
	}
	cmd.Env = []string{"PATH=" + path}
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
		return 0, nil, nil, errOpaMissing
	}
	if ctx.Err() == context.DeadlineExceeded {
		return 0, nil, nil, context.DeadlineExceeded
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return 0, nil, nil, err
	}
	return cmd.ProcessState.ExitCode(), out.Bytes(), errOut.Bytes(), nil
}

// decoded 는 bytes.decode("utf-8", errors="replace").strip() 이다.
// shortcut: 잘못된 바이트 묶음을 Python 은 최대 부분열마다, Go 는 이어진 묶음마다 U+FFFD 하나로 바꾼다. opa 출력은 UTF-8 이다.
func decoded(b []byte) string { return pyStrip(strings.ToValidUTF8(string(b), "�")) }

// restrictCapabilities 는 `opa capabilities --current` 결과에서 금지 내장 함수를 빼고 네트워크 허용 목록을 비운다.
func restrictCapabilities(caps any) (pyjson.Object, error) {
	obj, ok := caps.(pyjson.Object)
	if !ok {
		return nil, errors.New("capabilities 가 객체가 아니다")
	}
	builtins, _ := pyGet(obj, "builtins", nil)
	if !pyTruthy(builtins) {
		builtins = []any{}
	}
	items, err := pyIter(builtins)
	if err != nil {
		return nil, err
	}
	kept := []any{}
	for _, b := range items {
		name, err := pyGet(b, "name", nil)
		if err != nil {
			return nil, err
		}
		if s, ok := name.(string); !ok || !deniedBuiltins[s] {
			kept = append(kept, b)
		}
	}
	out := append(pyjson.Object{}, obj...)
	return setKey(setKey(out, "builtins", kept), "allow_net", []any{}), nil
}

// setKey 는 dict[key] = value 다: 있던 키는 그 자리에서, 없으면 끝에.
func setKey(obj pyjson.Object, key string, value any) pyjson.Object {
	for i := range obj {
		if obj[i].Key == key {
			obj[i].Value = value
			return obj
		}
	}
	return append(obj, pyjson.Field{Key: key, Value: value})
}

// ensureCapabilities 는 이 opa 바이너리에 맞는 제한 capabilities 파일을 만들어 경로를 준다.
// 바이너리가 아는 내장 함수 목록에서 빼므로 opa 를 올려도 따로 맞출 파일이 없다. 임시 디렉터리가 지워지면 다시 만든다.
func (e *policyEngine) ensureCapabilities(ctx context.Context) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.capsPath != "" {
		if _, err := os.Stat(e.capsPath); err == nil {
			return e.capsPath, nil
		}
	}
	code, out, errOut, err := e.run(ctx, nil, "capabilities", "--current")
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "", sandboxError{"opa capabilities 시간 초과"}
	case err != nil:
		return "", sandboxError{err.Error()}
	case code != 0:
		if msg := decoded(errOut); msg != "" {
			return "", sandboxError{msg}
		}
		return "", sandboxError{fmt.Sprintf("opa capabilities 실패 (rc=%d)", code)}
	}
	caps, err := pyjson.Loads(out)
	if err == nil {
		var restricted pyjson.Object
		if restricted, err = restrictCapabilities(caps); err == nil {
			dir, err := os.MkdirTemp("", "opa-caps-")
			if err != nil {
				return "", sandboxError{err.Error()}
			}
			path := filepath.Join(dir, "capabilities.json")
			if err := os.WriteFile(path, []byte(pyjson.Dumps(restricted)), 0o600); err != nil {
				return "", sandboxError{err.Error()}
			}
			e.capsPath = path
			return path, nil
		}
	}
	return "", sandboxError{"opa capabilities 출력을 읽지 못했습니다: " + err.Error()}
}

// writeRego 는 정책을 임시 디렉터리 opa-*/policy.rego 에 쓴다 (opa 오류 메시지에 이 경로가 나온다).
func writeRego(rego string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "opa-")
	if err != nil {
		return "", nil, err
	}
	path := filepath.Join(dir, "policy.rego")
	if err := os.WriteFile(path, []byte(rego), 0o600); err != nil {
		os.RemoveAll(dir)
		return "", nil, err
	}
	return path, func() { os.RemoveAll(dir) }, nil
}

// ValidateRego 는 `opa check` 로 Rego 컴파일 유효성과 패키지 규약을 본다. 유효하면 (true, nil).
func (e *policyEngine) ValidateRego(ctx context.Context, rego string) (bool, *string) {
	fail := func(msg string) (bool, *string) { return false, &msg }
	if pyStrip(rego) == "" {
		return fail("Rego 정책이 비어 있습니다.")
	}
	if !packageOK(rego) {
		return fail("정책 패키지는 반드시 `package osi.policy` 여야 합니다 (위반 규칙 deny 는 data.osi.policy.deny 로 평가됩니다).")
	}
	caps, err := e.ensureCapabilities(ctx)
	if err != nil {
		return fail("정책 샌드박스를 준비하지 못했습니다: " + err.Error())
	}
	path, cleanup, err := writeRego(rego)
	if err != nil {
		return fail(err.Error())
	}
	defer cleanup()
	code, _, errOut, err := e.run(ctx, nil, "check", opaCompatFlag, "--capabilities", caps, path)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fail("Rego 검증 시간 초과")
	case err != nil:
		return fail(err.Error())
	case code == 0:
		return true, nil
	}
	if msg := decoded(errOut); msg != "" {
		return fail(msg)
	}
	return fail("Rego 컴파일 오류")
}

// evalDeny 는 정책 하나를 plan JSON 에 대해 평가해 deny 메시지를 준다. 평가하지 못하면 오류 메시지.
func (e *policyEngine) evalDeny(ctx context.Context, rego, planJSON string) ([]string, *string) {
	fail := func(msg string) ([]string, *string) { return nil, &msg }
	caps, err := e.ensureCapabilities(ctx)
	if err != nil {
		return fail("정책 샌드박스를 준비하지 못했습니다: " + err.Error())
	}
	path, cleanup, err := writeRego(rego)
	if err != nil {
		return fail(err.Error())
	}
	defer cleanup()
	code, out, errOut, err := e.run(ctx, []byte(planJSON), "eval", opaCompatFlag, "--capabilities", caps,
		"-f", "json", "-I", "-d", path, policyQuery)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return fail("정책 평가 시간 초과")
	case err != nil:
		return fail(err.Error())
	case code != 0:
		if msg := decoded(errOut); msg != "" {
			return fail(msg)
		}
		return fail(fmt.Sprintf("opa eval 실패 (rc=%d)", code))
	case len(out) > e.maxOutput:
		return fail("정책 평가 출력이 허용 크기를 초과했습니다.")
	}
	return parseDenyOutput(out), nil
}

// parseDenyOutput 은 `opa eval -f json` 출력에서 deny 메시지를 순서대로, 겹치지 않게 뽑는다.
// shortcut: 출력이 opa 형식(객체·목록)이 아니면 Python 은 예외, 여기서는 그 부분을 건너뛴다. opa 가 쓰는 형식은 정해져 있다.
func parseDenyOutput(out []byte) []string {
	data, err := pyjson.Loads([]byte(strings.ToValidUTF8(string(out), "�")))
	if err != nil {
		return []string{}
	}
	var messages []string
	results, _ := pyGet(data, "result", nil)
	resultItems, _ := pyIter(orList(results))
	for _, res := range resultItems {
		exprs, _ := pyGet(res, "expressions", nil)
		exprItems, _ := pyIter(orList(exprs))
		for _, expr := range exprItems {
			val, _ := pyGet(expr, "value", nil)
			switch x := val.(type) {
			case []any:
				for _, m := range x {
					messages = append(messages, pyStr(m))
				}
			case pyjson.Object:
				for _, f := range x {
					messages = append(messages, pyStr(f.Value))
				}
			default:
				if pyTruthy(val) {
					messages = append(messages, pyStr(val))
				}
			}
		}
	}
	seen := map[string]bool{}
	unique := []string{}
	for _, m := range messages {
		if !seen[m] {
			seen[m] = true
			unique = append(unique, m)
		}
	}
	return unique
}

func orList(v any) any {
	if !pyTruthy(v) {
		return []any{}
	}
	return v
}

// EvaluatePolicies 는 유효 정책을 차례로 평가해 종합 상태를 낸다 (켜진 정책만).
func (e *policyEngine) EvaluatePolicies(ctx context.Context, policies []Policy, planJSON string) PolicyCheckResult {
	var result PolicyCheckResult
	blocked, warned := false, false
	for _, pol := range policies {
		if !pol.Enabled {
			continue
		}
		level := pol.EnforcementLevel
		if level == "" {
			level = "mandatory"
		}
		level = strings.ToLower(level)
		result.Evaluated++
		messages, evalErr := e.evalDeny(ctx, pol.Rego, planJSON)
		if evalErr == nil && len(messages) == 0 {
			continue
		}
		result.Violations = append(result.Violations, PolicyViolation{PolicyID: pol.ID, PolicyName: pol.Name,
			EnforcementLevel: level, Messages: messages, Error: evalErr})
		if level == "mandatory" {
			blocked = true
		} else {
			warned = true
		}
	}
	switch {
	case blocked:
		result.Status = "blocked"
	case warned:
		result.Status = "warned"
	default:
		result.Status = "passed"
	}
	return result
}
