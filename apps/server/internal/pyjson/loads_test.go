package pyjson

import (
	"math"
	"testing"
)

func TestFloatMatchesPythonRepr(t *testing.T) {
	// python: repr(x)
	for x, want := range map[float64]string{0: "0.0", 1: "1.0", 1.5: "1.5", 0.1: "0.1", 1e16: "1e+16", 1e15: "1000000000000000.0",
		0.0001: "0.0001", 1e-05: "1e-05", 123.456: "123.456", 12345678901234567890.0: "1.2345678901234567e+19", 1e300: "1e+300",
		5e-324: "5e-324", 2.5e-7: "2.5e-07", 100000: "100000.0", 1e22: "1e+22", 0.000123: "0.000123", -2.5: "-2.5"} {
		if got := Float(x); got != want {
			t.Errorf("Float(%v) = %s, want %s", x, got, want)
		}
	}
}

func TestLoadsRoundTripsLikePython(t *testing.T) {
	src := `{"b": 1, "a": [1.0, -0, 12345678901234567890123, "\u00e9\u2028<>&\u007f\u0001", {"x": null, "x": true}], "c": 1e2, "d": 1E-7}`
	v, err := Loads([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	// python: json.dumps(json.loads(src)) · json.dumps(..., ensure_ascii=False, separators=(",", ":"))
	if got, want := Dumps(v), `{"b": 1, "a": [1.0, 0, 12345678901234567890123, "\u00e9\u2028<>&\u007f\u0001", {"x": true}], "c": 100.0, "d": 1e-07}`; got != want {
		t.Errorf("Dumps\n got %s\nwant %s", got, want)
	}
	c, err := Compact(v)
	if want := "{\"b\":1,\"a\":[1.0,0,12345678901234567890123,\"\u00e9\u2028<>&\x7f\\u0001\",{\"x\":true}],\"c\":100.0,\"d\":1e-07}"; err != nil || string(c) != want {
		t.Errorf("Compact\n got %s\nwant %s (%v)", c, want, err)
	}
	for _, bad := range []string{``, `{"a": 1} x`, `{"a": }`, `[1,]`} {
		if _, err := Loads([]byte(bad)); err == nil {
			t.Errorf("Loads(%q) 가 오류를 내지 않았다", bad)
		}
	}
	if _, err := Compact(Object{{"x", math.Inf(1)}}); err == nil {
		t.Error("inf 를 썼다")
	}
}
