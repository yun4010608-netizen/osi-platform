package gateway

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	"osi/internal/pyjson"
	"osi/internal/pytime"
)

// TFC 호환 API (/api/v2, Python routes/tfc_compat.py): OpenTofu CLI 의 remote·cloud 백엔드가 부르는 20개. 응답은 JSON:API 꼴,
// 오류는 {"errors": [{"status", "title"}]}. 백엔드에는 Authorization 헤더만 넘기고(승인만 subject 헤더도) 다시 보내지 않는다.
// 백엔드 응답은 Python 이 json.loads 한 값처럼 다룬다 (pyjson.Loads): Python 이 AttributeError·JSONDecodeError 로
// 500 을 내는 곳은 여기서도 500 이다 (오류를 돌려주면 tfc 가 writeError 로).

// tfcError 는 Python _err(status, msg) 다. title 은 백엔드의 detail 을 그대로 넘길 때 문자열이 아닐 수 있다.
type tfcError struct {
	status int
	title  any
}

func (e tfcError) Error() string { return pyStr(e.title, "") }

func (g *gateway) tfc(h func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		var te tfcError
		if errors.As(err, &te) {
			err = tfcJSON(w, te.status, pyjson.KV("errors", []any{pyjson.KV("status", strconv.Itoa(te.status), "title", te.title)}))
		}
		if err != nil {
			g.writeError(w, err)
		}
	}
}

// tfcJSON 은 Starlette JSONResponse 다. 오류는 본문을 만들지 못한 때뿐이다 (그때는 아직 아무것도 쓰지 않았다).
func tfcJSON(w http.ResponseWriter, status int, v any) error {
	body, err := pyjson.Compact(v)
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	w.Write(body)
	return nil
}

// ── 백엔드 호출 ──

type upstream struct {
	status int
	body   []byte
}

// json 은 httpx Response.json() 이다.
func (u *upstream) json() (any, error) { return pyjson.Loads(u.body) }

// callError 는 httpx 예외의 갈래다: ConnectError, TimeoutException(연결 시간 초과 포함), 그 밖.
type callError struct {
	kind string
	err  error
}

func (e callError) Error() string { return e.kind + ": " + e.err.Error() }

// tfcCall 은 Python 의 httpx.AsyncClient(timeout=...) 호출 하나다. body 가 []byte 면 content= (그대로), 그 밖은
// json= (json.dumps 기본 형식).
func (g *gateway) tfcCall(r *http.Request, timeout time.Duration, method, target string, headers map[string]string, body any) (*upstream, error) {
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	var rd io.Reader = http.NoBody
	raw, isRaw := body.([]byte)
	switch {
	case isRaw:
		rd = bytes.NewReader(raw)
	case body != nil:
		rd = strings.NewReader(pyjson.Dumps(body))
	}
	req, err := http.NewRequestWithContext(ctx, method, target, rd)
	if err != nil {
		return nil, callError{"other", err}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if body != nil && !isRaw {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.client.Do(req)
	if err == nil {
		defer resp.Body.Close()
		var data []byte
		if data, err = io.ReadAll(resp.Body); err == nil {
			return &upstream{resp.StatusCode, data}, nil
		}
	}
	var ne net.Error
	var oe *net.OpError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &ne) && ne.Timeout():
		return nil, callError{"timeout", err}
	case errors.As(err, &oe) && oe.Op == "dial":
		return nil, callError{"connect", err}
	}
	return nil, callError{"other", err}
}

// upstreamError 는 Python 의 except ConnectError(502)·TimeoutException(504)·Exception(502) 이다.
func (g *gateway) upstreamError(err error, service string) error {
	var ce callError
	errors.As(err, &ce)
	switch ce.kind {
	case "connect":
		return tfcError{http.StatusBadGateway, "upstream service unavailable"}
	case "timeout":
		return tfcError{http.StatusGatewayTimeout, "upstream service timeout"}
	}
	g.log.Error(fmt.Sprintf("%s 호출 실패: %v", service, err))
	return tfcError{http.StatusBadGateway, "upstream service error"}
}

func (g *gateway) url(b backend, path string) string { return g.cfg.backends[b] + path }

func authHeader(r *http.Request) map[string]string {
	return map[string]string{"Authorization": r.Header.Get("Authorization")}
}

// ── Python 값 다루기 ──

// dict 는 Python 이 .get 을 부르는 값이다: dict 가 아니면 AttributeError.
func dict(v any) (pyjson.Object, error) {
	if o, ok := v.(pyjson.Object); ok {
		return o, nil
	}
	return nil, fmt.Errorf("%T 에 .get 이 없다", v)
}

// oget 은 dict.get(key, def) 다.
func oget(o pyjson.Object, key string, def any) any {
	for _, f := range o {
		if f.Key == key {
			return f.Value
		}
	}
	return def
}

// in 은 Python `v in list` 다 (목록은 문자열이라 문자열만 같을 수 있다).
func in(list []string, v any) bool {
	s, ok := v.(string)
	return ok && slices.Contains(list, s)
}

// reason 은 Python _detail 이다: detail, 없으면 workspace 서비스 꼴의 error.message(문자열일 때), 없으면 def.
func reason(o pyjson.Object, def any) any {
	if e, ok := oget(o, "error", nil).(pyjson.Object); ok && oget(o, "detail", missing) == missing {
		if m, ok := oget(e, "message", nil).(string); ok {
			return m
		}
	}
	return oget(o, "detail", def)
}

// forwardOrErr 는 Python _forward_or_err 다: 성공이면 응답 JSON, 아니면 tfcError.
func forwardOrErr(resp *upstream, notFound string) (any, error) {
	detail := func(def any) (any, error) {
		v, err := resp.json()
		if err != nil {
			return nil, err
		}
		o, err := dict(v)
		if err != nil {
			return nil, err
		}
		return reason(o, def), nil
	}
	switch {
	case resp.status == http.StatusNotFound:
		return nil, tfcError{http.StatusNotFound, notFound}
	case resp.status == http.StatusConflict:
		d, err := detail("conflict")
		if err != nil {
			return nil, err
		}
		return nil, tfcError{http.StatusConflict, d}
	case resp.status >= 500:
		return nil, tfcError{http.StatusBadGateway, "upstream service unavailable"}
	case resp.status >= 400:
		d, err := detail("bad request")
		if err != nil {
			return nil, err
		}
		return nil, tfcError{resp.status, d}
	}
	return resp.json()
}

