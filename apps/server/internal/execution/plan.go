package execution

import (
	"regexp"
	"sort"
	"strings"

	"osi/internal/pyjson"
)

// OpenTofu plan 출력 파서 (Python execution/services/plan_parser.py).
// stdout 의 plan 요약·리소스 변경을 읽고, plan 스크립트가 찍은 마커 사이의 `tofu show -json` 을 떼어 낸다.

const (
	planJSONStart = "___PLAN_JSON_START___"
	planJSONEnd   = "___PLAN_JSON_END___"
)

// AttributeChange·ResourceChange·PlanSummary 는 Python dataclass 와 같은 모양이다.
// 주소·이름·값은 plan JSON 에 든 그대로(문자열이 아닐 수도 있다) 둔다.
type AttributeChange struct {
	Attribute  string
	OldValue   any
	NewValue   any
	Sensitive  bool
	IsComputed bool
}

type ResourceChange struct {
	Address, Type, Name any
	Action              string
	AttributeChanges    []AttributeChange
}

type PlanSummary struct {
	Additions, Changes, Destructions int
	Resources                        []ResourceChange
	HasOutputChanges                 bool
}

// Object 는 dataclasses.asdict(summary) 다.
func (p PlanSummary) Object() pyjson.Object {
	resources := make([]any, len(p.Resources))
	for i, r := range p.Resources {
		attrs := make([]any, len(r.AttributeChanges))
		for j, a := range r.AttributeChanges {
			attrs[j] = pyjson.KV("attribute", a.Attribute, "old_value", a.OldValue, "new_value", a.NewValue,
				"is_sensitive", a.Sensitive, "is_computed", a.IsComputed)
		}
		resources[i] = pyjson.KV("address", r.Address, "type", r.Type, "name", r.Name, "action", r.Action, "attribute_changes", attrs)
	}
	return pyjson.KV("additions", p.Additions, "changes", p.Changes, "destructions", p.Destructions,
		"resources", resources, "has_output_changes", p.HasOutputChanges)
}

var (
	resourceLineRE = regexp.MustCompile(`^[` + pyWS + `]*#[` + pyWS + `]+([^` + pyWS + `]+)[` + pyWS + `]+will be (created|updated|destroyed)` +
		`|^[` + pyWS + `]*#[` + pyWS + `]+([^` + pyWS + `]+)[` + pyWS + `]+must be (replaced)`)
	summaryRE = regexp.MustCompile(`Plan:[` + pyWS + `]+(\p{Nd}+)[` + pyWS + `]+to add,[` + pyWS + `]+(\p{Nd}+)[` + pyWS +
		`]+to change,[` + pyWS + `]+(\p{Nd}+)[` + pyWS + `]+to destroy`)
	textActions = map[string]string{"created": "create", "updated": "update", "destroyed": "delete", "replaced": "replace"}
)

func splitAddress(address string) (string, string) {
	if i := strings.LastIndex(address, "."); i >= 0 {
		return address[:i], address[i+1:]
	}
	return address, ""
}

// ParsePlanOutput 은 plan 텍스트 출력에서 요약을 읽는다. plan 출력이 아니면 nil.
func ParsePlanOutput(stdout string) *PlanSummary {
	if stdout == "" {
		return nil
	}
	var p PlanSummary
	found := false
	for _, line := range pySplitLines(stdout) {
		if m := resourceLineRE.FindStringSubmatch(line); m != nil {
			addr, action := m[1], m[2]
			if addr == "" {
				addr, action = m[3], m[4]
			}
			rtype, rname := splitAddress(addr)
			p.Resources = append(p.Resources, ResourceChange{Address: addr, Type: rtype, Name: rname, Action: textActions[action]})
			continue
		}
		if m := summaryRE.FindStringSubmatch(line); m != nil {
			p.Additions, p.Changes, p.Destructions = pyAtoi(m[1]), pyAtoi(m[2]), pyAtoi(m[3])
			found = true
			continue
		}
		if strings.Contains(line, "Changes to Outputs:") {
			p.HasOutputChanges = true
			found = true
			continue
		}
		if strings.Contains(line, "No changes.") || strings.Contains(line, "Your infrastructure matches") {
			found = true
		}
	}
	if !found && len(p.Resources) == 0 {
		return nil
	}
	return &p
}

