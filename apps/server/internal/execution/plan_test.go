package execution

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"testing"

	"osi/internal/pyjson"
)

// 정답은 testdata 에 고정한 값이다 (옮기기 전 Python 판의 결과).
func TestPlanParserMatchesPython(t *testing.T) {
	var cases []struct{ Name, Stdout string }
	readJSON(t, "testdata/plan_cases.json", &cases)
	var golden map[string]any
	readJSON(t, "testdata/plan_golden.json", &golden)
	if len(cases) != len(golden) {
		t.Fatalf("입력 %d개, 정답 %d개", len(cases), len(golden))
	}
	for _, c := range cases {
		got := pyjson.KV()
		logText, body := ExtractPlanJSON(c.Stdout)
		got = append(got, pyjson.Field{Key: "log_text", Value: logText})
		if body == nil {
			got = append(got, pyjson.Field{Key: "json_text", Value: nil})
		} else {
			got = append(got, pyjson.Field{Key: "json_text", Value: *body})
		}
		var parsedJSON any
		if body != nil && *body != "" {
			p, err := ParsePlanJSON(*body)
			switch {
			case err != nil:
				parsedJSON = "error"
			case p != nil:
				parsedJSON = p.Object()
			}
		}
		got = append(got, pyjson.Field{Key: "json", Value: parsedJSON})
		var text any
		if p := ParsePlanOutput(c.Stdout); p != nil {
			text = p.Object()
		}
		got = append(got, pyjson.Field{Key: "text", Value: text})
		counts := []any{0, 0, 0}
		if p, err := ParsePlan(c.Stdout); err == nil && p != nil {
			counts = []any{p.Additions, p.Changes, p.Destructions}
		}
		got = append(got, pyjson.Field{Key: "counts", Value: counts})

		raw, err := pyjson.Compact(got)
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		var gotValue any
		decodeNumbers(t, raw, &gotValue)
		want, _ := json.Marshal(golden[c.Name])
		var wantValue any
		decodeNumbers(t, want, &wantValue)
		if !reflect.DeepEqual(gotValue, wantValue) {
			t.Errorf("%s:\n Go     %s\n Python %s", c.Name, raw, want)
		}
	}
}

func TestParsePlanJSONErrorsWherePythonRaises(t *testing.T) {
	if _, err := ParsePlanJSON(`[1]`); !errors.Is(err, errPython) {
		t.Errorf("list plan: %v", err)
	}
	if p, err := ParsePlanJSON(`{"resource_changes": []}`); p != nil || err != nil {
		t.Errorf("빈 변경: %v %v", p, err)
	}
}

func TestPythonStringHelpers(t *testing.T) {
	if got := pySplitLines("a\r\nb\rc\u2028d\n\ne\n"); !reflect.DeepEqual(got, []string{"a", "b", "c", "d", "", "e"}) {
		t.Errorf("splitlines %q", got)
	}
	if got := pySplitLines(""); got != nil {
		t.Errorf("splitlines 빈 값 %q", got)
	}
	if got := pyStrip("\x1f\u3000 x \u00a0"); got != "x" {
		t.Errorf("strip %q", got)
	}
	if got := pyDecimal("\u0661\u0662\uff13\U0001d7d89"); got != "12309" {
		t.Errorf("decimal %q", got)
	}
	for _, c := range []struct {
		a, b any
		eq   bool
	}{
		{pyjson.Int("1"), 1.0, true},
		{true, pyjson.Int("1"), true},
		{false, 0.0, true},
		{pyjson.Int("12345678901234567890123"), 1.2345678901234568e22, false},
		{pyjson.Int("10000000000000000000000"), 1e22, true},
		{"1", pyjson.Int("1"), false},
		{nil, nil, true},
		{pyjson.KV("a", 1.0, "b", []any{true}), pyjson.KV("b", []any{pyjson.Int("1")}, "a", pyjson.Int("1")), true},
		{pyjson.KV("a", 1.0), pyjson.KV("a", 1.0, "b", nil), false},
		{[]any{"x"}, []any{"x", "y"}, false},
	} {
		if pyEqual(c.a, c.b) != c.eq {
			t.Errorf("%#v == %#v: 원함 %v", c.a, c.b, c.eq)
		}
	}
	for _, c := range []struct {
		v    any
		want string
	}{
		{"msg", "msg"},
		{pyjson.Int("3"), "3"},
		{1.0, "1.0"},
		{true, "True"},
		{nil, "None"},
		{[]any{"a", "it's", `"q"`, pyjson.KV("k", nil)}, `['a', "it's", '"q"', {'k': None}]`},
		{[]any{"\x00\n\u200b\U0001f600é"}, `['\x00\n\u200b` + "\U0001f600é" + `']`},
	} {
		if got := pyStr(c.v); got != c.want {
			t.Errorf("str(%#v) = %s, 원함 %s", c.v, got, c.want)
		}
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	decodeNumbers(t, data, v)
}

func decodeNumbers(t *testing.T, data []byte, v any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(v); err != nil {
		t.Fatal(err)
	}
}