// forwardDict 는 forwardOrErr 뒤에 result.get 을 부르는 곳이다.
func forwardDict(resp *upstream, notFound string) (pyjson.Object, error) {
	v, err := forwardOrErr(resp, notFound)
	if err != nil {
		return nil, err
	}
	return dict(v)
}

// iso 는 Python _iso 다: 비었으면 1970, 시간대 표시(Z 또는 10자 뒤의 +)가 없으면 Z 를 붙인다.
func iso(v any) string {
	if !truthy(v) {
		return "1970-01-01T00:00:00Z"
	}
	s := pyStr(v, "")
	if rs := []rune(s); strings.HasSuffix(s, "Z") || len(rs) > 10 && strings.ContainsRune(string(rs[10:]), '+') {
		return s
	}
	return s + "Z"
}

// baseURL 은 Python 의 f"{scheme}://{host}" 다 (Host 에 443 이나 점이 있으면 https).
func baseURL(r *http.Request) string {
	scheme := "http"
	if strings.Contains(r.Host, "443") || strings.Contains(r.Host, ".") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (g *gateway) signedURL(purpose, resource string, seconds int64) (int64, string) {
	expires := time.Now().Unix() + seconds
	return expires, g.sign(purpose, resource, expires)
}

// pyIsSpace 는 Python str.isspace 다 (Go 의 공백에 \x1c~\x1f 가 더 있다).
func pyIsSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// pyIntArg 는 Python int(문자열) 이다: 앞뒤 공백, 부호, 숫자 사이 밑줄. 아주 큰 값은 잘라도 슬라이스 결과가 같다.
// shortcut: ASCII 숫자만 받는다 (Python 은 다른 문자 체계의 숫자도 받는다).
func pyIntArg(s string) (int, error) {
	// int() 가 건너뛰는 공백은 ASCII 공백과 ASCII 밖의 유니코드 공백이다 (str.strip 과 달리 \x1c~\x1f 는 아니다)
	t := strings.TrimFunc(s, func(r rune) bool { return strings.ContainsRune(" \t\n\v\f\r", r) || r > 127 && unicode.IsSpace(r) })
	neg := strings.HasPrefix(t, "-")
	t = strings.TrimLeft(t[:min(len(t), 1)], "+-") + t[min(len(t), 1):]
	if t == "" || t[0] == '_' || t[len(t)-1] == '_' || strings.Contains(t, "__") {
		return 0, fmt.Errorf("invalid literal for int() with base 10: %q", s)
	}
	n := 0
	for _, c := range t {
		switch {
		case c == '_':
		case c >= '0' && c <= '9':
			n = min(n*10+int(c-'0'), math.MaxInt32)
		default:
			return 0, fmt.Errorf("invalid literal for int() with base 10: %q", s)
		}
	}
	if neg {
		n = -n
	}
	return n, nil
}

// pySlice 는 Python b[offset:][:limit] 이다 (음수는 끝에서부터).
func pySlice(b []byte, offset, limit int) []byte {
	clamp := func(i, n int) int {
		if i < 0 {
			return max(i+n, 0)
		}
		return min(i, n)
	}
	b = b[clamp(offset, len(b)):]
	return b[:clamp(limit, len(b))]
}

// pyB64Decode 는 Python base64.b64decode(str) 다 (validate=False): 알파벳 밖 문자는 버리고, 패딩이 차면 거기서 멈춘다.
func pyB64Decode(s string) ([]byte, bool) {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	var out []byte
	var acc uint32
	quad, pads := 0, 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= utf8.RuneSelf {
			return nil, false // str 인자는 ASCII 만 (ValueError)
		}
		if c == '=' {
			if pads++; quad >= 2 && quad+pads >= 4 {
				return out, true
			}
			continue
		}
		v := strings.IndexByte(alphabet, c)
		if v < 0 {
			continue
		}
		pads = 0
		acc = acc<<6 | uint32(v)
		switch quad {
		case 1:
			out = append(out, byte(acc>>4))
		case 2:
			out = append(out, byte(acc>>2))
		case 3:
			out = append(out, byte(acc))
		}
		quad = (quad + 1) % 4
	}
	return out, quad == 0
}

// loadsBytes 는 Python json.loads(bytes) 다: UTF-8 이어야 하고 BOM 은 건너뛴다.
// shortcut: UTF-16·32 감지는 없다 (OpenTofu 는 UTF-8 로 보낸다).
func loadsBytes(b []byte) (any, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if !utf8.Valid(b) {
		return nil, errors.New("UTF-8 이 아니다")
	}
	return pyjson.Loads(b)
}

// pyUUIDHex 는 uuid.uuid4().hex 다.
func pyUUIDHex() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return hex.EncodeToString(b[:])
}

// ── 범위·권한 ──

func tfcScope(u *user) (string, []string) {
	if u == nil {
		return "", nil
	}
	return u.ScopeType, u.ScopeResources
}

// getWsByID 는 Python _get_ws_by_id 다: 실패하면 무엇이든 nil.
func (g *gateway) getWsByID(r *http.Request, wsID string, headers map[string]string) any {
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet, g.url(workspace, "/api/v1/workspaces/"+url.PathEscape(wsID)), headers, nil)
	if err != nil || resp.status != http.StatusOK {
		if err != nil {
			g.log.Error(fmt.Sprintf("Workspace ID 조회 실패: %v", err))
		}
		return nil
	}
	v, err := resp.json()
	if err != nil {
		return nil
	}
	return v
}