// ExtractPlanJSON 은 stdout 에서 plan JSON 블록을 떼어 (로그 텍스트, JSON) 을 준다. 블록이 없으면 JSON 은 nil.
func ExtractPlanJSON(stdout string) (string, *string) {
	start := strings.Index(stdout, planJSONStart)
	if start == -1 {
		return stdout, nil
	}
	end := strings.Index(stdout[start:], planJSONEnd)
	if end == -1 {
		return pyRstrip(stdout[:start]), nil
	}
	body := pyStrip(stdout[start+len(planJSONStart) : start+end])
	return pyRstrip(stdout[:start]), &body
}

// hasSensitive: *_sensitive 는 값과 같은 모양에 민감한 칸만 true 다. 안쪽 어딘가가 민감해도 속성을 민감으로 본다.
func hasSensitive(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case pyjson.Object:
		for _, f := range x {
			if hasSensitive(f.Value) {
				return true
			}
		}
	case []any:
		for _, item := range x {
			if hasSensitive(item) {
				return true
			}
		}
	}
	return false
}

// orEmpty 는 `v or {}` 뒤에 dict 로 쓰는 값이다. 참인데 dict 가 아니면 Python 은 그 값을 쓰다가 예외를 낸다.
func orEmpty(v any) (pyjson.Object, bool) {
	if !pyTruthy(v) {
		return pyjson.Object{}, true
	}
	obj, ok := v.(pyjson.Object)
	return obj, ok
}

func diffAttributes(change any) ([]AttributeChange, error) {
	get := func(key string) any { v, _ := pyGet(change, key, nil); return v }
	before, ok1 := orEmpty(get("before"))
	after, ok2 := orEmpty(get("after"))
	if !ok1 || !ok2 {
		return nil, errPython // before.keys() / after.keys()
	}
	afterUnknown := get("after_unknown")
	if !pyTruthy(afterUnknown) {
		afterUnknown = pyjson.Object{}
	}
	beforeSensitive, afterSensitive := get("before_sensitive"), get("after_sensitive")
	beforeSens, _ := beforeSensitive.(pyjson.Object)
	afterSens, _ := afterSensitive.(pyjson.Object)
	allSensitive := beforeSensitive == true || afterSensitive == true

	keySet := map[string]bool{}
	for _, f := range before {
		keySet[f.Key] = true
	}
	for _, f := range after {
		keySet[f.Key] = true
	}
	keys := make([]string, 0, len(keySet))
	for k := range keySet {
		keys = append(keys, k)
	}
	sort.Strings(keys) // UTF-8 바이트 순 = Python 의 코드 포인트 순

	var changes []AttributeChange
	for _, key := range keys {
		oldVal, _ := pyGet(before, key, nil)
		newVal, _ := pyGet(after, key, nil)
		unknown, err := pyGet(afterUnknown, key, false)
		if err != nil {
			return nil, err
		}
		computed := unknown == true
		bs, _ := pyGet(beforeSens, key, nil)
		as, _ := pyGet(afterSens, key, nil)
		sensitive := allSensitive || hasSensitive(bs) || hasSensitive(as)
		if computed {
			newVal = "(known after apply)"
		}
		if computed || !pyEqual(oldVal, newVal) {
			changes = append(changes, AttributeChange{Attribute: key, OldValue: oldVal, NewValue: newVal, Sensitive: sensitive, IsComputed: computed})
		}
	}
	return changes, nil
}

// listIs 는 v == [want] 다.
func listIs(v any, want string) bool {
	list, ok := v.([]any)
	return ok && len(list) == 1 && list[0] == want
}

