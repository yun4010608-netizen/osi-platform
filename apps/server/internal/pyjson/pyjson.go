// Package pyjson 은 Python json.dumps 기본 형식으로 쓴다: ", " · ": " 구분, ASCII 밖 문자는 \uXXXX.
// Python 판과 함께 쓰는 저장소(MySQL 행, 비밀 저장소)의 값을 바이트까지 같게 둔다 (읽는 데는 형식이 상관없다).
package pyjson

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Field 는 순서를 지키는 JSON 객체의 항목이다.
type Field struct {
	Key   string
	Value any
}

// Object 는 키 순서를 지키는 JSON 객체다 (Python dict).
type Object []Field

// KV 는 키·값을 번갈아 받아 Object 를 만든다: KV("a", 1, "b", "x").
func KV(pairs ...any) Object {
	if len(pairs)%2 != 0 {
		panic("pyjson.KV: 키·값 개수가 맞지 않는다")
	}
	out := make(Object, 0, len(pairs)/2)
	for i := 0; i < len(pairs); i += 2 {
		out = append(out, Field{Key: pairs[i].(string), Value: pairs[i+1]})
	}
	return out
}

// Dumps 는 v 를 Python json.dumps(v) 와 같은 문자열로 쓴다.
// 받는 값: nil, string, bool, int, int64, Int, float64, []string, []any, Object.
func Dumps(v any) string {
	var b strings.Builder
	write(&b, v)
	return b.String()
}

func write(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case string:
		b.WriteString(String(x))
	case *string:
		if x == nil {
			b.WriteString("null")
		} else {
			b.WriteString(String(*x))
		}
	case bool:
		b.WriteString(strconv.FormatBool(x))
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case Int:
		b.WriteString(string(x))
	case float64:
		switch {
		case math.IsNaN(x):
			b.WriteString("NaN")
		case math.IsInf(x, 1):
			b.WriteString("Infinity")
		case math.IsInf(x, -1):
			b.WriteString("-Infinity")
		default:
			b.WriteString(Float(x))
		}
	case []string:
		b.WriteByte('[')
		for i, s := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(String(s))
		}
		b.WriteByte(']')
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			write(b, item)
		}
		b.WriteByte(']')
	case Object:
		b.WriteByte('{')
		for i, f := range x {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(String(f.Key))
			b.WriteString(": ")
			write(b, f.Value)
		}
		b.WriteByte('}')
	default:
		panic(fmt.Sprintf("pyjson.Dumps: %T", v))
	}
}

// String 은 Python json 의 문자열 표기다 (ESCAPE_ASCII: 0x20~0x7e 밖은 모두 \uXXXX, 그 밖은 서로게이트 쌍).
func String(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			b.WriteString(`\"`)
		case r == '\\':
			b.WriteString(`\\`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\b':
			b.WriteString(`\b`)
		case r == '\f':
			b.WriteString(`\f`)
		case r < 0x20 || (r >= 0x7f && r <= 0xffff):
			fmt.Fprintf(&b, `\u%04x`, r)
		case r > 0xffff:
			r -= 0x10000
			fmt.Fprintf(&b, `\u%04x\u%04x`, 0xd800+(r>>10), 0xdc00+(r&0x3ff))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// MarshalJSON 은 HTTP 응답용이다 (Starlette JSONResponse: 공백 없는 구분, ASCII 밖 문자·<>& 를 그대로).
// 저장 형식은 Dumps 를 쓴다.
func (o Object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		if err := encode(&b, f.Key); err != nil {
			return nil, err
		}
		b.WriteByte(':')
		if err := encode(&b, f.Value); err != nil {
			return nil, err
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func encode(b *bytes.Buffer, v any) error {
	enc := json.NewEncoder(b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return err
	}
	b.Truncate(b.Len() - 1) // Encode 가 붙이는 줄바꿈
	return nil
}