// checkWsScope 는 Python _check_ws_scope 다: API 토큰의 workspace·project 범위.
func (g *gateway) checkWsScope(r *http.Request, wsID any, headers map[string]string) error {
	scopeType, resources := tfcScope(userFrom(r))
	switch {
	case scopeType == "workspace" && len(resources) > 0:
		if !in(resources, wsID) {
			return tfcError{http.StatusForbidden, fmt.Sprintf(`token does not have access to workspace "%s"`, pyStr(wsID, ""))}
		}
	case scopeType == "project" && len(resources) > 0:
		info := g.getWsByID(r, pyStr(wsID, ""), headers)
		if !truthy(info) {
			return nil
		}
		o, err := dict(info)
		if err != nil {
			return err
		}
		if project := oget(o, "project_name", ""); truthy(project) && !in(resources, project) {
			return tfcError{http.StatusForbidden, fmt.Sprintf(`token does not have access to project "%s"`, pyStr(project, ""))}
		}
	}
	return nil
}

func (g *gateway) tfcAuthorize(r *http.Request, action, kind, id string) error {
	if status, detail := g.authorizeStatus(r, action, kind, id); status != 0 {
		return tfcError{status, detail}
	}
	return nil
}

// checkWrite 는 Python _check_write 다: operator 이상 + 리소스에 대한 action 권한 (v1 과 같은 기준).
func (g *gateway) checkWrite(r *http.Request, action, kind, id string) error {
	var roles []string
	if u := userFrom(r); u != nil {
		roles = u.Roles
	}
	if highestLevel(roles) < roleLevel["operator"] {
		return tfcError{http.StatusForbidden, "operator or administrator role required"}
	}
	return g.tfcAuthorize(r, action, kind, id)
}

func cliUser(u *user) string {
	if u == nil {
		return "unknown"
	}
	return or(u.Username, or(u.Email, "unknown"))
}

// lockHolderMessage 는 Python _lock_holder_message 다: lock 서비스의 잠금 정보를 CLI 가 보일 한 줄로.
func lockHolderMessage(resp *upstream, def string) (any, error) {
	v, err := resp.json()
	if err != nil {
		return def, nil
	}
	o, err := dict(v)
	if err != nil {
		return nil, err
	}
	detail := oget(o, "detail", pyjson.Object{})
	d, ok := detail.(pyjson.Object)
	if !ok {
		return or(pyStr(detail, ""), def), nil
	}
	info := oget(d, "lock_info", nil)
	if !truthy(info) {
		info = pyjson.Object{}
	}
	lockInfo, err := dict(info)
	if err != nil {
		return nil, err
	}
	holder := oget(lockInfo, "run_id", nil)
	if !truthy(holder) {
		holder = oget(lockInfo, "locked_by", nil)
	}
	if truthy(holder) {
		return "workspace is locked by " + pyStr(holder, ""), nil
	}
	return oget(d, "message", def), nil
}

// ── 라우트 ──

func (g *gateway) tfcRoutes(add func(line int, method, path string, h http.HandlerFunc)) {
	ok := func(w http.ResponseWriter, r *http.Request) error {
		return tfcJSON(w, http.StatusOK, pyjson.KV("status", "ok"))
	}
	// go-tfe 는 ping 응답의 TFP-API-Version 을 서버 API 버전으로 읽는다 (OpenTofu cloud 블록은 2.5 이상만 받는다)
	ping := func(w http.ResponseWriter, r *http.Request) error {
		w.Header().Set("TFP-API-Version", "2.5")
		return ok(w, r)
	}
	add(209, "GET", "/api/v2/ping", g.tfc(ping))
	add(215, "GET", "/api/v2/", g.tfc(ok))
	add(221, "GET", "/api/v2/workspaces/{ws_id}/current-state-version", g.tfc(g.tfcCurrentStateVersion))
	add(280, "GET", "/api/v2/workspaces/{ws_id}/current-state-version-outputs", g.tfc(g.tfcCurrentOutputs))
	add(281, "GET", "/api/v2/state-versions/{sv_id}/download", g.tfc(g.tfcDownloadState))
	add(319, "POST", "/api/v2/workspaces/{ws_id}/state-versions", g.tfc(g.tfcCreateStateVersion))
	add(390, "POST", "/api/v2/workspaces/{ws_id}/actions/lock", g.tfc(g.tfcLock)) // TFC 와 같은 경로 (go-tfe)
	add(439, "POST", "/api/v2/workspaces/{ws_id}/actions/unlock", g.tfc(g.tfcUnlock))
	add(488, "POST", "/api/v2/workspaces/{ws_id}/configuration-versions", g.tfc(g.tfcCreateConfigurationVersion))
	add(541, "PUT", "/api/v2/configuration-versions/{cv_id}/upload", g.tfc(g.tfcUploadConfiguration))
	add(568, "GET", "/api/v2/configuration-versions/{cv_id}", g.tfc(g.tfcGetConfigurationVersion))
	add(594, "POST", "/api/v2/runs", g.tfc(g.tfcCreateRun))
	add(677, "GET", "/api/v2/runs/{run_id}", g.tfc(g.tfcGetRun))
	add(813, "GET", "/api/v2/plans/{plan_id}", g.tfc(g.tfcGetPlan))
	add(880, "GET", "/api/v2/plans/{plan_id}/log/{signature}", g.tfc(g.tfcPlanLog))
	add(921, "POST", "/api/v2/runs/{run_id}/actions/apply", g.tfc(g.tfcApply))
	add(967, "GET", "/api/v2/account/details", g.tfc(g.tfcAccount))
	add(989, "GET", "/api/v2/organizations/{org_name}", g.tfc(g.tfcOrganization))
	add(1008, "GET", "/api/v2/organizations/{org_name}/entitlement-set", g.tfc(g.tfcEntitlements))
	add(1025, "GET", "/api/v2/organizations/{org_name}/workspaces/{ws_name}", g.tfc(g.tfcWorkspace))
}

func stateVersion(id string, attrs pyjson.Object) pyjson.Object {
	return pyjson.KV("data", pyjson.KV("id", id, "type", "state-versions", "attributes", attrs))
}

