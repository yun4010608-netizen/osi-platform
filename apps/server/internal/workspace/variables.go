package workspace

import (
	"context"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// 변수(Python services/variable_service.py, schemas/variable.py, routes/projects.py·workspaces.py 의 variables),
// 실행 엔진의 변수 주입(routes/internal.py /internal/variables/inject), 프로젝트 정책 부착·실제 적용 정책(services/policy.py).
// 민감 변수는 응답에서 값만 가리고 DB 에는 평문이다 (설계 결함 14).

func (s *service) variableRoutes(mux *http.ServeMux) {
	for _, scope := range []string{"project", "workspace"} {
		base := "/api/v1/" + scope + "s/{scope_id}/variables"
		mux.HandleFunc("GET "+base, s.listVariables(scope))
		mux.HandleFunc("POST "+base, s.createVariable(scope))
		mux.HandleFunc("PATCH "+base+"/{variable_id}", s.updateVariable(scope))
		mux.HandleFunc("DELETE "+base+"/{variable_id}", s.deleteVariable(scope))
	}
	mux.HandleFunc("POST /internal/variables/inject", s.injectVariables)
	p := "/api/v1/projects/{project_id}"
	mux.HandleFunc("GET "+p+"/effective-policies", s.effectivePolicies)
	mux.HandleFunc("GET "+p+"/policies", s.projectPolicies)
	mux.HandleFunc("POST "+p+"/policies", s.attachPolicy)
	mux.HandleFunc("DELETE "+p+"/policies/{policy_id}", s.detachPolicy)
}

// key·sensitive 는 MySQL 예약어다
const variableColumns = "id, `key`, value, category, variable_type, `sensitive`, scope, scope_id, project_id, created_at, updated_at"

type variable struct {
	id, key          string
	value            sql.NullString
	category         string
	varType          sql.NullString
	sensitive        sql.NullBool
	scope, scopeID   string
	projectID        sql.NullString
	created, updated sql.NullTime
}

func scanVariable(row interface{ Scan(...any) error }) (*variable, error) {
	var v variable
	err := row.Scan(&v.id, &v.key, &v.value, &v.category, &v.varType, &v.sensitive, &v.scope, &v.scopeID, &v.projectID, &v.created, &v.updated)
	return &v, err
}

// json 은 VariableResponse.from_variable 이다 (민감하면 값은 null).
func (v *variable) json() any {
	var value any
	if !v.sensitive.Bool {
		value = nullString(v.value)
	}
	return pyjson.KV("id", v.id, "key", v.key, "value", value, "category", v.category, "variable_type", v.varType.String,
		"sensitive", v.sensitive.Bool, "scope", v.scope, "scope_id", v.scopeID, "project_id", nullString(v.projectID),
		"created_at", nullTime(v.created), "updated_at", nullTime(v.updated))
}

var (
	terraformKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)
	envKey       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// keyError 는 모델 검증기 _check_key 다 (category 가 env 가 아니면 — null 이어도 — Terraform 규칙).
func keyError(key, category any) string {
	k, ok := key.(string)
	if !ok {
		return ""
	}
	if category == "env" {
		if !envKey.MatchString(k) {
			return "env 변수 이름은 영문·숫자·_ 이고 숫자로 시작하지 않아야 합니다."
		}
	} else if !terraformKey.MatchString(k) {
		return "Terraform 변수 이름은 영문·숫자·_·- 이고 숫자로 시작하지 않아야 합니다."
	}
	return ""
}

// readVariable 은 VariableCreate (create) 또는 VariableUpdate 다. Update 는 본문에 있는 필드만.
func readVariable(r *http.Request, create bool) (map[string]any, []httpapi.ValidationError) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		return nil, errs
	}
	fields := []field{{name: "key", kind: httpapi.String, nullable: !create, min: 1, max: 255},
		{name: "value", kind: httpapi.String, nullable: true},
		{name: "category", kind: httpapi.String, nullable: !create, def: "terraform", pattern: "^(terraform|env)$"},
		{name: "variable_type", kind: httpapi.String, nullable: !create, def: "string", pattern: "^(string|number|boolean|hcl)$"},
		{name: "sensitive", kind: httpapi.Bool, nullable: !create, def: false}}
	if create {
		if _, ok := obj["key"]; !ok {
			errs = append(errs, httpapi.ValidationError{Type: "missing", Loc: []any{"body", "key"}, Msg: "Field required"})
		}
	}
	v, ferrs := readFields(obj, fields, !create)
	if errs = mergeInOrder(errs, ferrs, fields); errs != nil {
		return nil, errs
	}
	if msg := keyError(v["key"], v["category"]); msg != "" {
		return nil, []httpapi.ValidationError{valueError([]any{"body"}, msg, obj)}
	}
	return v, nil
}

