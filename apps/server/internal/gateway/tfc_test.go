package gateway

import (
	"bytes"
	"testing"
)

// 기준값은 Python 3.12 (base64.b64decode, int, bytes 슬라이스, tfc_compat._iso)
func TestTFCHelpersMatchPython(t *testing.T) {
	for in, want := range map[string]string{"eyJhIjogMX0=": `{"a": 1}`, "e y-J_h!IjogMX0=": `{"a": 1}`, "eyJhIjogMX0=garbage": `{"a": 1}`,
		"YQ==YQ==": "a", "": "", "YWJj\n": "abc"} {
		if got, ok := pyB64Decode(in); !ok || string(got) != want {
			t.Errorf("pyB64Decode(%q) = %q %v", in, got, ok)
		}
	}
	for _, bad := range []string{"eyJhIjogMX0", "YQ", "Y", "YQ=", "Y=Q=", "é"} {
		if _, ok := pyB64Decode(bad); ok {
			t.Errorf("pyB64Decode(%q) 를 받았다", bad)
		}
	}
	if got, ok := pyB64Decode(`{"version":4}`); !ok || !bytes.Equal(got, []byte("\xbd\xea\xec\x8a\x89\xf8")) {
		t.Errorf("JSON 문자열: %q", got)
	}
	for in, want := range map[string]int{"0": 0, " 12 ": 12, "+5": 5, "-3": -3, "1_000": 1000, "99999999999999999999": 2147483647} {
		if got, err := pyIntArg(in); err != nil || got != want {
			t.Errorf("pyIntArg(%q) = %d %v", in, got, err)
		}
	}
	for _, bad := range []string{"_1", "1__0", "", "x", "\x1c7\x1f", "--1", "+-1", "1_"} {
		if _, err := pyIntArg(bad); err == nil {
			t.Errorf("pyIntArg(%q) 를 받았다", bad)
		}
	}
	for _, c := range []struct {
		offset, limit int
		want          string
	}{{0, 65536, "0123456789"}, {3, 4, "3456"}, {-3, 65536, "789"}, {20, 5, ""}, {2, -3, "23456"}, {-20, 2, "01"}, {5, 0, ""}} {
		if got := pySlice([]byte("0123456789"), c.offset, c.limit); string(got) != c.want {
			t.Errorf("pySlice(%d, %d) = %q", c.offset, c.limit, got)
		}
	}
	for in, want := range map[any]string{nil: "1970-01-01T00:00:00Z", "": "1970-01-01T00:00:00Z", "2026-11-28T01:02:03": "2026-11-28T01:02:03Z",
		"2026-11-28T01:02:03Z": "2026-11-28T01:02:03Z", "2026-11-28T01:02:03+09:00": "2026-11-28T01:02:03+09:00",
		"2026-11-28T01:02:03-05:00": "2026-11-28T01:02:03-05:00Z", "+2026-11": "+2026-11Z"} {
		if got := iso(in); got != want {
			t.Errorf("iso(%v) = %s", in, got)
		}
	}
	if pyUUIDHex()[12] != '4' || len(pyUUIDHex()) != 32 {
		t.Error("uuid4 hex 가 아니다")
	}
}