func (g *gateway) tfcCurrentStateVersion(w http.ResponseWriter, r *http.Request) error {
	wsID, headers := r.PathValue("ws_id"), authHeader(r)
	if err := g.checkWsScope(r, wsID, headers); err != nil {
		return err
	}
	// 받을 수 있는 다운로드 URL 을 내주므로 그 워크스페이스를 읽을 수 있어야 한다 (v1 state 와 같다)
	if err := g.tfcAuthorize(r, "read", "workspace", wsID); err != nil {
		return err
	}
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet, g.url(state, "/api/v1/state/"+url.PathEscape(wsID)), headers, nil)
	if err != nil {
		return g.upstreamError(err, "State Manager")
	}
	result, err := forwardDict(resp, "state version not found")
	if err != nil {
		return err
	}
	svID := "sv-" + wsID
	createdAt := oget(result, "created_at", "")
	if !truthy(createdAt) {
		createdAt = pytime.IsoFormat(time.Now().UTC())
	}
	ts, sig := g.signedURL("state-download", svID, 300)
	download := fmt.Sprintf("%s/api/v2/state-versions/%s/download?ts=%d&sig=%s", baseURL(r), svID, ts, sig)
	return tfcJSON(w, http.StatusOK, stateVersion(svID, pyjson.KV("serial", oget(result, "serial", pyjson.Int("0")),
		"created-at", createdAt, "hosted-state-download-url", download, "download-url", download, "status", "finalized",
		"size", oget(result, "size", oget(result, "size_bytes", pyjson.Int("0"))))))
}

// tfcCurrentOutputs 는 최신 state 의 output 이름 목록이다 (cloud 블록의 tofu output). detailed-type 이 없으면 CLI 가
// state 전체를 받아 값을 읽으므로 값(민감한 값 포함)은 내주지 않는다.
func (g *gateway) tfcCurrentOutputs(w http.ResponseWriter, r *http.Request) error {
	wsID, headers := r.PathValue("ws_id"), authHeader(r)
	if err := g.checkWsScope(r, wsID, headers); err != nil {
		return err
	}
	if err := g.tfcAuthorize(r, "read", "workspace", wsID); err != nil {
		return err
	}
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet, g.url(state, "/api/v1/state/"+url.PathEscape(wsID)), headers, nil)
	if err != nil {
		return g.upstreamError(err, "State Manager")
	}
	if resp.status == http.StatusNotFound { // state 가 아직 없다: output 도 없다
		return tfcJSON(w, http.StatusOK, pyjson.KV("data", []any{}))
	}
	result, err := forwardDict(resp, "state version not found")
	if err != nil {
		return err
	}
	st := oget(result, "data", result)
	if s, ok := st.(string); ok {
		if st, err = pyjson.Loads([]byte(s)); err != nil {
			st = nil
		}
	}
	items := []any{}
	if o, ok := st.(pyjson.Object); ok {
		if outputs, ok := oget(o, "outputs", nil).(pyjson.Object); ok {
			for _, f := range outputs {
				value, _ := f.Value.(pyjson.Object)
				items = append(items, pyjson.KV("id", "wsout-"+wsID+"-"+f.Key, "type", "state-version-outputs",
					"attributes", pyjson.KV("name", f.Key, "sensitive", value != nil && truthy(oget(value, "sensitive", nil)))))
			}
		}
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", items))
}

func (g *gateway) tfcDownloadState(w http.ResponseWriter, r *http.Request) error {
	svID, headers := r.PathValue("sv_id"), authHeader(r)
	wsID := strings.TrimPrefix(svID, "sv-")
	// 서명 URL 은 current-state-version 이 검사하고 내준 것이라 미들웨어가 서명만 보고 통과시킨다 (사용자 없음).
	// Bearer 로 오면 여기서 같은 검사를 한다
	if userFrom(r) != nil {
		if err := g.checkWsScope(r, wsID, headers); err != nil {
			return err
		}
		if err := g.tfcAuthorize(r, "read", "workspace", wsID); err != nil {
			return err
		}
	}
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet, g.url(state, "/api/v1/state/"+url.PathEscape(wsID)), headers, nil)
	if err != nil {
		return g.upstreamError(err, "State Manager")
	}
	if resp.status == http.StatusNotFound {
		return tfcError{http.StatusNotFound, fmt.Sprintf(`state version "%s" not found`, svID)}
	}
	v, err := resp.json()
	if err != nil {
		return err
	}
	result, err := dict(v)
	if err != nil {
		return err
	}
	if resp.status >= 400 {
		return tfcError{resp.status, reason(result, "bad request")}
	}
	data := oget(result, "data", result)
	if s, ok := data.(string); ok {
		if parsed, err := pyjson.Loads([]byte(s)); err == nil {
			data = parsed
		}
	}
	return tfcJSON(w, http.StatusOK, data)
}

func (g *gateway) tfcCreateStateVersion(w http.ResponseWriter, r *http.Request) error {
	wsID, headers := r.PathValue("ws_id"), authHeader(r)
	if err := g.checkWsScope(r, wsID, headers); err != nil {
		return err
	}
	if err := g.checkWrite(r, "apply", "workspace", wsID); err != nil {
		return err
	}
	attrs, err := bodyPath(r, "data", "attributes")
	if err != nil {
		return err
	}
	serial, raw := oget(attrs, "serial", nil), oget(attrs, "state", nil)
	// TFE 와 같은 문구: go-tfe 의 StateVersions.Upload(cloud 블록)는 이 문구를 받으면 state 를 본문에 넣어 다시 보낸다
	if serial == nil {
		return tfcError{http.StatusUnprocessableEntity, "param is missing or the value is empty: serial"}
	}
	if raw == nil {
		return tfcError{http.StatusUnprocessableEntity, "param is missing or the value is empty: state"}
	}
	// state 서비스는 받은 본문을 그대로 tfstate 로 저장한다: CLI 가 올린 tfstate 바이트를 그대로 보낸다
	s, _ := raw.(string) // 문자열이 아니면 Python 은 TypeError → 아래에서 422
	content, valid := pyB64Decode(s)
	if valid {
		v, err := loadsBytes(content)
		_, isObj := v.(pyjson.Object)
		valid = err == nil && isObj
	}
	if !valid {
		return tfcError{http.StatusUnprocessableEntity, "state must be a base64-encoded tfstate"}
	}
	if sum := oget(attrs, "md5", nil); truthy(sum) {
		if want, ok := sum.(string); !ok || want != fmt.Sprintf("%x", md5.Sum(content)) {
			return tfcError{http.StatusUnprocessableEntity, "state md5 does not match"}
		}
	}
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodPut, g.url(state, "/api/v1/state/"+url.PathEscape(wsID)), headers, content)
	if err != nil {
		return g.upstreamError(err, "State Manager")
	}
	result, err := forwardDict(resp, "state version not found")
	if err != nil {
		return err
	}
	// 응답은 state 서비스의 StateVersion. id 는 current-state-version·download 와 같다 (워크스페이스의 최신 상태)
	svID := "sv-" + wsID
	return tfcJSON(w, http.StatusOK, stateVersion(svID, pyjson.KV("serial", oget(result, "serial", serial),
		"created-at", iso(oget(result, "created_at", nil)), "download-url", "/api/v2/state-versions/"+svID+"/download",
		"size", oget(result, "size_bytes", pyjson.Int("0")))))
}

