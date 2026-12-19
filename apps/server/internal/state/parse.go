package state

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// decode 는 Python json.loads 처럼 읽는다. 깨진 JSON 이면 ok=false (Python 이 JSONDecodeError 로 넘어가는 경우).
func decode(data []byte) (v any, ok bool) {
	if !utf8.Valid(data) {
		return nil, false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil || dec.More() {
		return nil, false
	}
	return v, true
}

var errNotObject = errors.New("상태 JSON 이 객체가 아니다")

// serialLineage 는 Python _parse_state_json 과 pydantic int|None·str|None 검증이다.
// 깨진 JSON 은 (nil, nil), 객체가 아니거나 형식이 맞지 않으면 오류(Python 에서 500)다.
func serialLineage(data []byte) (*int64, *string, error) {
	top, ok := decode(data)
	if !ok {
		return nil, nil, nil
	}
	obj, ok := top.(map[string]any)
	if !ok {
		return nil, nil, errNotObject
	}
	var serial *int64
	switch v := obj["serial"].(type) {
	case nil:
	case json.Number:
		n, err := integer(string(v))
		if err != nil {
			return nil, nil, err
		}
		serial = &n
	case string:
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		if err != nil {
			return nil, nil, err
		}
		serial = &n
	default:
		return nil, nil, errors.New("serial 이 정수가 아니다")
	}
	var lineage *string
	switch v := obj["lineage"].(type) {
	case nil:
	case string:
		lineage = &v
	default:
		return nil, nil, errors.New("lineage 가 문자열이 아니다")
	}
	return serial, lineage, nil
}

// integer 는 pydantic lax int 다: 5 와 5.0 은 되고 5.5 는 안 된다.
func integer(s string) (int64, error) {
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return n, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f != math.Trunc(f) {
		return 0, errors.New("serial 이 정수가 아니다")
	}
	return int64(f), nil
}

// resource 는 상태 파일의 managed 리소스 하나다. attributes 는 받은 JSON 그대로 둔다 (키 순서를 지킨다).
type resource struct {
	address, typ, name, provider string
	attributes                   json.RawMessage
}

// resources 는 Python get_resources · _extract_resources 와 같은 규칙으로 managed 리소스를 꺼낸다.
// data 블록(mode != managed)은 뺀다. 형식이 Python 에서 예외가 나는 꼴이면 오류다.
func resources(data []byte) ([]resource, bool, error) {
	if _, ok := decode(data); !ok {
		return nil, false, nil
	}
	var top any
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, false, nil
	}
	if _, ok := top.(map[string]any); !ok {
		return nil, true, errNotObject
	}
	var state struct {
		Resources *[]json.RawMessage `json:"resources"`
	}
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, true, err
	}
	var out []resource
	if state.Resources == nil {
		return out, true, nil
	}
	for _, raw := range *state.Resources {
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
			return nil, true, errors.New("리소스가 객체가 아니다")
		}
		if mode, ok := fields["mode"]; ok && string(mode) != `"managed"` {
			continue
		}
		r := resource{attributes: json.RawMessage(`{}`)}
		for k, dst := range map[string]*string{"type": &r.typ, "name": &r.name, "provider": &r.provider} {
			if v, ok := fields[k]; ok {
				if err := json.Unmarshal(v, dst); err != nil || string(v) == "null" {
					return nil, true, errors.New(k + " 가 문자열이 아니다")
				}
			}
		}
		r.address = r.name
		if r.typ != "" {
			r.address = r.typ + "." + r.name
		}
		if inst, ok := fields["instances"]; ok {
			var instances []map[string]json.RawMessage
			if err := json.Unmarshal(inst, &instances); err != nil {
				return nil, true, errors.New("instances 가 목록이 아니다")
			}
			if len(instances) > 0 {
				if instances[0] == nil {
					return nil, true, errors.New("instance 가 객체가 아니다")
				}
				if attrs, ok := instances[0]["attributes"]; ok {
					r.attributes = attrs
				}
			}
		}
		out = append(out, r)
	}
	return out, true, nil
}

// diffChange 는 Python ResourceChange 다.
type diffChange struct {
	ResourceAddress string          `json:"resource_address"`
	OldValue        json.RawMessage `json:"old_value"`
	NewValue        json.RawMessage `json:"new_value"`
}

var null = json.RawMessage(`null`)

// diff 는 주소별 attributes 를 비교한다 (값 비교는 Python == 처럼 키 순서·숫자 표기를 따지지 않는다).
func diff(raw1, raw2 []byte) (added, removed, changed []diffChange) {
	m1, m2 := byAddress(raw1), byAddress(raw2)
	for _, k := range sortedKeys(m2) {
		if _, ok := m1[k]; !ok {
			added = append(added, diffChange{k, null, m2[k]})
		}
	}
	for _, k := range sortedKeys(m1) {
		if _, ok := m2[k]; !ok {
			removed = append(removed, diffChange{k, m1[k], null})
		} else if !sameValue(m1[k], m2[k]) {
			changed = append(changed, diffChange{k, m1[k], m2[k]})
		}
	}
	return added, removed, changed
}

// byAddress 는 _extract_resources 다. 읽을 수 없으면 빈 맵이다.
func byAddress(raw []byte) map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	list, ok, err := resources(raw)
	if !ok || err != nil {
		return out
	}
	for _, r := range list {
		out[r.address] = r.attributes
	}
	return out
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func sameValue(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return equalJSON(x, y)
}

func equalJSON(x, y any) bool {
	switch a := x.(type) {
	case map[string]any:
		b, ok := y.(map[string]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for k, v := range a {
			if w, ok := b[k]; !ok || !equalJSON(v, w) {
				return false
			}
		}
		return true
	case []any:
		b, ok := y.([]any)
		if !ok || len(a) != len(b) {
			return false
		}
		for i := range a {
			if !equalJSON(a[i], b[i]) {
				return false
			}
		}
		return true
	default:
		return x == y
	}
}