// valueProblem 은 validate_variable_value 다 (400 문구, 문제없으면 "").
func valueProblem(value any, varType string) string {
	v, ok := value.(string)
	if !ok {
		return ""
	}
	switch varType {
	case "number":
		if _, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err != nil {
			return fmt.Sprintf("Variable value '%s' is not a valid number", v)
		}
	case "boolean":
		switch strings.ToLower(v) {
		case "true", "false", "1", "0":
		default:
			return fmt.Sprintf("Variable value '%s' is not a valid boolean (expected true/false/1/0)", v)
		}
	case "hcl":
		if !json.Valid([]byte(v)) && strings.Count(v, "{")+strings.Count(v, "[") != strings.Count(v, "}")+strings.Count(v, "]") {
			return "Variable value is not valid HCL (unbalanced brackets)"
		}
	}
	return ""
}

// scopeReady 는 라우트의 범위 확인이다: 프로젝트는 지우지 않은 프로젝트(404 "Project not found"), 워크스페이스는 확인하지 않는다.
func (s *service) scopeReady(w http.ResponseWriter, r *http.Request, scope, id string) bool {
	if scope == "project" {
		return s.activeProject(w, r, id) != nil
	}
	return true
}

func (s *service) listVariables(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("scope_id")
		if !s.scopeReady(w, r, scope, id) {
			return
		}
		s.replyList(w, r, func(row interface{ Scan(...any) error }) (any, error) {
			v, err := scanVariable(row)
			if err != nil {
				return nil, err
			}
			return v.json(), nil
		}, "SELECT "+variableColumns+" FROM variables WHERE scope = ? AND scope_id = ?", scope, id)
	}
}

// createVariable 은 (범위, 키, 분류) 가 같은 변수가 있으면 409 다. 유일 키가 없어 이름 잠금으로 확인과 넣기를 한 번에 한다
// (여러 인스턴스에서 같은 변수를 동시에 만들어도 하나만).
func (s *service) createVariable(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		v, errs := readVariable(r, true)
		if errs != nil {
			validationError(w, r, errs)
			return
		}
		ctx, id := r.Context(), r.PathValue("scope_id")
		if !s.scopeReady(w, r, scope, id) {
			return
		}
		q := "SELECT 1 FROM projects WHERE id = ?"
		if scope == "workspace" {
			q = "SELECT 1 FROM workspaces WHERE id = ? AND deleted_at IS NULL"
		}
		var one int
		if err := s.db.QueryRowContext(ctx, q, id).Scan(&one); errors.Is(err, sql.ErrNoRows) {
			httpError(w, r, http.StatusNotFound, fmt.Sprintf("%s not found: %s", scope, id))
			return
		} else if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		if msg := valueProblem(v["value"], v["variable_type"].(string)); msg != "" {
			httpError(w, r, http.StatusBadRequest, msg)
			return
		}
		key, category := v["key"].(string), v["category"].(string)
		var projectID any
		if scope == "project" {
			projectID = id
		}
		varID := "var_" + randomHex(12)
		dup, err := s.withNameLock(ctx, "osi-var:"+scope+"\x00"+id+"\x00"+key+"\x00"+category, func(c *sql.Conn) (bool, error) {
			err := c.QueryRowContext(ctx, "SELECT 1 FROM variables WHERE scope = ? AND scope_id = ? AND `key` = ? AND category = ? LIMIT 1",
				scope, id, key, category).Scan(&one)
			if err == nil {
				return true, nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return false, err
			}
			now := utcnow()
			_, err = c.ExecContext(ctx, "INSERT INTO variables ("+variableColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", varID, key,
				v["value"], category, v["variable_type"], v["sensitive"], scope, id, projectID, now, now)
			return false, err
		})
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		if dup {
			httpError(w, r, http.StatusConflict, fmt.Sprintf("Variable '%s' already exists in this %s for category '%s'", key, scope, category))
			return
		}
		s.replyVariable(w, r, varID, scope, id, http.StatusCreated)
	}
}