// bodyPath 는 Python 의 (await request.json()).get(a, {}).get(b, {}) ... 다.
func bodyPath(r *http.Request, keys ...string) (pyjson.Object, error) {
	raw, err := readBody(r)
	if err != nil {
		return nil, err
	}
	v, err := loadsBytes(raw)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		o, err := dict(v)
		if err != nil {
			return nil, err
		}
		v = oget(o, k, pyjson.Object{})
	}
	return dict(v)
}

func lockedWorkspace(wsID string, locked bool, name any) pyjson.Object {
	return pyjson.KV("data", pyjson.KV("id", wsID, "type", "workspaces", "attributes", pyjson.KV("locked", locked, "name", name)))
}

func (g *gateway) tfcLock(w http.ResponseWriter, r *http.Request) error {
	wsID, headers := r.PathValue("ws_id"), authHeader(r)
	if err := g.checkWsScope(r, wsID, headers); err != nil {
		return err
	}
	if err := g.checkWrite(r, "apply", "workspace", wsID); err != nil {
		return err
	}
	// 잠금 소유자는 CLI 사용자 (같은 사람은 다시 잡을 수 있고, 다른 사람은 409)
	username := cliUser(userFrom(r))
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodPost, g.url(lock, "/api/v1/locks/"+url.PathEscape(wsID)+"/lock"), headers,
		pyjson.KV("user_id", username, "run_id", "cli:"+username, "operation", "cli"))
	if err != nil {
		return g.upstreamError(err, "Lock Manager")
	}
	if resp.status == http.StatusConflict {
		msg, err := lockHolderMessage(resp, "workspace already locked")
		if err != nil {
			return err
		}
		return tfcError{http.StatusConflict, msg}
	}
	result, err := forwardDict(resp, "workspace not found")
	if err != nil {
		return err
	}
	return tfcJSON(w, http.StatusOK, lockedWorkspace(wsID, true, oget(result, "name", wsID)))
}

func (g *gateway) tfcUnlock(w http.ResponseWriter, r *http.Request) error {
	wsID, headers := r.PathValue("ws_id"), authHeader(r)
	if err := g.checkWsScope(r, wsID, headers); err != nil {
		return err
	}
	if err := g.checkWrite(r, "apply", "workspace", wsID); err != nil {
		return err
	}
	// 자기 잠금만 푼다. 다른 사람(또는 Run)의 잠금은 lock 서비스가 403 → 관리자가 강제 해제
	username := cliUser(userFrom(r))
	q := url.Values{"run_id": {"cli:" + username}, "user_id": {username}}
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodDelete,
		g.url(lock, "/api/v1/locks/"+url.PathEscape(wsID)+"/lock?"+q.Encode()), headers, nil)
	if err != nil {
		return g.upstreamError(err, "Lock Manager")
	}
	if resp.status == http.StatusForbidden || resp.status == http.StatusConflict {
		msg, err := lockHolderMessage(resp, "workspace is locked by someone else")
		if err != nil {
			return err
		}
		return tfcError{http.StatusConflict, msg}
	}
	result, err := forwardDict(resp, "workspace not found")
	if err != nil {
		return err
	}
	return tfcJSON(w, http.StatusOK, lockedWorkspace(wsID, false, oget(result, "name", wsID)))
}

const cvPrefix, cvTTL = "cv_status:", 600 * time.Second // upload URL 유효 시간과 같다

func (g *gateway) tfcCreateConfigurationVersion(w http.ResponseWriter, r *http.Request) error {
	wsID, headers := r.PathValue("ws_id"), authHeader(r)
	if err := g.checkWsScope(r, wsID, headers); err != nil {
		return err
	}
	if err := g.checkWrite(r, "plan", "workspace", wsID); err != nil {
		return err
	}
	if !truthy(g.getWsByID(r, wsID, headers)) {
		return tfcError{http.StatusNotFound, fmt.Sprintf(`workspace "%s" not found`, wsID)}
	}
	cvID := "cv-" + pyUUIDHex()[:20]
	ts, sig := g.signedURL("configuration-upload", cvID, 600)
	upload := fmt.Sprintf("%s/api/v2/configuration-versions/%s/upload?ts=%d&sig=%s", baseURL(r), cvID, ts, sig)
	// 상태는 Redis 에 (인스턴스 여럿이 함께 본다)
	if err := g.rdb.SetEx(r.Context(), cvPrefix+cvID, "pending", cvTTL).Err(); err != nil {
		return err
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", cvID, "type", "configuration-versions", "attributes",
		pyjson.KV("upload-url", upload, "status", "pending", "auto-queue-runs", true, "speculative", false))))
}

// tfcUploadConfiguration 은 CLI 의 tarball 을 받기만 한다 (저장하지 않는다: VCS 로 실행).
func (g *gateway) tfcUploadConfiguration(w http.ResponseWriter, r *http.Request) error {
	cvID := r.PathValue("cv_id")
	if _, err := readBody(r); err != nil {
		return err
	}
	if err := g.rdb.SetEx(r.Context(), cvPrefix+cvID, "uploaded", cvTTL).Err(); err != nil {
		return err
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", cvID, "type", "configuration-versions",
		"attributes", pyjson.KV("status", "uploaded"))))
}

func (g *gateway) tfcGetConfigurationVersion(w http.ResponseWriter, r *http.Request) error {
	cvID := r.PathValue("cv_id")
	status, err := g.rdb.Get(r.Context(), cvPrefix+cvID).Result()
	if errors.Is(err, redis.Nil) {
		return tfcError{http.StatusNotFound, fmt.Sprintf(`configuration version "%s" not found`, cvID)}
	}
	if err != nil {
		return err
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", cvID, "type", "configuration-versions", "attributes",
		pyjson.KV("status", status, "auto-queue-runs", true, "speculative", false))))
}

