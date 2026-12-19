package execution

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"osi/internal/pyjson"
)

// Python 이 같은 입력에서 내는 결과를 내려고 쓰는 Python 의미의 문자열·값 도우미.
// Run 출력은 사용자의 OpenTofu 코드가 찍은 글자라 ASCII 밖 공백·숫자도 들어올 수 있다.

// pyWS 는 Python re 의 \s 이자 str.isspace() 의 글자다 (Go 의 \s 는 ASCII 만).
const pyWS = `\t\n\v\f\r\x1c-\x1f \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

func pyIsSpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

func pyStrip(s string) string  { return strings.TrimFunc(s, pyIsSpace) }
func pyRstrip(s string) string { return strings.TrimRightFunc(s, pyIsSpace) }

// pySplitLines 는 str.splitlines() 다: \n \r \r\n \v \f \x1c \x1d \x1e \x85     에서 자르고 끝 줄바꿈은 버린다.
func pySplitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			lines = append(lines, s[start:i])
			i += size
			start = i
			continue
		case '\r':
			lines = append(lines, s[start:i])
			i += size
			if i < len(s) && s[i] == '\n' {
				i++
			}
			start = i
			continue
		}
		i += size
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// pyDecimal 은 Python int() 가 읽는 10진 숫자열(유니코드 Nd 포함)을 ASCII 로 바꾼다.
// Nd 글자는 0~9 가 10개씩 이어져 있어서, 바로 앞에 이어진 숫자 글자 수가 그 값이다.
func pyDecimal(s string) string {
	var b strings.Builder
	for _, r := range s {
		v := 0
		for p := r - 1; unicode.IsDigit(p); p-- {
			v++
		}
		b.WriteByte(byte('0' + v%10))
	}
	return b.String()
}

// pyAtoi 는 int(s) 다. shortcut: int64 를 넘는 수(Python 은 받는다)는 0 — plan 요약 줄에 그런 수는 나오지 않는다.
func pyAtoi(s string) int {
	n, _ := strconv.Atoi(pyDecimal(s))
	return n
}

// errPython 은 Python 이 같은 입력에서 예외(AttributeError·TypeError)를 냈다는 뜻이다.
var errPython = errors.New("입력의 모양이 예상과 다르다")

func pyTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case pyjson.Int:
		return x != "0"
	case int:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case pyjson.Object:
		return len(x) > 0
	}
	return true
}

// pyGet 은 v.get(key, def) 다. v 가 dict 가 아니면 AttributeError.
func pyGet(v any, key string, def any) (any, error) {
	obj, ok := v.(pyjson.Object)
	if !ok {
		return nil, errPython
	}
	for _, f := range obj {
		if f.Key == key {
			return f.Value, nil
		}
	}
	return def, nil
}

// pyIter 는 for x in v 의 x 들이다: list 는 항목, dict 는 키, str 은 글자. 나머지는 TypeError.
func pyIter(v any) ([]any, error) {
	switch x := v.(type) {
	case []any:
		return x, nil
	case pyjson.Object:
		keys := make([]any, len(x))
		for i, f := range x {
			keys[i] = f.Key
		}
		return keys, nil
	case string:
		var chars []any
		for _, r := range x {
			chars = append(chars, string(r))
		}
		return chars, nil
	}
	return nil, errPython
}

// pyNumber 는 bool·int·float 를 비교용 수로 바꾼다 (Python 에서 True == 1 == 1.0).
func pyNumber(v any) (*big.Float, bool) {
	switch x := v.(type) {
	case bool:
		if x {
			return big.NewFloat(1), true
		}
		return big.NewFloat(0), true
	case int:
		return big.NewFloat(float64(x)), true
	case pyjson.Int:
		i, ok := new(big.Int).SetString(string(x), 10)
		if !ok {
			return nil, false
		}
		return new(big.Float).SetPrec(0).SetInt(i), true
	case float64:
		if math.IsNaN(x) {
			return nil, false
		}
		return big.NewFloat(x), true
	}
	return nil, false
}

// pyEqual 은 json.loads 가 만든 두 값의 Python == 다: 수는 종류를 넘어 값으로 (정확히), dict 는 순서 없이.
func pyEqual(a, b any) bool {
	if na, ok := pyNumber(a); ok {
		nb, ok := pyNumber(b)
		return ok && na.Cmp(nb) == 0
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !pyEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case pyjson.Object:
		y, ok := b.(pyjson.Object)
		if !ok || len(x) != len(y) {
			return false
		}
		for _, f := range x {
			other, _ := pyGet(y, f.Key, missing{})
			if _, absent := other.(missing); absent || !pyEqual(f.Value, other) {
				return false
			}
		}
		return true
	}
	return false
}

type missing struct{}

// pyStr 는 str(v) 다: 문자열은 그대로, 나머지는 repr.
func pyStr(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return pyRepr(v)
}

func pyRepr(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case pyjson.Int:
		return string(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		switch {
		case math.IsInf(x, 1):
			return "inf"
		case math.IsInf(x, -1):
			return "-inf"
		}
		return pyjson.Float(x)
	case string:
		return pyReprString(x)
	case []any:
		parts := make([]string, len(x))
		for i, item := range x {
			parts[i] = pyRepr(item)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case pyjson.Object:
		parts := make([]string, len(x))
		for i, f := range x {
			parts[i] = pyReprString(f.Key) + ": " + pyRepr(f.Value)
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return ""
}

// pyReprString 은 repr(str) 이다: ' 가 있고 " 가 없으면 " 로 감싸고, 출력할 수 없는 글자는 \x·\u·\U 로.
func pyReprString(s string) string {
	quote := byte('\'')
	if strings.ContainsRune(s, '\'') && !strings.ContainsRune(s, '"') {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == rune(quote) || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\t':
			b.WriteString(`\t`)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == ' ' || pyPrintable(r):
			b.WriteRune(r)
		case r < 0x100:
			b.WriteString(`\x` + hexPad(r, 2))
		case r < 0x10000:
			b.WriteString(`\u` + hexPad(r, 4))
		default:
			b.WriteString(`\U` + hexPad(r, 8))
		}
	}
	b.WriteByte(quote)
	return b.String()
}

// pyPrintable 은 str.isprintable() 의 글자다: 제어·형식·대리·사용자 정의·미할당·구분자(공백 제외) 범주가 아닌 것.
func pyPrintable(r rune) bool {
	if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Cs, unicode.Co, unicode.Zl, unicode.Zp, unicode.Zs) {
		return false
	}
	return unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S) // 나머지(Cn, 미할당)는 출력하지 않는다
}

func hexPad(r rune, width int) string {
	s := strconv.FormatInt(int64(r), 16)
	return strings.Repeat("0", width-len(s)) + s
}
