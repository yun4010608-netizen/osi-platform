package pyjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

// Int 은 Python int 다: 자릿수 제한 없이 받은 그대로 쓴다.
type Int string

func (i Int) MarshalJSON() ([]byte, error) { return []byte(i), nil }

// Loads 는 Python json.loads 다. 객체는 키 순서를 지키는 Object (같은 키가 또 나오면 처음 자리에 마지막 값: dict 대입),
// 정수는 Int, 실수는 float64. 다시 Dumps·Compact 로 쓰면 Python 이 다시 쓴 것과 바이트까지 같다.
// shortcut: NaN·Infinity 표기(Python 은 받는다)는 받지 않는다. Go·OpenTofu 가 쓰는 JSON 에는 나오지 않는다.
func Loads(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("pyjson: 값 뒤에 남은 자료가 있다")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	t, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch x := t.(type) {
	case json.Delim:
		if x == '[' {
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err := dec.Token()
			return list, err
		}
		obj, at := Object{}, map[string]int{}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			key := kt.(string)
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			if i, ok := at[key]; ok {
				obj[i].Value = v
			} else {
				at[key] = len(obj)
				obj = append(obj, Field{Key: key, Value: v})
			}
		}
		_, err := dec.Token()
		return obj, err
	case json.Number:
		s := string(x)
		if strings.ContainsAny(s, ".eE") {
			f, err := strconv.ParseFloat(s, 64)
			if err != nil && !errors.Is(err, strconv.ErrRange) { // 넘치면 Python 처럼 ±inf
				return nil, err
			}
			return f, nil
		}
		if s == "-0" {
			return Int("0"), nil
		}
		return Int(s), nil
	}
	return t, nil // string, bool, nil
}

// Float 는 Python repr(float) 이다 (유한한 값): 가장 짧은 자릿수, 소수점 위치가 -4 이하이거나 16 넘으면 지수 표기.
func Float(x float64) string {
	s := strconv.FormatFloat(x, 'e', -1, 64) // [-]d[.ddd]e±dd
	sign := ""
	if s[0] == '-' {
		sign, s = "-", s[1:]
	}
	mant, expText, _ := strings.Cut(s, "e")
	exp, _ := strconv.Atoi(expText)
	digits := strings.Replace(mant, ".", "", 1)
	decpt := exp + 1 // x = 0.digits × 10^decpt
	if decpt > -4 && decpt <= 16 {
		switch {
		case decpt <= 0:
			return sign + "0." + strings.Repeat("0", -decpt) + digits
		case decpt >= len(digits):
			return sign + digits + strings.Repeat("0", decpt-len(digits)) + ".0"
		}
		return sign + digits[:decpt] + "." + digits[decpt:]
	}
	m := digits[:1]
	if len(digits) > 1 {
		m += "." + digits[1:]
	}
	e, esign := decpt-1, "+"
	if e < 0 {
		e, esign = -e, "-"
	}
	return fmt.Sprintf("%s%se%s%02d", sign, m, esign, e)
}

// Compact 는 Starlette JSONResponse 의 본문이다: json.dumps(v, ensure_ascii=False, allow_nan=False, separators=(",", ":")).
// 받는 값은 Dumps 와 같다. NaN·inf 는 Python 처럼 오류.
func Compact(v any) ([]byte, error) {
	var b bytes.Buffer
	if err := compact(&b, v, ",", ":"); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// DumpsUnicode 는 json.dumps(v, ensure_ascii=False) 다: 기본 구분(", "·": ")에 한글은 그대로. NaN·inf 는 오류.
func DumpsUnicode(v any) (string, error) {
	var b bytes.Buffer
	if err := compact(&b, v, ", ", ": "); err != nil {
		return "", err
	}
	return b.String(), nil
}

func compact(b *bytes.Buffer, v any, itemSep, keySep string) error {
	switch x := v.(type) {
	case string:
		compactString(b, x)
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return fmt.Errorf("pyjson: JSON 으로 쓸 수 없는 실수 %v", x)
		}
		b.WriteString(Float(x))
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteString(itemSep)
			}
			if err := compact(b, item, itemSep, keySep); err != nil {
				return err
			}
		}
		b.WriteByte(']')
	case []string:
		b.WriteByte('[')
		for i, s := range x {
			if i > 0 {
				b.WriteString(itemSep)
			}
			compactString(b, s)
		}
		b.WriteByte(']')
	case Object:
		b.WriteByte('{')
		for i, f := range x {
			if i > 0 {
				b.WriteString(itemSep)
			}
			compactString(b, f.Key)
			b.WriteString(keySep)
			if err := compact(b, f.Value, itemSep, keySep); err != nil {
				return err
			}
		}
		b.WriteByte('}')
	default:
		b.WriteString(Dumps(v)) // nil, bool, 정수: 두 형식이 같다
	}
	return nil
}

// compactString 은 ensure_ascii=False 의 문자열 표기다: ", \, 제어 문자만 이스케이프 (\b \f \n \r \t 는 짧게).
func compactString(b *bytes.Buffer, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 {
				fmt.Fprintf(b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
}
