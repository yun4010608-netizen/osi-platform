// Package pytime 은 Python datetime 의 문자열 형식을 그대로 읽고 쓴다 (Python 과 Go 가 같은 저장소를 함께 쓴다).
//
//   - isoformat(): 마이크로초가 0 이면 소수부가 없고 아니면 6자리, UTC 는 "+00:00"
//   - pydantic JSON: 같은 규칙인데 UTC 는 "Z", 시간대가 없으면(naive) 접미사 없음
package pytime

import (
	"encoding/json"
	"time"
)

// Time 은 pydantic 처럼 JSON 으로 내는 시각이다.
type Time struct {
	time.Time
	Naive bool
}

// IsoFormat 은 Python datetime.isoformat() 과 같은 문자열을 만든다.
func IsoFormat(t time.Time) string {
	t = t.Truncate(time.Microsecond)
	return t.Format(layout(t, "-07:00"))
}

// Parse 는 datetime.fromisoformat 이 읽는 꼴 중 우리가 쓰는 것(isoformat 출력, "Z", 공백 구분)을 읽는다.
func Parse(s string) (Time, error) {
	if len(s) > 10 && s[10] == ' ' {
		s = s[:10] + "T" + s[11:]
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return Time{Time: t}, nil
	}
	t, err := time.Parse("2006-01-02T15:04:05.999999999", s)
	return Time{Time: t, Naive: true}, err
}

// UnmarshalJSON 은 Python 이 저장한 JSON(pydantic)의 시각을 읽는다.
func (t *Time) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	parsed, err := Parse(s)
	if err != nil {
		return err
	}
	*t = parsed
	return nil
}

func (t Time) MarshalJSON() ([]byte, error) {
	zone := "Z07:00"
	if t.Naive {
		zone = ""
	}
	u := t.Truncate(time.Microsecond)
	return []byte(`"` + u.Format(layout(u, zone)) + `"`), nil
}

func layout(t time.Time, zone string) string {
	if t.Nanosecond() == 0 {
		return "2006-01-02T15:04:05" + zone
	}
	return "2006-01-02T15:04:05.000000" + zone
}