// withNameLock 은 MySQL 이름 잠금(GET_LOCK, 10초)을 잡은 한 연결로 f 를 돌린다.
func (s *service) withNameLock(ctx context.Context, name string, f func(*sql.Conn) (bool, error)) (bool, error) {
	c, err := s.db.Conn(ctx)
	if err != nil {
		return false, err
	}
	defer c.Close()
	sum := sha1.Sum([]byte(name))
	lock := "osi:" + hex.EncodeToString(sum[:]) // 이름 잠금은 64자까지
	var got sql.NullInt64
	if err := c.QueryRowContext(ctx, "SELECT GET_LOCK(?, 10)", lock).Scan(&got); err != nil {
		return false, err
	}
	if got.Int64 != 1 {
		return false, fmt.Errorf("이름 잠금을 10초 안에 잡지 못했다: %s", name)
	}
	defer c.ExecContext(context.WithoutCancel(ctx), "SELECT RELEASE_LOCK(?)", lock)
	return f(c)
}

func (s *service) replyVariable(w http.ResponseWriter, r *http.Request, varID, scope, id string, status int) {
	v, err := scanVariable(s.db.QueryRowContext(r.Context(), "SELECT "+variableColumns+" FROM variables WHERE id = ? AND scope = ? AND scope_id = ?",
		varID, scope, id))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Variable not found")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, status, v.json())
}

// updateVariable 은 본문에 있고 null 이 아닌 필드만 바꾼다. 값·형식이 본문에 있으면 바뀐 뒤의 값을 검증한다. 중복은 보지 않는다 (Python 과 같다).
func (s *service) updateVariable(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, errs := readVariable(r, false)
		if errs != nil {
			validationError(w, r, errs)
			return
		}
		ctx, id, varID := r.Context(), r.PathValue("scope_id"), r.PathValue("variable_id")
		if !s.scopeReady(w, r, scope, id) {
			return
		}
		cur, err := scanVariable(s.db.QueryRowContext(ctx, "SELECT "+variableColumns+" FROM variables WHERE id = ? AND scope = ? AND scope_id = ?",
			varID, scope, id))
		if errors.Is(err, sql.ErrNoRows) {
			httpError(w, r, http.StatusNotFound, "Variable not found")
			return
		}
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		_, hasType := u["variable_type"]
		_, hasValue := u["value"]
		if hasType || hasValue {
			newType, newValue := any(cur.varType.String), any(nullString(cur.value))
			if hasType {
				newType = u["variable_type"]
			}
			if hasValue {
				newValue = u["value"]
			}
			if nv, _ := newValue.(string); nv != "" { // falsy 면 검증하지 않는다
				if msg := valueProblem(nv, pyStr(newType)); msg != "" {
					httpError(w, r, http.StatusBadRequest, msg)
					return
				}
			}
		}
		sets, args := []string{}, []any{}
		for _, name := range []string{"key", "value", "category", "variable_type", "sensitive"} {
			if val, ok := u[name]; ok && val != nil {
				col := name
				if name == "key" || name == "sensitive" {
					col = "`" + name + "`"
				}
				sets, args = append(sets, col+" = ?"), append(args, val)
			}
		}
		sets, args = append(sets, "updated_at = ?"), append(args, utcnow(), varID)
		if _, err := s.db.ExecContext(ctx, "UPDATE variables SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...); err != nil {
			internalError(w, r, s.log, err)
			return
		}
		s.replyVariable(w, r, varID, scope, id, http.StatusOK)
	}
}