// isReplace 는 set(actions) == {"delete", "create"} 다. 해시할 수 없는 항목(list·dict)이나 반복할 수 없는 값이면 TypeError.
func isReplace(actions any) (bool, error) {
	items, err := pyIter(actions)
	if err != nil {
		return false, err
	}
	seen := map[string]bool{}
	other := false
	for _, item := range items {
		switch x := item.(type) {
		case []any, pyjson.Object:
			return false, errPython
		case string:
			if x == "delete" || x == "create" {
				seen[x] = true
				continue
			}
		}
		other = true
	}
	return !other && len(seen) == 2, nil
}

// ParsePlanJSON 은 `tofu show -json` 을 읽는다. JSON 이 아니거나 바뀐 것이 없으면 nil, Python 이 예외를 낼 모양이면 오류.
// shortcut: NaN·Infinity 표기는 JSON 이 아닌 것으로 본다 (Python 은 받는다). OpenTofu 는 쓰지 않는다.
func ParsePlanJSON(text string) (*PlanSummary, error) {
	plan, err := pyjson.Loads([]byte(text))
	if err != nil {
		return nil, nil
	}
	resourceChanges, err := pyGet(plan, "resource_changes", []any{})
	if err != nil {
		return nil, err
	}
	outputChanges, _ := pyGet(plan, "output_changes", pyjson.Object{})

	var p PlanSummary
	if pyTruthy(outputChanges) {
		obj, ok := outputChanges.(pyjson.Object)
		if !ok {
			return nil, errPython // .items()
		}
		for _, f := range obj {
			actions, err := pyGet(f.Value, "actions", []any{})
			if err != nil {
				return nil, err
			}
			if pyTruthy(actions) && !listIs(actions, "no-op") {
				p.HasOutputChanges = true
				break
			}
		}
	}
	if !pyTruthy(resourceChanges) && !p.HasOutputChanges {
		return nil, nil
	}
	items, err := pyIter(resourceChanges)
	if err != nil {
		return nil, err
	}
	for _, rc := range items {
		change, err := pyGet(rc, "change", pyjson.Object{})
		if err != nil {
			return nil, err
		}
		actions, err := pyGet(change, "actions", []any{})
		if err != nil {
			return nil, err
		}
		var action string
		switch {
		case listIs(actions, "no-op") || listIs(actions, "read"):
			continue
		case listIs(actions, "create"):
			action = "create"
			p.Additions++
		case listIs(actions, "update"):
			action = "update"
			p.Changes++
		case listIs(actions, "delete"):
			action = "delete"
			p.Destructions++
		default:
			replace, err := isReplace(actions)
			if err != nil {
				return nil, err
			}
			if replace {
				action = "replace"
				p.Additions++
				p.Destructions++
			} else {
				action = "update"
				p.Changes++
			}
		}
		address, _ := pyGet(rc, "address", "")
		rtype, _ := pyGet(rc, "type", "")
		rname, _ := pyGet(rc, "name", "")
		attrs, err := diffAttributes(change)
		if err != nil {
			return nil, err
		}
		p.Resources = append(p.Resources, ResourceChange{Address: address, Type: rtype, Name: rname, Action: action, AttributeChanges: attrs})
	}
	return &p, nil
}

// ParsePlan 은 Python 이 plan 결과를 읽는 순서다: JSON 블록을 먼저, 읽지 못하면 텍스트로.
// Python 이 JSON 을 읽다 예외를 내면 텍스트로 넘어가지 않고 nil 이다 (호출하는 쪽이 0건으로 본다).
func ParsePlan(stdout string) (*PlanSummary, error) {
	if stdout == "" {
		return nil, nil
	}
	_, body := ExtractPlanJSON(stdout)
	if body != nil && *body != "" {
		p, err := ParsePlanJSON(*body)
		if err != nil || p != nil {
			return p, err
		}
	}
	return ParsePlanOutput(stdout), nil
}
