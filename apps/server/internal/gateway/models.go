package gateway

import (
	"fmt"
	"net/http"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// 요청 본문 모델 (Python routes/workspaces.py 의 pydantic 모델). 검증은 pydantic 처럼 필드 순서대로, 다시 쓴 JSON 은
// model_dump_json 과 같은 순서·기본값이다 (exclude_unset 이면 들어온 필드만).

type field struct {
	httpapi.Spec
	nullable       bool // X | None (null 이면 검사 없이 null)
	minLen, maxLen int  // str 길이 (0 은 없음)
	ge, le         *int64
}

type model []field

func str_(name string, def string) field {
	return field{Spec: httpapi.Spec{Name: name, Kind: httpapi.String, Default: def}}
}
func required(name string, kind httpapi.Kind) field {
	return field{Spec: httpapi.Spec{Name: name, Kind: kind, Required: true}}
}
func bool_(name string, def bool) field {
	return field{Spec: httpapi.Spec{Name: name, Kind: httpapi.Bool, Default: def}}
}
func optional(name string, kind httpapi.Kind) field {
	return field{Spec: httpapi.Spec{Name: name, Kind: kind, Default: nil}, nullable: true}
}

func (f field) between(minLen, maxLen int) field { f.minLen, f.maxLen = minLen, maxLen; return f }

func int64p(v int64) *int64 { return &v }

var (
	createWorkspace = model{
		required("name", httpapi.String), str_("description", ""),
		required("project_id", httpapi.String).between(1, 36), required("organization_id", httpapi.String).between(1, 36),
		str_("vcs_repo_url", ""), str_("vcs_branch", ""), str_("opentofu_version", "1.11.5"), str_("working_directory", ""),
		bool_("auto_apply", false), optional("tags", httpapi.StringList), optional("oidc_role_arn", httpapi.String),
		optional("vcs_provider_id", httpapi.String), str_("trigger_type", "branch"), bool_("trigger_enabled", true),
		bool_("file_trigger_enabled", false), optional("file_trigger_patterns", httpapi.StringList), bool_("pr_trigger_enabled", true),
		str_("auto_apply_mode", "disabled"), bool_("include_submodules", false), bool_("plan_ai_summary_enabled", false),
	}
	updateWorkspace = model{
		optional("name", httpapi.String), optional("description", httpapi.String), optional("vcs_repo_url", httpapi.String),
		optional("vcs_branch", httpapi.String), optional("opentofu_version", httpapi.String), optional("working_directory", httpapi.String),
		optional("tags", httpapi.StringList), optional("oidc_role_arn", httpapi.String), optional("project_id", httpapi.String).between(1, 36),
		optional("plan_ai_summary_enabled", httpapi.Bool),
	}
	// 다중 승인 설정: 일반 수정에는 없고 관리자 전용 경로로만 바꾼다
	approvalSettings = model{
		required("approval_required", httpapi.Bool),
		{Spec: httpapi.Spec{Name: "required_approvals", Kind: httpapi.Int, Default: int64(1)}, ge: int64p(1), le: int64p(10)},
	}
	createVariable = model{required("key", httpapi.String), str_("value", ""), str_("category", "terraform"),
		str_("variable_type", "string"), bool_("sensitive", false)}
	updateVariable = model{optional("value", httpapi.String), optional("sensitive", httpapi.Bool)}
	teamAccess     = model{required("team_id", httpapi.String), str_("permission", "read")}
)

func plural(n int) string {
	if n == 1 {
		return "character"
	}
	return "characters"
}

// constraint 는 pydantic 제약 오류다 (없으면 nil). input 은 바꾸기 전 원래 값이다 (pydantic 과 같다).
func (f field) constraint(v, input any, at []any) *httpapi.ValidationError {
	if s, ok := v.(string); ok {
		n := len([]rune(s))
		if f.minLen > 0 && n < f.minLen {
			return &httpapi.ValidationError{Type: "string_too_short", Loc: at, Msg: fmt.Sprintf("String should have at least %d %s", f.minLen, plural(f.minLen)),
				Input: input, Ctx: map[string]any{"min_length": f.minLen}}
		}
		if f.maxLen > 0 && n > f.maxLen {
			return &httpapi.ValidationError{Type: "string_too_long", Loc: at, Msg: fmt.Sprintf("String should have at most %d %s", f.maxLen, plural(f.maxLen)),
				Input: input, Ctx: map[string]any{"max_length": f.maxLen}}
		}
	}
	if n, ok := v.(int64); ok {
		if f.ge != nil && n < *f.ge {
			return &httpapi.ValidationError{Type: "greater_than_equal", Loc: at, Msg: fmt.Sprintf("Input should be greater than or equal to %d", *f.ge),
				Input: input, Ctx: map[string]any{"ge": *f.ge}}
		}
		if f.le != nil && n > *f.le {
			return &httpapi.ValidationError{Type: "less_than_equal", Loc: at, Msg: fmt.Sprintf("Input should be less than or equal to %d", *f.le),
				Input: input, Ctx: map[string]any{"le": *f.le}}
		}
	}
	return nil
}

// validateModel 은 본문을 검사하고 다시 쓴 JSON 을 돌려준다. 틀리면 422 를 쓰고 ok=false.
func (g *gateway) validateModel(w http.ResponseWriter, r *http.Request, m model, unsetOnly bool) ([]byte, map[string]any, bool) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		httpapi.Validation(w, errs)
		return nil, nil, false
	}
	values := map[string]any{}
	var out pyjson.Object
	for _, f := range m {
		at := []any{"body", f.Name}
		v, present := obj[f.Name]
		if !present {
			if f.Required {
				errs = append(errs, httpapi.ValidationError{Type: "missing", Loc: at, Msg: "Field required", Input: obj})
			} else if !unsetOnly {
				values[f.Name] = f.Default
				out = append(out, pyjson.Field{Key: f.Name, Value: f.Default})
			}
			continue
		}
		var value any
		if !(v == nil && f.nullable) {
			converted, verr := httpapi.Convert(v, at, f.Spec)
			if verr == nil {
				verr = f.constraint(converted, v, at)
			}
			if verr != nil {
				errs = append(errs, *verr)
				continue
			}
			value = converted
		}
		values[f.Name] = value
		out = append(out, pyjson.Field{Key: f.Name, Value: value})
	}
	if errs != nil {
		httpapi.Validation(w, errs)
		return nil, nil, false
	}
	if out == nil {
		out = pyjson.Object{}
	}
	body, err := out.MarshalJSON()
	if err != nil {
		g.writeError(w, err)
		return nil, nil, false
	}
	return body, values, true
}
