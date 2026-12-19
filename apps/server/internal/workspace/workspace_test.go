package workspace

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func testService() *service {
	return &service{log: slog.New(slog.NewTextHandler(io.Discard, nil)), enforcement: true}
}

func do(t *testing.T, method, path, body string, header map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	testService().routes().ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

// 라우팅 404·405 도 workspace 오류 형식이고 405 에 Allow 헤더가 없다 (Python 처리기가 새 응답을 만든다).
func TestRoutingErrorsUseEnvelope(t *testing.T) {
	rec, out := do(t, "GET", "/nope", "", map[string]string{"X-Request-ID": "req-1"})
	e, _ := out["error"].(map[string]any)
	if rec.Code != 404 || e["code"] != "NOT_FOUND" || e["message"] != "Not Found" || e["status"] != float64(404) || e["request_id"] != "req-1" {
		t.Fatalf("404: %d %s", rec.Code, rec.Body)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d{6})?\+00:00$`).MatchString(e["timestamp"].(string)) {
		t.Errorf("timestamp %v", e["timestamp"])
	}
	if !strings.HasPrefix(rec.Body.String(), `{"error":{"code":"NOT_FOUND","message":"Not Found","status":404,"request_id":"req-1","timestamp":`) {
		t.Errorf("키 순서: %s", rec.Body)
	}
	rec, out = do(t, "GET", "/internal/authorize", "", nil)
	e, _ = out["error"].(map[string]any)
	if rec.Code != 405 || e["code"] != "METHOD_NOT_ALLOWED" || rec.Header().Get("Allow") != "" {
		t.Errorf("405: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	if id, _ := e["request_id"].(string); !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
		t.Errorf("생성한 요청 id 는 uuid4 hex: %q", id)
	}
	if rec, _ = do(t, "POST", "/internal/authorize/", "{}", nil); rec.Code != 307 || rec.Header().Get("Location") != "http://example.com/internal/authorize" {
		t.Errorf("307: %d %v", rec.Code, rec.Header())
	}
}

// FastAPI 의 오류 그대로 (중첩 모델 자리의 객체가 아닌 값은 model_attributes_type): 필드 순서대로 모두, details 는 loc·msg·type 만.
func TestAuthorizeValidationMatchesPydantic(t *testing.T) {
	cases := []struct {
		body string
		want []string // "loc|type|msg"
	}{
		{`{}`, []string{"body.subject|missing|Field required", "body.resource|missing|Field required", "body.action|missing|Field required"}},
		{`{"subject": "x", "resource": [], "action": 1}`, []string{
			"body.subject|model_attributes_type|Input should be a valid dictionary or object to extract fields from",
			"body.resource|model_attributes_type|Input should be a valid dictionary or object to extract fields from",
			"body.action|string_type|Input should be a valid string"}},
		{`{"subject": {"identity": 5, "roles": "a", "teams": [1, "b"], "admin_teams": null}, "resource": {"kind": "run", "id": 3, "parent": "p"}, "action": null}`,
			[]string{"body.subject.identity|string_type|Input should be a valid string", "body.subject.roles|list_type|Input should be a valid list",
				"body.subject.teams.0|string_type|Input should be a valid string", "body.subject.admin_teams|list_type|Input should be a valid list",
				"body.resource.id|string_type|Input should be a valid string",
				"body.resource.parent|model_attributes_type|Input should be a valid dictionary or object to extract fields from",
				"body.action|string_type|Input should be a valid string"}},
		{`{"subject": {"identity": "u"}, "resource": {"kind": "variable", "id": "v", "parent": {"kind": "x"}}, "action": "read"}`,
			[]string{"body.resource.parent.id|missing|Field required"}},
	}
	for _, c := range cases {
		rec, out := do(t, "POST", "/internal/authorize", c.body, nil)
		e, _ := out["error"].(map[string]any)
		if rec.Code != 422 || e["code"] != "VALIDATION_ERROR" || e["message"] != "Request validation failed" {
			t.Fatalf("%s: %d %s", c.body, rec.Code, rec.Body)
		}
		var got []string
		for _, d := range e["details"].([]any) {
			m := d.(map[string]any)
			if len(m) != 3 {
				t.Errorf("details 는 loc·msg·type 만: %v", m)
			}
			var loc []string
			for _, p := range m["loc"].([]any) {
				b, _ := json.Marshal(p)
				loc = append(loc, strings.Trim(string(b), `"`))
			}
			got = append(got, strings.Join(loc, ".")+"|"+m["type"].(string)+"|"+m["msg"].(string))
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s\n got %v\nwant %v", c.body, got, c.want)
		}
	}
}

func TestRoleCeiling(t *testing.T) {
	for _, c := range []struct {
		roles []string
		want  []string
	}{
		{[]string{"administrator", "viewer"}, []string{"read", "plan", "apply", "admin"}},
		{[]string{"operator"}, []string{"read", "plan", "apply"}},
		{[]string{"viewer"}, []string{"read"}},
		{[]string{"Operator"}, []string{"read"}}, // 대소문자를 가린다 (Python 과 같다)
		{nil, []string{"read"}},
	} {
		if got := roleActions(c.roles); !slices.Equal(got, c.want) {
			t.Errorf("%v → %v", c.roles, got)
		}
	}
}

// 팀 인가가 꺼져 있으면 DB 를 보지 않고 열림, administrator 는 언제나 모든 액션.
func TestAuthorizeShortCircuits(t *testing.T) {
	s := testService()
	s.enforcement = false
	d, err := s.authorize(t.Context(), subject{identity: "u", roles: []string{"viewer"}}, resourceRef{kind: "project", id: "p"}, "apply")
	if err != nil || !d.allow || d.reason != "flag_disabled_open" || len(d.effective) != 0 {
		t.Errorf("꺼짐: %+v %v", d, err)
	}
	s.enforcement = true
	d, err = s.authorize(t.Context(), subject{roles: []string{"administrator"}}, resourceRef{kind: "project", id: "p"}, "admin")
	if err != nil || !d.allow || d.reason != "administrator_bypass" || !slices.Equal(d.effective, allActions) {
		t.Errorf("administrator: %+v %v", d, err)
	}
}

func TestWorkspaceValidators(t *testing.T) {
	for in, want := range map[string]string{"": "", " latest ": "latest", " v1.10.2 ": "v1.10.2", "1.11": "1.11", "2.0.0": "2.0.0",
		"1.9.9": "!", "abc": "!", "1": "!", "0.15": "!"} {
		got, msg := checkOpenTofuVersion(in)
		if (want == "!") != (msg != "") || want != "!" && got != want {
			t.Errorf("checkOpenTofuVersion(%q) = %q, %q", in, got, msg)
		}
	}
	for in, want := range map[string]string{"": "", " /infra/vpc/ ": "infra/vpc", "a.b/c_d-1": "a.b/c_d-1", "a//b": "!", "..": "!",
		"a/./b": "!", "a b": "!", "/": ""} {
		got, msg := checkWorkingDirectory(in)
		if (want == "!") != (msg != "") || want != "!" && got != want {
			t.Errorf("checkWorkingDirectory(%q) = %q, %q", in, got, msg)
		}
	}
}