func runID(v any) any {
	if s := pyStr(v, ""); !strings.HasPrefix(s, "run-") && !strings.HasPrefix(s, "run_") {
		return "run-" + s
	}
	return v
}

func (g *gateway) tfcCreateRun(w http.ResponseWriter, r *http.Request) error {
	headers := authHeader(r)
	data, err := bodyPath(r, "data")
	if err != nil {
		return err
	}
	rel, err := objPath(data, "relationships", "workspace", "data")
	if err != nil {
		return err
	}
	wsID := oget(rel, "id", nil)
	if !truthy(wsID) {
		return tfcError{http.StatusUnprocessableEntity, "missing workspace relationship"}
	}
	// CLI 원격 실행(올린 설정으로 도는 Run)은 아직 없다: 플랫폼은 워크스페이스의 VCS 코드로 돌린다
	rels, err := objPath(data, "relationships")
	if err != nil {
		return err
	}
	if truthy(oget(rels, "configuration-version", nil)) {
		return tfcError{http.StatusUnprocessableEntity, cliRunsUnsupported}
	}
	if err := g.checkWsScope(r, wsID, headers); err != nil {
		return err
	}
	attrs, err := objPath(data, "attributes")
	if err != nil {
		return err
	}
	autoApply, destroy := oget(attrs, "auto-apply", false), oget(attrs, "is-destroy", false)
	// 승인 없이 적용되는 Run(auto-apply)은 apply 권한이 있어야 만든다
	action, operation := "plan", "plan"
	if truthy(autoApply) {
		action = "apply"
	}
	if truthy(destroy) {
		operation = "destroy"
	}
	if err := g.checkWrite(r, action, "workspace", pyStr(wsID, "")); err != nil {
		return err
	}
	for k, v := range subjectHeaders(userFrom(r)) { // 실행한 사람은 인증한 주체 (본문 user_id 는 비워 둔다)
		headers[k] = v
	}
	resp, err := g.tfcCall(r, 30*time.Second, http.MethodPost, g.url(workspace, "/api/v1/runs/"), headers,
		pyjson.KV("workspace_id", wsID, "operation", operation, "auto_apply", autoApply, "triggered_by", "api",
			"user_id", "", "organization_id", "", "project_id", ""))
	if err != nil {
		return g.upstreamError(err, "Workspace Service")
	}
	result, err := forwardDict(resp, "run not found")
	if err != nil {
		return err
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", runID(oget(result, "run_id", "")), "type", "runs",
		"attributes", pyjson.KV("status", oget(result, "status", "pending"), "created-at", iso(oget(result, "created_at", nil)),
			"message", oget(result, "message", "")),
		"relationships", pyjson.KV("workspace", pyjson.KV("data", pyjson.KV("id", wsID, "type", "workspaces"))))))
}

// objPath 는 o.get(a, {}).get(b, {}) ... 다.
func objPath(o pyjson.Object, keys ...string) (pyjson.Object, error) {
	var v any = o
	for _, k := range keys {
		d, err := dict(v)
		if err != nil {
			return nil, err
		}
		v = oget(d, k, pyjson.Object{})
	}
	return dict(v)
}

// tfcStatus 는 Python get_run 의 _map_status 다.
func tfcStatus(s, op any, applied bool) any {
	plan := op == "plan" || op == "destroy"
	switch s {
	case "applied", "applying":
		return s
	case "apply_queued":
		return "apply queued"
	case "apply_failed", "failed":
		return "errored"
	case "running":
		if plan {
			return "planning"
		}
		return "applying"
	case "needs_confirmation":
		return "planned"
	case "completed":
		// plan·destroy Run 이라도 같은 Run 에서 apply 가 실제로 돌았으면 applied, 아니면(변경 없음) planned_and_finished
		if plan && !applied {
			return "planned_and_finished"
		}
		return "applied"
	case "cancelled":
		return "canceled"
	}
	return s // queued·pending 과 모르는 값은 그대로
}

func (g *gateway) tfcGetRun(w http.ResponseWriter, r *http.Request) error {
	id, headers := r.PathValue("run_id"), authHeader(r)
	// 그 Run 을 읽을 수 있어야 한다 (/plans 와 같다)
	if err := g.tfcAuthorize(r, "read", "run", id); err != nil {
		return err
	}
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet, g.url(workspace, "/api/v1/runs/"+url.PathEscape(id)), headers, nil)
	if err != nil {
		return g.upstreamError(err, "Workspace Service")
	}
	result, err := forwardDict(resp, fmt.Sprintf(`run "%s" not found`, id))
	if err != nil {
		return err
	}
	if err := g.checkWsScope(r, orStr(oget(result, "workspace_id", nil)), headers); err != nil {
		return err
	}
	rID := runID(oget(result, "id", id))
	status, operation := oget(result, "status", ""), oget(result, "operation", "")
	applyRunID := oget(result, "apply_run_id", "")
	// 같은 Run 이 needs_confirmation → applying → completed 로 가므로 apply 가 돌았는지는 apply_output 으로 안다
	output := oget(result, "apply_output", nil)
	if !truthy(output) {
		output = ""
	}
	s, isStr := output.(string)
	if !isStr {
		return fmt.Errorf("%T 에 .strip 이 없다", output)
	}
	applied := strings.TrimFunc(s, pyIsSpace) != ""
	// plan 이 끝났고 따로 만든 apply Run 이 있으면 그 상태를 따른다 (조회에 실패하면 원래 상태)
	if status == "completed" && (operation == "plan" || operation == "destroy") && truthy(applyRunID) {
		if ar, err := g.tfcCall(r, 10*time.Second, http.MethodGet,
			g.url(execution, "/api/v1/runs/"+url.PathEscape(pyStr(applyRunID, ""))), headers, nil); err == nil && ar.status == http.StatusOK {
			if v, err := ar.json(); err == nil {
				if o, err := dict(v); err == nil {
					switch oget(o, "status", "") {
					case "completed":
						status = "applied"
					case "running":
						status = "applying"
					case "queued":
						status = "apply_queued"
					case "failed":
						status = "apply_failed"
					}
				}
			}
		}
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", rID, "type", "runs",
		"attributes", pyjson.KV("status", tfcStatus(status, operation, applied), "created-at", iso(oget(result, "created_at", nil)),
			"message", oget(result, "message", ""), "actions", pyjson.KV("is-confirmable", status == "needs_confirmation")),
		"relationships", pyjson.KV(
			"workspace", pyjson.KV("data", pyjson.KV("id", oget(result, "workspace_id", ""), "type", "workspaces")),
			"plan", pyjson.KV("data", pyjson.KV("id", "plan-"+pyStr(rID, ""), "type", "plans"))))))
}