func (s *service) deleteVariable(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("scope_id")
		if s.scopeReady(w, r, scope, id) {
			s.deleteOr404(w, r, "Variable not found", "DELETE FROM variables WHERE id = ? AND scope = ? AND scope_id = ?",
				r.PathValue("variable_id"), scope, id)
		}
	}
}

// injectVariables 는 실행 엔진이 Run 에 넣을 변수다: 조직 → 변수 세트 → 프로젝트 → 워크스페이스 순서로 (키, 분류) 마다 마지막 값이 이긴다
// (자리는 처음 나온 곳 — Python dict 와 같다).
func (s *service) injectVariables(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		if errs[0].Type == "model_attributes_type" { // 본문이 dict[str, Any] 다
			errs[0].Type, errs[0].Msg = "dict_type", "Input should be a valid dictionary"
		}
		validationError(w, r, errs)
		return
	}
	wsID, projectID, orgID := obj["workspace_id"], obj["project_id"], obj["organization_id"]
	if !truthy(wsID) || !truthy(projectID) {
		httpError(w, r, http.StatusBadRequest, "workspace_id and project_id are required")
		return
	}
	ctx := r.Context()
	type pick struct {
		q    string
		args []any
	}
	picks := []pick{}
	if truthy(orgID) {
		picks = append(picks, pick{"scope = 'organization' AND scope_id = ?", []any{orgID}})
	}
	picks = append(picks, pick{"scope = 'variable_set' AND scope_id IN (SELECT variable_set_id FROM variable_set_assignments WHERE workspace_id = ?)",
		[]any{wsID}}, pick{"scope = 'project' AND scope_id = ?", []any{projectID}}, pick{"scope = 'workspace' AND scope_id = ?", []any{wsID}})
	var order []string
	seen := map[string]*variable{}
	for _, p := range picks {
		rows, err := s.db.QueryContext(ctx, "SELECT "+variableColumns+" FROM variables WHERE "+p.q, p.args...)
		if err != nil {
			internalError(w, r, s.log, err)
			return
		}
		for rows.Next() {
			v, err := scanVariable(rows)
			if err != nil {
				rows.Close()
				internalError(w, r, s.log, err)
				return
			}
			k := v.key + "\x00" + v.category
			if _, ok := seen[k]; !ok {
				order = append(order, k)
			}
			seen[k] = v
		}
		rows.Close()
	}
	var lines []string
	env := []any{}
	for _, k := range order {
		v := seen[k]
		if !v.value.Valid {
			continue
		}
		val := v.value.String
		if v.category == "terraform" {
			switch v.varType.String {
			case "string":
				lines = append(lines, fmt.Sprintf(`%s = "%s"`, v.key, strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(val)))
			case "number", "hcl":
				lines = append(lines, v.key+" = "+val)
			case "boolean":
				b := "false"
				if l := strings.ToLower(val); l == "true" || l == "1" {
					b = "true"
				}
				lines = append(lines, v.key+" = "+b)
			}
		}
		switch v.category {
		case "env":
			env = setPair(env, v.key, val)
		case "terraform":
			env = setPair(env, "TF_VAR_"+v.key, val)
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("tfvars_content", strings.Join(lines, "\n"), "env_vars", pyjson.KV(env...)))
}

// setPair 는 순서 있는 키·값 목록에 넣는다 (있으면 값만 바꾼다 — Python dict 처럼 자리는 그대로).
func setPair(pairs []any, k string, v any) []any {
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i] == k {
			pairs[i+1] = v
			return pairs
		}
	}
	return append(pairs, k, v)
}

