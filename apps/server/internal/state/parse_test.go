package state

import (
	"encoding/json"
	"testing"
)

func TestKeyTemplate(t *testing.T) {
	if got := key("acme", "network"); got != "organizations/acme/workspaces/network/state.tfstate" {
		t.Error(got)
	}
}

func TestSerialLineage(t *testing.T) {
	cases := []struct {
		in      string
		serial  *int64
		lineage *string
		err     bool
	}{
		{`{"serial": 3, "lineage": "l"}`, ptr(int64(3)), ptr("l"), false},
		{`{"serial": 3.0}`, ptr(int64(3)), nil, false}, // pydantic lax int
		{`{"serial": "7"}`, ptr(int64(7)), nil, false}, // 문자열 정수도 int
		{`{"serial": null, "lineage": null}`, nil, nil, false},
		{`not json`, nil, nil, false}, // 깨진 JSON 은 둘 다 없음 (Python 도 그냥 저장)
		{`[]`, nil, nil, true},        // Python AttributeError → 500
		{`{"serial": 1.5}`, nil, nil, true},
		{`{"lineage": 5}`, nil, nil, true},
	}
	for _, c := range cases {
		s, l, err := serialLineage([]byte(c.in))
		if (err != nil) != c.err || !eqPtr(s, c.serial) || !eqPtr(l, c.lineage) {
			t.Errorf("%s → %v %v %v", c.in, s, l, err)
		}
	}
}

func TestResourcesKeepManagedAndAttributeOrder(t *testing.T) {
	state := `{"resources":[
		{"mode":"managed","type":"aws_s3_bucket","name":"a","provider":"p","instances":[{"attributes":{"z":1,"a":{"b":2}}}]},
		{"mode":"data","type":"aws_caller_identity","name":"me","instances":[{"attributes":{}}]},
		{"type":"","name":"bare","instances":[]}
	]}`
	list, ok, err := resources([]byte(state))
	if !ok || err != nil || len(list) != 2 {
		t.Fatalf("%v %v %v", list, ok, err)
	}
	if list[0].address != "aws_s3_bucket.a" || string(list[0].attributes) != `{"z":1,"a":{"b":2}}` {
		t.Errorf("주소·속성(받은 순서) %q %s", list[0].address, list[0].attributes)
	}
	if list[1].address != "bare" || string(list[1].attributes) != `{}` {
		t.Errorf("type 이 없으면 이름만, 인스턴스가 없으면 {}: %q %s", list[1].address, list[1].attributes)
	}
	if _, ok, _ := resources([]byte("not json")); ok {
		t.Error("깨진 JSON 은 ok=false")
	}
}

func TestDiffSortsAndComparesValues(t *testing.T) {
	v1 := `{"resources":[{"type":"t","name":"b","instances":[{"attributes":{"x":1}}]},
		{"type":"t","name":"a","instances":[{"attributes":{"n":1,"m":2}}]},
		{"type":"t","name":"gone","instances":[{"attributes":{}}]}]}`
	v2 := `{"resources":[{"type":"t","name":"b","instances":[{"attributes":{"x":2}}]},
		{"type":"t","name":"a","instances":[{"attributes":{"m":2,"n":1.0}}]},
		{"type":"t","name":"new2","instances":[{"attributes":{}}]},
		{"type":"t","name":"new1","instances":[{"attributes":{}}]}]}`
	added, removed, changed := diff([]byte(v1), []byte(v2))
	names := func(c []diffChange) (out []string) {
		for _, x := range c {
			out = append(out, x.ResourceAddress)
		}
		return out
	}
	if got := names(added); len(got) != 2 || got[0] != "t.new1" || got[1] != "t.new2" {
		t.Errorf("added %v", got)
	}
	if got := names(removed); len(got) != 1 || got[0] != "t.gone" || string(removed[0].NewValue) != "null" {
		t.Errorf("removed %v", got)
	}
	// 키 순서와 1 / 1.0 은 Python == 처럼 같은 값이다
	if got := names(changed); len(got) != 1 || got[0] != "t.b" {
		t.Errorf("changed %v", got)
	}
	b, _ := json.Marshal(changed[0])
	if string(b) != `{"resource_address":"t.b","old_value":{"x":1},"new_value":{"x":2}}` {
		t.Errorf("%s", b)
	}
}

func ptr[T any](v T) *T { return &v }

func eqPtr[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