// orStr 는 Python str(v or "") 다.
func orStr(v any) string {
	if !truthy(v) {
		return ""
	}
	return pyStr(v, "")
}

const cliRunsUnsupported = "CLI-driven runs are not supported yet: the platform runs the workspace's VCS configuration, " +
	"not uploaded configuration. Start runs from the web UI or a VCS push."

// planStatus: applying·policy_blocked 도 plan 은 끝났다 (안 바꾸면 CLI 가 로그를 끝없이 기다린다)
var planStatus = map[string]string{"queued": "pending", "pending": "pending", "running": "running", "completed": "finished",
	"needs_confirmation": "finished", "applying": "finished", "policy_blocked": "finished", "failed": "errored", "cancelled": "canceled"}

// plan 로그 URL 유효 시간: 실행 제한(기본 2시간)보다 길게 (긴 plan 도 끝까지 따라간다)
const planLogSeconds = 3 * 3600

func (g *gateway) tfcGetPlan(w http.ResponseWriter, r *http.Request) error {
	planID, headers := r.PathValue("plan_id"), authHeader(r)
	id := strings.TrimPrefix(planID, "plan-")
	// 로그 URL 을 내주므로 그 Run 을 읽을 수 있어야 한다
	if err := g.tfcAuthorize(r, "read", "run", id); err != nil {
		return err
	}
	// Run 은 workspace 서비스에서 읽는다 (execution 에는 GET /api/v1/runs/{id} 가 없다)
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet, g.url(workspace, "/api/v1/runs/"+url.PathEscape(id)), headers, nil)
	if err != nil {
		return tfcError{http.StatusBadGateway, "upstream service error"}
	}
	result, err := forwardDict(resp, fmt.Sprintf(`plan "%s" not found`, planID))
	if err != nil {
		return err
	}
	if err := g.checkWsScope(r, orStr(oget(result, "workspace_id", nil)), headers); err != nil {
		return err
	}
	status := oget(result, "status", "")
	if s, ok := status.(string); ok {
		if mapped, ok := planStatus[s]; ok {
			status = mapped
		}
	}
	// 서명은 경로에 (CLI 가 쿼리를 limit·offset 으로 바꿔 쓴다)
	ts, sig := g.signedURL("plan-log", planID, planLogSeconds)
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", planID, "type", "plans", "attributes",
		pyjson.KV("status", status, "log-read-url", fmt.Sprintf("%s/api/v2/plans/%s/log/%d-%s", baseURL(r), planID, ts, sig),
			"has-changes", true))))
}

// queryInt 은 Python int(request.query_params.get(name, def)) 다 (값이 여럿이면 마지막).
func queryInt(r *http.Request, name, def string) (int, error) {
	values, ok := r.URL.Query()[name]
	if !ok {
		return pyIntArg(def)
	}
	return pyIntArg(values[len(values)-1])
}

// tfcPlanLog 는 서명(경로의 만료-서명)으로 인증한다 (미들웨어와 여기서 함께). CLI 는 offset 을 늘려 가며 부른다.
func (g *gateway) tfcPlanLog(w http.ResponseWriter, r *http.Request) error {
	planID := r.PathValue("plan_id")
	expires, sig, _ := strings.Cut(r.PathValue("signature"), "-")
	if !g.verifySigned("plan-log", planID, expires, sig) {
		return tfcError{http.StatusUnauthorized, "invalid or expired log URL"}
	}
	offset, err := queryInt(r, "offset", "0")
	if err != nil {
		return err
	}
	limit, err := queryInt(r, "limit", "65536")
	if err != nil {
		return err
	}
	resp, err := g.tfcCall(r, 30*time.Second, http.MethodGet,
		g.url(execution, "/api/v1/runs/"+url.PathEscape(strings.TrimPrefix(planID, "plan-"))+"/logs"), nil, nil)
	if err != nil {
		return tfcJSON(w, http.StatusBadGateway, "upstream service error")
	}
	if resp.status != http.StatusOK {
		return tfcJSON(w, resp.status, strings.ToValidUTF8(string(resp.body), "�"))
	}
	v, err := resp.json()
	if err != nil {
		return err
	}
	data, err := dict(v)
	if err != nil {
		return err
	}
	logs := oget(data, "logs", "")
	if !truthy(logs) {
		logs = oget(data, "stdout", "")
	}
	text, ok := logs.(string)
	if !ok {
		return fmt.Errorf("%T 에 .encode 가 없다", logs)
	}
	chunk := pySlice([]byte(text), offset, limit)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Length", strconv.Itoa(len(chunk)))
	w.WriteHeader(http.StatusOK)
	w.Write(chunk)
	return nil
}

func (g *gateway) tfcApply(w http.ResponseWriter, r *http.Request) error {
	id := r.PathValue("run_id")
	if err := g.checkWrite(r, "apply", "run", id); err != nil {
		return err
	}
	// 승인 필수 워크스페이스는 승인자마다 표를 센다
	headers := authHeader(r)
	for k, v := range subjectHeaders(userFrom(r)) {
		headers[k] = v
	}
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodPost, g.url(workspace, "/api/v1/runs/"+url.PathEscape(id)+"/approve"), headers, nil)
	if err != nil {
		return g.upstreamError(err, "Workspace Service")
	}
	if resp.status >= 400 {
		var detail any = "apply failed"
		if v, err := resp.json(); err == nil {
			if o, err := dict(v); err == nil {
				detail = reason(o, detail)
			}
		}
		return tfcError{resp.status, detail}
	}
	if resp.status == http.StatusAccepted { // 표가 아직 모자라다: 승인은 기록됐지만 apply 는 시작하지 않았다
		v, err := resp.json()
		if err != nil {
			return err
		}
		o, err := dict(v)
		if err != nil {
			return err
		}
		return tfcError{http.StatusConflict, fmt.Sprintf("approval recorded (%s/%s); more approvals are required before apply",
			pyStr(oget(o, "approvals", nil), ""), pyStr(oget(o, "required_approvals", nil), ""))}
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("type", "runs", "id", id)))
}

