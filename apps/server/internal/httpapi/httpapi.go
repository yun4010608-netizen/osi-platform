// Package httpapi 는 FastAPI(Starlette) 와 같은 모양으로 HTTP 응답을 낸다. Python 서비스를 부르던 쪽
// (다른 서비스, 웹)이 Go 로 바뀐 줄 모르게 한다:
//
//   - JSON 본문은 공백 없이, 한글은 그대로 (json.dumps(ensure_ascii=False, separators=(",", ":")))
//   - 오류는 {"detail": ...}, 요청 본문 오류는 pydantic 422 목록
//   - 경로가 없으면 404, 메서드가 다르면 405, 끝 슬래시만 다르면 307 (FastAPI redirect_slashes)
//   - 처리 중 오류는 text/plain "Internal Server Error" 500
package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

func JSON(w http.ResponseWriter, status int, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		InternalError(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

// Detail 은 FastAPI HTTPException 응답이다.
func Detail(w http.ResponseWriter, status int, detail any) {
	JSON(w, status, map[string]any{"detail": detail})
}

func InternalError(w http.ResponseWriter, log *slog.Logger, err error) {
	if log != nil {
		log.Error("요청 처리 실패", "error", err.Error())
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	io.WriteString(w, "Internal Server Error")
}

// Query 는 같은 키가 여럿이면 마지막 값을 준다 (Starlette QueryParams.get).
func Query(r *http.Request, key string) string {
	values := r.URL.Query()[key]
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

// ValidationError 는 pydantic 오류 하나다 (FastAPI 422 의 detail 항목).
type ValidationError struct {
	Type  string         `json:"type"`
	Loc   []any          `json:"loc"`
	Msg   string         `json:"msg"`
	Input any            `json:"input"`
	Ctx   map[string]any `json:"ctx,omitempty"`
}

// Field 는 str 필드 하나다. Default 가 nil 이면 꼭 있어야 한다.
type Field struct {
	Name    string
	Default *string
}

func Optional(name, value string) Field { return Field{Name: name, Default: &value} }
func Required(name string) Field        { return Field{Name: name} }

// StringBody 는 str 필드만 있는 pydantic 모델처럼 JSON 본문을 읽는다. 오류가 있으면 422 목록을 준다.
// 모르는 필드는 무시하고, 문자열이 아니면(숫자·null 포함) string_type 이다.
func StringBody(r *http.Request, fields ...Field) (map[string]string, []ValidationError) {
	obj, errs := Object(r)
	if errs != nil {
		return nil, errs
	}
	return Strings(obj, []any{"body"}, fields...)
}

// Object 는 본문을 pydantic 모델 하나로 받을 JSON 객체로 읽는다 (StringBody 의 앞부분).
func Object(r *http.Request) (map[string]any, []ValidationError) {
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, []ValidationError{{Type: "missing", Loc: []any{"body"}, Msg: "Field required"}}
	}
	var body any
	if len(raw) > 0 {
		body = string(raw) // JSON 이 아닌 Content-Type 이면 FastAPI 는 문자열로 넘긴다
		if isJSON(r.Header.Get("Content-Type")) {
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.UseNumber() // 422 의 input 에 숫자를 받은 그대로 돌려준다
			if err := dec.Decode(&body); err != nil || dec.More() {
				// shortcut: 위치와 ctx.error 는 Python json 모듈의 것과 다르다
				var syn *json.SyntaxError
				pos := int64(0)
				if errors.As(err, &syn) {
					pos = syn.Offset
				}
				msg := "JSON decode error"
				if err == nil {
					msg = "Extra data"
				}
				return nil, []ValidationError{{Type: "json_invalid", Loc: []any{"body", pos}, Msg: "JSON decode error",
					Input: map[string]any{}, Ctx: map[string]any{"error": errText(err, msg)}}}
			}
		}
	}
	if body == nil {
		return nil, []ValidationError{{Type: "missing", Loc: []any{"body"}, Msg: "Field required", Input: nil}}
	}
	obj, ok := body.(map[string]any)
	if !ok {
		return nil, []ValidationError{NotObject([]any{"body"}, body)}
	}
	return obj, nil
}

// NotObject 는 모델 자리에 객체가 아닌 값이 왔을 때의 pydantic 오류다.
func NotObject(loc []any, input any) ValidationError {
	return ValidationError{Type: "model_attributes_type", Loc: loc,
		Msg: "Input should be a valid dictionary or object to extract fields from", Input: input}
}

// NotList 는 list 필드에 목록이 아닌 값이 왔을 때의 pydantic 오류다.
func NotList(loc []any, input any) ValidationError {
	return ValidationError{Type: "list_type", Loc: loc, Msg: "Input should be a valid list", Input: input}
}

// Strings 는 obj 의 str 필드를 pydantic 처럼 읽는다. loc 는 오류 위치의 앞부분이다 (예: ["body", "workspaces", 0]).
func Strings(obj map[string]any, loc []any, fields ...Field) (map[string]string, []ValidationError) {
	specs := make([]Spec, len(fields))
	for i, f := range fields {
		specs[i] = Spec{Name: f.Name, Kind: String, Required: f.Default == nil}
		if f.Default != nil {
			specs[i].Default = *f.Default
		}
	}
	values, errs := Validate(obj, loc, specs...)
	out := map[string]string{}
	for k, v := range values {
		out[k] = v.(string)
	}
	return out, errs
}

// Kind 는 pydantic 필드 형식이다.
type Kind int

const (
	String         Kind = iota // str
	NullableString             // str | None (값은 *string)
	Bool                       // bool (lax: 0/1, "yes"/"no" 등)
	Enum                       // str Enum (값은 string)
	Int                        // int (lax: "5", 5.0, true; 값은 int64)
	NullableInt                // int | None (값은 *int64)
	StringList                 // list[str] (값은 []string)
)

// Spec 은 모델 필드 하나다. Required 가 아니면 없을 때 Default 를 쓴다.
type Spec struct {
	Name     string
	Kind     Kind
	Required bool
	Default  any
	Values   []string // Enum 에서 받는 값
}

// Validate 는 obj 를 pydantic 모델처럼 필드 순서대로 검증한다. 값의 형식은 Kind 에 따른다.
func Validate(obj map[string]any, loc []any, specs ...Spec) (map[string]any, []ValidationError) {
	out := map[string]any{}
	var errs []ValidationError
	for _, s := range specs {
		at := append(append([]any{}, loc...), s.Name)
		v, present := obj[s.Name]
		if !present {
			if s.Required {
				errs = append(errs, ValidationError{Type: "missing", Loc: at, Msg: "Field required", Input: obj})
			} else {
				out[s.Name] = s.Default
			}
			continue
		}
		value, verr := Convert(v, at, s)
		if verr != nil {
			errs = append(errs, *verr)
			continue
		}
		out[s.Name] = value
	}
	return out, errs
}

// Convert 는 값 하나를 Spec 의 형식으로 바꾼다 (query 값도 같은 규칙).
func Convert(v any, at []any, s Spec) (any, *ValidationError) {
	switch s.Kind {
	case NullableString:
		if v == nil {
			return (*string)(nil), nil
		}
		str, ok := v.(string)
		if !ok {
			return nil, &ValidationError{Type: "string_type", Loc: at, Msg: "Input should be a valid string", Input: v}
		}
		return &str, nil
	case Bool:
		return boolValue(v, at)
	case Int:
		return intValue(v, at)
	case NullableInt:
		if v == nil {
			return (*int64)(nil), nil
		}
		n, err := intValue(v, at)
		if err != nil {
			return nil, err
		}
		i := n.(int64)
		return &i, nil
	case StringList:
		list, ok := v.([]any)
		if !ok {
			return nil, &ValidationError{Type: "list_type", Loc: at, Msg: "Input should be a valid list", Input: v}
		}
		out := make([]string, 0, len(list))
		for i, item := range list {
			str, ok := item.(string)
			if !ok {
				return nil, &ValidationError{Type: "string_type", Loc: append(append([]any{}, at...), i), Msg: "Input should be a valid string", Input: item}
			}
			out = append(out, str)
		}
		return out, nil
	case Enum:
		str, ok := v.(string)
		if ok && slices.Contains(s.Values, str) {
			return str, nil
		}
		expected := enumList(s.Values)
		return nil, &ValidationError{Type: "enum", Loc: at, Msg: "Input should be " + expected, Input: v,
			Ctx: map[string]any{"expected": expected}}
	default:
		str, ok := v.(string)
		if !ok {
			return nil, &ValidationError{Type: "string_type", Loc: at, Msg: "Input should be a valid string", Input: v}
		}
		return str, nil
	}
}

// boolValue 는 pydantic lax bool 이다: true/false, 0/1, "yes"/"no"/"on"/"off"/"t"/"f"/"y"/"n"/"1"/"0"(대소문자 무시).
func boolValue(v any, at []any) (any, *ValidationError) {
	parsing := &ValidationError{Type: "bool_parsing", Loc: at, Msg: "Input should be a valid boolean, unable to interpret input", Input: v}
	switch b := v.(type) {
	case bool:
		return b, nil
	case json.Number:
		switch f, err := b.Float64(); {
		case err == nil && f == 1:
			return true, nil
		case err == nil && f == 0:
			return false, nil
		}
		return nil, parsing
	case string:
		switch strings.ToLower(b) {
		case "1", "on", "t", "true", "y", "yes":
			return true, nil
		case "0", "off", "f", "false", "n", "no":
			return false, nil
		}
		return nil, parsing
	}
	return nil, &ValidationError{Type: "bool_type", Loc: at, Msg: "Input should be a valid boolean", Input: v}
}

// intValue 는 pydantic lax int 다: 5, 5.0, "5", true(=1). 1.5 는 int_from_float, "x" · "1.5" 는 int_parsing.
func intValue(v any, at []any) (any, *ValidationError) {
	parsing := &ValidationError{Type: "int_parsing", Loc: at, Msg: "Input should be a valid integer, unable to parse string as an integer", Input: v}
	switch n := v.(type) {
	case bool:
		if n {
			return int64(1), nil
		}
		return int64(0), nil
	case json.Number:
		if i, err := n.Int64(); err == nil {
			return i, nil
		}
		f, err := n.Float64()
		if err == nil && f == float64(int64(f)) {
			return int64(f), nil
		}
		return nil, &ValidationError{Type: "int_from_float", Loc: at, Msg: "Input should be a valid integer, got a number with a fractional part", Input: v}
	case string:
		i, err := strconv.ParseInt(strings.TrimSpace(n), 10, 64)
		if err != nil {
			return nil, parsing
		}
		return i, nil
	}
	return nil, &ValidationError{Type: "int_type", Loc: at, Msg: "Input should be a valid integer", Input: v}
}

// QueryValues 는 query 값을 pydantic 처럼 검증한다 (FastAPI 는 query 를 문자열로 받아 같은 규칙으로 바꾼다).
// Required 가 아니고 없으면 Default 다.
func QueryValues(r *http.Request, specs ...Spec) (map[string]any, []ValidationError) {
	out := map[string]any{}
	var errs []ValidationError
	for _, s := range specs {
		at := []any{"query", s.Name}
		if _, ok := r.URL.Query()[s.Name]; !ok {
			if s.Required {
				errs = append(errs, ValidationError{Type: "missing", Loc: at, Msg: "Field required", Input: nil})
			} else {
				out[s.Name] = s.Default
			}
			continue
		}
		v, err := Convert(Query(r, s.Name), at, s)
		if err != nil {
			errs = append(errs, *err)
			continue
		}
		out[s.Name] = v
	}
	return out, errs
}

// enumList 는 pydantic 의 "'a', 'b' or 'c'" 다.
func enumList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "'" + v + "'"
	}
	if len(quoted) < 2 {
		return strings.Join(quoted, "")
	}
	return strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

// RequiredQuery 는 꼭 있어야 하는 query 값을 읽는다. 없으면 FastAPI 처럼 loc ["query", 이름] 오류다.
func RequiredQuery(r *http.Request, names ...string) (map[string]string, []ValidationError) {
	out := map[string]string{}
	var errs []ValidationError
	for _, n := range names {
		if _, ok := r.URL.Query()[n]; !ok {
			errs = append(errs, ValidationError{Type: "missing", Loc: []any{"query", n}, Msg: "Field required", Input: nil})
			continue
		}
		out[n] = Query(r, n)
	}
	return out, errs
}

// OptionalQuery 는 query 값을 읽는다. 없으면 nil (빈 문자열과 다르다: FastAPI str | None).
func OptionalQuery(r *http.Request, name string) *string {
	if _, ok := r.URL.Query()[name]; !ok {
		return nil
	}
	v := Query(r, name)
	return &v
}

func Validation(w http.ResponseWriter, errs []ValidationError) {
	Detail(w, http.StatusUnprocessableEntity, errs)
}

// Router 는 mux 에 없는 요청을 FastAPI 처럼 307·405·404 로 답한다.
func Router(mux *http.ServeMux) http.Handler {
	return RouterWith(mux, func(w http.ResponseWriter, _ *http.Request, status int, allow, msg string) {
		if allow != "" {
			w.Header().Set("Allow", allow)
		}
		Detail(w, status, msg)
	})
}

// RouterWith 는 Router 와 같고 404·405 응답만 notFound 가 쓴다 (workspace 는 오류 형식이 다르다).
// allow 는 405 일 때 그 경로가 받는 메서드다.
func RouterWith(mux *http.ServeMux, notFound func(w http.ResponseWriter, r *http.Request, status int, allow, msg string)) http.Handler {
	redirect := func(w http.ResponseWriter, r *http.Request, path string) {
		target := "http://" + r.Host + path
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		w.Header().Set("Location", target)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			// "/x/{$}" 패턴에 "/x" 가 오면 ServeMux 가 HTML 본문으로 리다이렉트한다. FastAPI 처럼 본문 없이 307 로.
			if strings.HasSuffix(pattern, "/{$}") && !strings.HasSuffix(r.URL.Path, "/") {
				redirect(w, r, r.URL.Path+"/")
				return
			}
			mux.ServeHTTP(w, r)
			return
		}
		if alt := toggleSlash(r.URL.Path); alt != "" && matches(mux, r, r.Method, alt) {
			redirect(w, r, alt)
			return
		}
		var allowed []string
		for _, m := range []string{"GET", "POST", "PUT", "PATCH", "DELETE"} {
			if matches(mux, r, m, r.URL.Path) {
				allowed = append(allowed, m)
			}
		}
		if len(allowed) > 0 {
			notFound(w, r, http.StatusMethodNotAllowed, strings.Join(allowed, ", "), "Method Not Allowed")
			return
		}
		notFound(w, r, http.StatusNotFound, "", "Not Found")
	})
}

func matches(mux *http.ServeMux, r *http.Request, method, path string) bool {
	probe := r.Clone(r.Context())
	probe.Method = method
	u := *r.URL
	u.Path, u.RawPath = path, ""
	probe.URL = &u
	_, pattern := mux.Handler(probe)
	return pattern != ""
}

func toggleSlash(path string) string {
	if path == "/" {
		return ""
	}
	if strings.HasSuffix(path, "/") {
		return strings.TrimSuffix(path, "/")
	}
	return path + "/"
}

// FastAPI 는 Content-Type 이 없거나 application/json·application/*+json 이면 JSON 으로 읽는다.
func isJSON(contentType string) bool {
	if contentType == "" {
		return true
	}
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	return mt == "application/json" || (strings.HasPrefix(mt, "application/") && strings.HasSuffix(mt, "+json"))
}

func errText(err error, fallback string) string {
	if err == nil {
		return fallback
	}
	return err.Error()
}
