package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// 기대값은 FastAPI 0.141 · pydantic 2 의 실제 응답이다 (Python lock 서비스에 같은 요청을 보내 뽑았다).
func TestStringBodyMatchesFastAPI(t *testing.T) {
	fields := []Field{Required("user_id"), Required("run_id"), Optional("operation", "plan")}
	cases := []struct {
		name, contentType, body, want string
	}{
		{"빠진 필드", "application/json", `{"run_id":"r1"}`,
			`{"detail":[{"type":"missing","loc":["body","user_id"],"msg":"Field required","input":{"run_id":"r1"}}]}`},
		{"문자열 아님", "application/json", `{"user_id":5,"run_id":null}`,
			`{"detail":[{"type":"string_type","loc":["body","user_id"],"msg":"Input should be a valid string","input":5},{"type":"string_type","loc":["body","run_id"],"msg":"Input should be a valid string","input":null}]}`},
		{"본문 없음", "", ``,
			`{"detail":[{"type":"missing","loc":["body"],"msg":"Field required","input":null}]}`},
		{"객체 아님", "application/json", `[1]`,
			`{"detail":[{"type":"model_attributes_type","loc":["body"],"msg":"Input should be a valid dictionary or object to extract fields from","input":[1]}]}`},
		{"JSON 이 아닌 Content-Type", "text/plain", `{"user_id":"u","run_id":"r"}`,
			`{"detail":[{"type":"model_attributes_type","loc":["body"],"msg":"Input should be a valid dictionary or object to extract fields from","input":"{\"user_id\":\"u\",\"run_id\":\"r\"}"}]}`},
	}
	for _, c := range cases {
		r := httptest.NewRequest("POST", "/x", strings.NewReader(c.body))
		if c.contentType != "" {
			r.Header.Set("Content-Type", c.contentType)
		}
		_, errs := StringBody(r, fields...)
		w := httptest.NewRecorder()
		Validation(w, errs)
		if w.Code != 422 || !sameJSON(t, w.Body.String(), c.want) {
			t.Errorf("%s: %d %s\n원함 %s", c.name, w.Code, w.Body, c.want)
		}
	}
}

func TestStringBodyDefaultsAndExtraFields(t *testing.T) {
	r := httptest.NewRequest("POST", "/x", strings.NewReader(`{"user_id":"u","run_id":"r","extra":1}`))
	r.Header.Set("Content-Type", "application/json; charset=utf-8")
	got, errs := StringBody(r, Required("user_id"), Required("run_id"), Optional("operation", "plan"))
	if errs != nil {
		t.Fatal(errs)
	}
	if want := map[string]string{"user_id": "u", "run_id": "r", "operation": "plan"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%v, 원함 %v", got, want)
	}
}

func TestBrokenJSONIsJSONInvalid(t *testing.T) {
	r := httptest.NewRequest("POST", "/x", strings.NewReader(`{bad`))
	r.Header.Set("Content-Type", "application/json")
	_, errs := StringBody(r, Required("user_id"))
	if len(errs) != 1 || errs[0].Type != "json_invalid" || errs[0].Loc[0] != "body" || errs[0].Msg != "JSON decode error" {
		t.Errorf("%+v", errs)
	}
}

func TestJSONKeepsKoreanAndHTML(t *testing.T) {
	w := httptest.NewRecorder()
	JSON(w, 200, map[string]string{"message": "잠금 <획득> & 성공"})
	if got := w.Body.String(); got != `{"message":"잠금 <획득> & 성공"}` {
		t.Errorf("%s", got)
	}
	if w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type %q", w.Header().Get("Content-Type"))
	}
}

func TestRouterMatchesFastAPI(t *testing.T) {
	mux := http.NewServeMux()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) }
	mux.HandleFunc("GET /api/v1/locks", ok)
	mux.HandleFunc("POST /api/v1/locks/{id}/lock", ok)
	mux.HandleFunc("DELETE /api/v1/locks/{id}/lock", ok)
	h := Router(mux)

	cases := []struct {
		method, path string
		code         int
		body, header string
	}{
		{"GET", "/api/v1/locks", 200, "ok", ""},
		{"GET", "/api/v1/nope", 404, `{"detail":"Not Found"}`, ""},
		{"PUT", "/api/v1/locks/ws-1/lock", 405, `{"detail":"Method Not Allowed"}`, "POST, DELETE"},
		{"GET", "/api/v1/locks/?a=1", 307, "", "http://example.com/api/v1/locks?a=1"},
	}
	for _, c := range cases {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(c.method, c.path, nil))
		if w.Code != c.code || w.Body.String() != c.body {
			t.Errorf("%s %s: %d %q, 원함 %d %q", c.method, c.path, w.Code, w.Body, c.code, c.body)
		}
		if c.code == 405 && w.Header().Get("Allow") != c.header {
			t.Errorf("Allow %q", w.Header().Get("Allow"))
		}
		if c.code == 307 && w.Header().Get("Location") != c.header {
			t.Errorf("Location %q", w.Header().Get("Location"))
		}
	}
}

func TestQueryTakesLastValue(t *testing.T) {
	r := httptest.NewRequest("DELETE", "/x?run_id=a&run_id=b", nil)
	if got := Query(r, "run_id"); got != "b" {
		t.Errorf("%q", got)
	}
}

func sameJSON(t *testing.T, a, b string) bool {
	t.Helper()
	var x, y any
	if err := json.Unmarshal([]byte(a), &x); err != nil {
		t.Fatalf("%s: %v", a, err)
	}
	if err := json.Unmarshal([]byte(b), &y); err != nil {
		t.Fatalf("%s: %v", b, err)
	}
	return reflect.DeepEqual(x, y)
}
