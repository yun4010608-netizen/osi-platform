package workspace

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// pyFloat 은 Python float 처럼 쓴다 (1 이 아니라 1.0).
type pyFloat float64

func (f pyFloat) MarshalJSON() ([]byte, error) { return []byte(pyjson.Float(float64(f))), nil }

// naiveISO 는 naive datetime.isoformat() 이다 (DB DATETIME 은 초 단위라 보통 소수부가 없다).
func naiveISO(t time.Time) string {
	if us := t.Nanosecond() / 1000; us != 0 {
		return t.Format("2006-01-02T15:04:05") + fmt.Sprintf(".%06d", us)
	}
	return t.Format("2006-01-02T15:04:05")
}

func randomHex(n int) string {
	b := make([]byte, (n+1)/2)
	rand.Read(b)
	return hex.EncodeToString(b)[:n]
}

func uuid4() string {
	b := make([]byte, 16)
	rand.Read(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// utcnow 는 Python common.clock.utcnow 다: naive UTC, DB DATETIME(초)에 맞춰 자른다.
func utcnow() time.Time { return time.Now().UTC().Truncate(time.Second) }

// str 은 pydantic Field(min_length, max_length, pattern) 가 붙은 str 필드다. 값이 없으면 def (required 면 missing).
// nullable 이면 None 을 받아 nil 을 돌려준다. 길이는 문자 수다.
type str struct {
	name     string
	required bool
	nullable bool
	def      *string
	min, max int // 0 이면 검사하지 않는다
	pattern  string
}

func (f str) read(obj map[string]any, loc []any) (*string, *httpapi.ValidationError) {
	at := append(append([]any{}, loc...), f.name)
	v, ok := obj[f.name]
	if !ok {
		if f.required {
			return nil, &httpapi.ValidationError{Type: "missing", Loc: at, Msg: "Field required"}
		}
		return f.def, nil
	}
	if v == nil && f.nullable {
		return nil, nil
	}
	s, ok := v.(string)
	if !ok {
		return nil, &httpapi.ValidationError{Type: "string_type", Loc: at, Msg: "Input should be a valid string", Input: v}
	}
	n := utf8.RuneCountInString(s)
	if f.min > 0 && n < f.min {
		return nil, &httpapi.ValidationError{Type: "string_too_short", Loc: at, Msg: fmt.Sprintf("String should have at least %d %s", f.min,
			plural(f.min, "character")), Input: s}
	}
	if f.max > 0 && n > f.max {
		return nil, &httpapi.ValidationError{Type: "string_too_long", Loc: at, Msg: fmt.Sprintf("String should have at most %d %s", f.max,
			plural(f.max, "character")), Input: s}
	}
	if f.pattern != "" && !regexp.MustCompile(f.pattern).MatchString(s) {
		return nil, &httpapi.ValidationError{Type: "string_pattern_mismatch", Loc: at,
			Msg: fmt.Sprintf("String should match pattern '%s'", f.pattern), Input: s}
	}
	return &s, nil
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

func ptr[T any](v T) *T { return &v }

// number 는 int | None (asFloat 면 float | None) 필드다: 없거나 null 이면 nil. int 는 httpapi 의 lax 규칙, float 는 숫자·숫자 문자열·bool.
func number(obj map[string]any, loc []any, name string, asFloat bool) (any, *httpapi.ValidationError) {
	at := append(append([]any{}, loc...), name)
	v, ok := obj[name]
	if !ok || v == nil {
		return nil, nil
	}
	if !asFloat {
		n, err := httpapi.Convert(v, at, httpapi.Spec{Name: name, Kind: httpapi.Int})
		if err != nil {
			return nil, err
		}
		return n, nil
	}
	switch x := v.(type) {
	case json.Number:
		if f, err := x.Float64(); err == nil {
			return f, nil
		}
	case bool:
		return map[bool]float64{true: 1, false: 0}[x], nil
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(x), 64); err == nil {
			return f, nil
		}
		return nil, &httpapi.ValidationError{Type: "float_parsing", Loc: at, Msg: "Input should be a valid number, unable to parse string as a number", Input: v}
	}
	return nil, &httpapi.ValidationError{Type: "float_type", Loc: at, Msg: "Input should be a valid number", Input: v}
}
