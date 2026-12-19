package pyjson

import (
	"encoding/json"
	"strings"
	"testing"
)

// 기대값은 Python json.dumps(...) 출력이다. \uXXXX 는 esc 로 만든다 (편집 도구가 이스케이프를 풀어 버리지 않게).
func TestDumpsMatchesPython(t *testing.T) {
	esc := func(hex ...string) string {
		var b strings.Builder
		for _, h := range hex {
			b.WriteString(string(rune(92)) + "u" + h)
		}
		return b.String()
	}
	slo := "https://idp/slo"
	got := Dumps(KV("google_oauth", nil, "saml", KV("enabled", true, "slo_url", &slo, "none", (*string)(nil)),
		"email_whitelist", []string{"a@é.com"}, "n", 30, "big", int64(9007199254740993), "mixed", []any{"x", false, nil},
		"s", "A\"\\\n\t\x01\x7f é ☃ 😀 <&>/"))
	want := `{"google_oauth": null, "saml": {"enabled": true, "slo_url": "https://idp/slo", "none": null}, ` +
		`"email_whitelist": ["a@` + esc("00e9") + `.com"], "n": 30, "big": 9007199254740993, "mixed": ["x", false, null], ` +
		`"s": "A\"\\\n\t` + esc("0001", "007f") + ` ` + esc("00e9") + ` ` + esc("2603") + ` ` + esc("d83d", "de00") + ` <&>/"}`
	if got != want {
		t.Errorf("\n%s\n%s", got, want)
	}
	if Dumps(Object{}) != "{}" || Dumps([]string{}) != "[]" {
		t.Error("빈 값")
	}
}

func TestObjectMarshalsCompactInOrder(t *testing.T) {
	// httpapi.JSON 처럼 HTML 이스케이프를 끈 인코더로 쓴다
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	err := enc.Encode(KV("b", "<é>", "a", KV("z", []string{"x"}, "y", nil), "n", 3))
	if got := strings.TrimSuffix(buf.String(), "\n"); err != nil || got != `{"b":"<é>","a":{"z":["x"],"y":null},"n":3}` {
		t.Errorf("%s %v", got, err)
	}
}

func TestDumpsFloatLikePythonRepr(t *testing.T) {
	// python3 -c 'import json; print(json.dumps([0.04, 1.0, 90.0, 1e-05, 0.0001, 12.5]))'
	got := Dumps([]any{0.04, 1.0, 90.0, 1e-05, 0.0001, 12.5})
	if want := "[0.04, 1.0, 90.0, 1e-05, 0.0001, 12.5]"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestDumpsUnicode(t *testing.T) {
	got, err := DumpsUnicode(KV("status", "blocked", "list", []any{Int("1"), 2.5, true, nil}, "msg", "한글 \"q\"\n", "o", KV()))
	if err != nil || got != `{"status": "blocked", "list": [1, 2.5, true, null], "msg": "한글 \"q\"\n", "o": {}}` {
		t.Errorf("%s %v", got, err)
	}
}