// truthy 는 Python 의 bool(x) 다 (본문 값: 문자열·숫자·불·목록·객체).
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case string:
		return x != ""
	case bool:
		return x
	case json.Number:
		f, _ := x.Float64()
		return f != 0
	case []any:
		return len(x) > 0
	case map[string]any:
		return len(x) > 0
	}
	return true
}

// policiesJSON 은 정책 행을 읽어 응답 목록으로 만든다.
func (s *service) policiesJSON(ctx context.Context, q string, args ...any) ([]pyjson.Object, []string, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var out []pyjson.Object
	var ids []string
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, nil, err
		}
		out, ids = append(out, p), append(ids, p[0].Value.(string)) // 첫 필드가 id
	}
	return out, ids, rows.Err()
}

// effectivePolicies 는 실행 엔진이 plan 뒤 평가할 정책이다: 조직 범위 enabled ∪ 부착된 enabled (id 로 합치고 자리는 처음).
func (s *service) effectivePolicies(w http.ResponseWriter, r *http.Request) {
	p := s.activeProject(w, r, r.PathValue("project_id"))
	if p == nil {
		return
	}
	ctx := r.Context()
	org, orgIDs, err := s.policiesJSON(ctx, "SELECT "+policyColumns+" FROM policies WHERE organization_id = ? AND scope = 'organization'"+
		" AND enabled IS true", p.org)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	attached, attachedIDs, err := s.policiesJSON(ctx, "SELECT "+prefixed("p.", policyColumns)+" FROM policies p JOIN project_policy pp"+
		" ON pp.policy_id = p.id WHERE pp.project_id = ? AND p.enabled IS true", p.id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	var order []string
	byID := map[string]pyjson.Object{}
	for i, pol := range append(org, attached...) {
		id := append(orgIDs, attachedIDs...)[i]
		if _, ok := byID[id]; !ok {
			order = append(order, id)
		}
		byID[id] = pol
	}
	out := []any{}
	for _, id := range order {
		out = append(out, byID[id])
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("policies", out, "total", len(out)))
}

func prefixed(prefix, columns string) string {
	return prefix + strings.ReplaceAll(columns, ", ", ", "+prefix)
}

func (s *service) projectPolicies(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("project_id")
	if s.activeProject(w, r, id) == nil {
		return
	}
	list, _, err := s.policiesJSON(r.Context(), "SELECT "+prefixed("p.", policyColumns)+" FROM policies p JOIN project_policy pp"+
		" ON pp.policy_id = p.id WHERE pp.project_id = ? ORDER BY p.name", id)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	items := []any{}
	for _, p := range list {
		items = append(items, p)
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("items", items, "total", len(items)))
}

// attachPolicy 는 프로젝트에 정책을 붙인다. 중복은 유일 키(uq_project_policy)로 409.
func (s *service) attachPolicy(w http.ResponseWriter, r *http.Request) {
	v, ok := readStrings(w, r, str{name: "policy_id", required: true, min: 1, max: 36})
	if !ok {
		return
	}
	ctx, projectID, policyID := r.Context(), r.PathValue("project_id"), *v["policy_id"]
	if s.activeProject(w, r, projectID) == nil {
		return
	}
	var one int
	if err := s.db.QueryRowContext(ctx, "SELECT 1 FROM policies WHERE id = ?", policyID).Scan(&one); errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Policy not found")
		return
	} else if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	id, now := "pp_"+randomHex(12), utcnow()
	_, err := s.db.ExecContext(ctx, "INSERT INTO project_policy (id, project_id, policy_id, created_at) VALUES (?, ?, ?, ?)", id, projectID, policyID, now)
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, "이미 부착된 정책입니다.")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	httpapi.JSON(w, http.StatusCreated, pyjson.KV("id", id, "project_id", projectID, "policy_id", policyID, "created_at", naiveISO(now)))
}

func (s *service) detachPolicy(w http.ResponseWriter, r *http.Request) {
	s.deleteOr404(w, r, "부착된 정책을 찾을 수 없습니다.", "DELETE FROM project_policy WHERE project_id = ? AND policy_id = ?",
		r.PathValue("project_id"), r.PathValue("policy_id"))
}