func (g *gateway) tfcAccount(w http.ResponseWriter, r *http.Request) error {
	email := "unknown"
	if u := userFrom(r); u != nil {
		email = u.Email
	}
	username, _, _ := strings.Cut(email, "@")
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", username, "type", "users", "attributes",
		pyjson.KV("username", username, "email", email, "is-service-account", false, "avatar-url", "",
			"permissions", pyjson.KV("can-create-organizations", true)))))
}

// verifyOrg 는 Python _verify_org 다: 조직의 slug·이름 중 하나가 같아야 한다 (실패하면 false).
func (g *gateway) verifyOrg(r *http.Request, org string, headers map[string]string) bool {
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet, g.url(workspace, "/api/v1/org/"), headers, nil)
	if err != nil {
		g.log.Error(fmt.Sprintf("Org 조회 실패: %v", err))
		return false
	}
	if resp.status != http.StatusOK {
		return false
	}
	v, err := resp.json()
	if err != nil {
		return false
	}
	o, err := dict(v)
	if err != nil {
		return false
	}
	return oget(o, "slug", "") == org || oget(o, "name", "") == org
}

func (g *gateway) tfcOrganization(w http.ResponseWriter, r *http.Request) error {
	org := r.PathValue("org_name")
	if !g.verifyOrg(r, org, authHeader(r)) {
		return tfcError{http.StatusNotFound, fmt.Sprintf(`organization "%s" not found`, org)}
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", org, "type", "organizations", "attributes",
		pyjson.KV("name", org, "external-id", org, "permissions", pyjson.KV("can-create-workspace", true)))))
}

func (g *gateway) tfcEntitlements(w http.ResponseWriter, r *http.Request) error {
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", r.PathValue("org_name"), "type", "entitlement-sets",
		"attributes", pyjson.KV("state-storage", true, "operations", true, "private-module-registry", true))))
}

// findWorkspace 는 Python _get_ws 다: 이름으로 찾는다 (목록 응답이든 하나든). 실패하면 nil.
func (g *gateway) findWorkspace(r *http.Request, name string, headers map[string]string) pyjson.Object {
	resp, err := g.tfcCall(r, 10*time.Second, http.MethodGet,
		g.url(workspace, "/api/v1/workspaces/?"+url.Values{"name": {name}}.Encode()), headers, nil)
	if err != nil || resp.status != http.StatusOK {
		if err != nil {
			g.log.Error(fmt.Sprintf("Workspace 조회 실패: %v", err))
		}
		return nil
	}
	v, err := resp.json()
	if err != nil {
		return nil
	}
	pick := func(items any) pyjson.Object {
		list, ok := items.([]any)
		if !ok { // Python 은 순회하다 예외 (dict·문자열은 .get 에서, None 은 순회에서)
			return nil
		}
		for _, item := range list {
			o, ok := item.(pyjson.Object)
			if !ok {
				return nil
			}
			if oget(o, "name", nil) == name {
				return o
			}
		}
		return nil
	}
	switch x := v.(type) {
	case pyjson.Object:
		if items := oget(x, "workspaces", missing); items != missing {
			return pick(items)
		}
		if oget(x, "name", nil) == name {
			return x
		}
	case []any:
		return pick(x)
	}
	return nil
}

var missing = new(int)

func (g *gateway) tfcWorkspace(w http.ResponseWriter, r *http.Request) error {
	org, name, headers := r.PathValue("org_name"), r.PathValue("ws_name"), authHeader(r)
	if !g.verifyOrg(r, org, headers) {
		return tfcError{http.StatusNotFound, fmt.Sprintf(`organization "%s" not found`, org)}
	}
	ws := g.findWorkspace(r, name, headers)
	if !truthy(ws) {
		return tfcError{http.StatusNotFound, fmt.Sprintf(`workspace "%s" not found`, name)}
	}
	wsID, project := oget(ws, "id", ""), oget(ws, "project_name", "")
	if !truthy(project) {
		if p, ok := oget(ws, "project", pyjson.Object{}).(pyjson.Object); ok {
			project = oget(p, "name", "")
		}
	}
	scopeType, resources := tfcScope(userFrom(r))
	switch {
	case scopeType == "workspace" && len(resources) > 0:
		if !in(resources, name) && !in(resources, wsID) {
			return tfcError{http.StatusForbidden, fmt.Sprintf(`token does not have access to workspace "%s"`, name)}
		}
	case scopeType == "project" && len(resources) > 0:
		if !in(resources, project) {
			return tfcError{http.StatusForbidden, fmt.Sprintf(`token does not have access to project "%s"`, pyStr(project, ""))}
		}
	}
	// CLI 는 state push 전에 이 값을 제 버전과 맞춰 본다. 빈 값은 Run 처럼 최신이라 latest
	version := oget(ws, "opentofu_version", nil)
	if truthy(version) {
		s, ok := version.(string)
		if !ok {
			return fmt.Errorf("%T 에 .strip 이 없다", version)
		}
		version = strings.TrimFunc(s, pyIsSpace)
	}
	if !truthy(version) {
		version = "latest"
	}
	return tfcJSON(w, http.StatusOK, pyjson.KV("data", pyjson.KV("id", wsID, "type", "workspaces", "attributes",
		pyjson.KV("name", name, "locked", oget(ws, "locked", false), "execution-mode", "remote", "terraform-version", version,
			"operations", true,
			"permissions", pyjson.KV("can-queue-run", true, "can-read-state-versions", true, "can-queue-apply", true,
				"can-read-settings", true, "can-update", true)))))
}
