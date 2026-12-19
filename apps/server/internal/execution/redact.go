package execution

import (
	"strings"

	"osi/internal/pyjson"
)

// 저장하는 Run 출력의 plan JSON 에서 민감 값을 가린다 (Python osi/common/plan_redact.py, 결과는 바이트까지 같다).
// `tofu show -json` 에는 sensitive 로 표시된 값도 평문으로 들어 있다. 화면이 쓰는 resource_changes·resource_drift·output_changes 는
// 남기고 민감한 칸만 바꾸며, configuration·prior_state·planned_values·variables 는 뺀다. 같은 출력에 여러 번 돌려도 결과가 같다.
// 정책 평가는 저장 전에 메모리의 원래 JSON 으로 끝난다. 저장하는 쪽만 이 함수를 거친다.

const (
	sensitiveValue   = "(sensitive value)"
	sensitiveChanged = "(sensitive value, changed)" // 가린 뒤에도 바뀐 것은 알 수 있게
)

var redactDropKeys = map[string]bool{"configuration": true, "prior_state": true, "planned_values": true, "variables": true}

// redactValue: sensitive 는 value 와 같은 모양에 민감한 칸만 true 다.
func redactValue(value, sensitive any) any {
	if sensitive == true {
		if value != nil {
			return sensitiveValue
		}
		return nil
	}
	if s, ok := sensitive.(pyjson.Object); ok {
		if v, ok := value.(pyjson.Object); ok {
			out := make(pyjson.Object, len(v))
			for i, f := range v {
				sub, _ := pyGet(s, f.Key, nil)
				out[i] = pyjson.Field{Key: f.Key, Value: redactValue(f.Value, sub)}
			}
			return out
		}
	}
	if s, ok := sensitive.([]any); ok {
		if v, ok := value.([]any); ok {
			out := make([]any, len(v))
			for i, item := range v {
				var sub any
				if i < len(s) {
					sub = s[i]
				}
				out[i] = redactValue(item, sub)
			}
			return out
		}
	}
	return value
}

func redactChange(change pyjson.Object) pyjson.Object {
	before, _ := pyGet(change, "before", nil)
	after, _ := pyGet(change, "after", nil)
	bs, _ := pyGet(change, "before_sensitive", nil)
	as, _ := pyGet(change, "after_sensitive", nil)
	hiddenBefore, hiddenAfter := redactValue(before, bs), redactValue(after, as)
	b, ok1 := before.(pyjson.Object)
	a, ok2 := after.(pyjson.Object)
	hb, ok3 := hiddenBefore.(pyjson.Object)
	ha, ok4 := hiddenAfter.(pyjson.Object)
	if ok1 && ok2 && ok3 && ok4 {
		for i, f := range ha {
			hbv, _ := pyGet(hb, f.Key, missing{})
			if _, absent := hbv.(missing); absent {
				continue
			}
			bv, _ := pyGet(b, f.Key, nil)
			av, _ := pyGet(a, f.Key, nil)
			if !pyEqual(bv, av) && pyEqual(hbv, f.Value) {
				ha[i].Value = sensitiveChanged
			}
		}
	} else if !pyEqual(before, after) && pyEqual(hiddenBefore, hiddenAfter) && hiddenAfter != nil {
		hiddenAfter = sensitiveChanged // output 처럼 값 하나가 통째로 민감한 경우
	}
	return setKey(setKey(append(pyjson.Object{}, change...), "before", hiddenBefore), "after", hiddenAfter)
}

// redactPlanJSON 은 plan 을 가린 사본이다. resource_changes 가 반복할 수 없는 값이거나 output_changes 가 dict 가 아니면
// Python 은 예외를 내 저장이 실패한다: 오류를 돌려주고 부르는 쪽이 블록 내용을 뺀다.
func redactPlanJSON(plan pyjson.Object) (pyjson.Object, error) {
	out := pyjson.Object{}
	for _, f := range plan {
		if !redactDropKeys[f.Key] {
			out = append(out, f)
		}
	}
	for i, f := range out {
		switch f.Key {
		case "resource_changes", "resource_drift":
			items, err := pyIter(orList(f.Value))
			if err != nil {
				return nil, err
			}
			list, isList := f.Value.([]any)
			if !isList {
				continue // dict·문자열을 돌면 항목이 dict 가 아니라 바뀌는 것이 없다
			}
			changed := make([]any, len(list))
			for j, rc := range items {
				changed[j] = rc
				obj, ok := rc.(pyjson.Object)
				if !ok {
					continue
				}
				change, _ := pyGet(obj, "change", nil)
				if c, ok := change.(pyjson.Object); ok {
					changed[j] = setKey(append(pyjson.Object{}, obj...), "change", redactChange(c))
				}
			}
			out[i].Value = changed
		case "output_changes":
			if !pyTruthy(f.Value) {
				continue
			}
			obj, ok := f.Value.(pyjson.Object)
			if !ok {
				return nil, errPython // .values()
			}
			changes := make(pyjson.Object, len(obj))
			for j, oc := range obj {
				changes[j] = oc
				if c, ok := oc.Value.(pyjson.Object); ok {
					changes[j].Value = redactChange(c)
				}
			}
			out[i].Value = changes
		}
	}
	return out, nil
}

// PlanJSONStart 는 Run 출력에서 plan JSON 이 시작하는 표시다 (osi db redact-plans 가 고칠 행을 고른다).
const PlanJSONStart = planJSONStart

// RedactPlanOutput 은 출력 안의 plan JSON 블록에서 민감 값을 가린다. 블록이 없으면 그대로, 읽을 수 없으면 블록 내용을 뺀다
// (화면은 로그의 "Plan: …" 줄로 요약한다).
func RedactPlanOutput(output string) string {
	start := strings.Index(output, planJSONStart)
	if start == -1 {
		return output
	}
	bodyStart := start + len(planJSONStart)
	body, tail := output[bodyStart:], ""
	if end := strings.Index(output[bodyStart:], planJSONEnd); end != -1 {
		body, tail = output[bodyStart:bodyStart+end], output[bodyStart+end:]
	}
	redacted := "\n"
	if v, err := pyjson.Loads([]byte(body)); err == nil {
		if plan, ok := v.(pyjson.Object); ok {
			if hidden, err := redactPlanJSON(plan); err == nil {
				if data, err := pyjson.Compact(hidden); err == nil {
					redacted = "\n" + string(data) + "\n"
				}
			}
		}
	}
	return output[:bodyStart] + redacted + tail
}
