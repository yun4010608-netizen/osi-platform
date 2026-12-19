package pytime

import (
	"encoding/json"
	"testing"
	"time"
)

// 기대값은 Python 3.12 · pydantic 2 에서 직접 뽑았다 (datetime.isoformat, BaseModel.model_dump_json).
func TestFormatsMatchPython(t *testing.T) {
	cases := []struct {
		micro         int
		iso, pydantic string
	}{
		{944554, "2026-10-29T11:28:10.944554+00:00", "2026-10-29T11:28:10.944554Z"},
		{944500, "2026-10-29T11:28:10.944500+00:00", "2026-10-29T11:28:10.944500Z"},
		{900000, "2026-10-29T11:28:10.900000+00:00", "2026-10-29T11:28:10.900000Z"},
		{0, "2026-10-29T11:28:10+00:00", "2026-10-29T11:28:10Z"},
	}
	for _, c := range cases {
		// 나노초는 Python 처럼 마이크로초로 잘린다
		tm := time.Date(2026, 10, 29, 11, 28, 10, c.micro*1000+999, time.UTC)
		if got := IsoFormat(tm); got != c.iso {
			t.Errorf("IsoFormat = %s, 원함 %s", got, c.iso)
		}
		b, _ := json.Marshal(Time{Time: tm})
		if got := string(b); got != `"`+c.pydantic+`"` {
			t.Errorf("JSON = %s, 원함 %q", got, c.pydantic)
		}
	}
}

func TestParseRoundTrip(t *testing.T) {
	for in, want := range map[string]string{
		"2026-10-29T11:28:10.944554+00:00": `"2026-10-29T11:28:10.944554Z"`,
		"2026-10-29T11:28:10+00:00":        `"2026-10-29T11:28:10Z"`,
		"2026-10-29T11:28:10.9445+00:00":   `"2026-10-29T11:28:10.944500Z"`,
		"2026-10-29T11:28:10Z":             `"2026-10-29T11:28:10Z"`,
		"2026-10-29 11:28:10+00:00":        `"2026-10-29T11:28:10Z"`,
		"2026-10-29T20:28:10+09:00":        `"2026-10-29T20:28:10+09:00"`,
		"2026-10-29T11:28:10.944554":       `"2026-10-29T11:28:10.944554"`,
	} {
		p, err := Parse(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		b, _ := json.Marshal(p)
		if string(b) != want {
			t.Errorf("%s → %s, 원함 %s", in, b, want)
		}
	}
	if _, err := Parse("not-a-time"); err == nil {
		t.Error("잘못된 값은 오류여야 한다")
	}
}
