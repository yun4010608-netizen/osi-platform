package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"osi/internal/pyjson"
)

// 실행 엔진이 부르는 내부 서비스 (Python executor.py 의 _request_with_retry·_fetch_*·잠금).

// httpResult 는 받은 응답이다 (본문은 다 읽어 둔다).
type httpResult struct {
	Status int
	Body   []byte
}

// json 은 response.json() 이다. JSON 이 아니면 오류 (Python 은 JSONDecodeError).
func (r httpResult) json() (any, error) { return pyjson.Loads(r.Body) }

// newServiceClient 는 Python 의 공유 httpx 클라이언트와 같다: 연결 5초, 응답 30초, keep-alive 없음.
func newServiceClient() *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		ResponseHeaderTimeout: 30 * time.Second,
		DisableKeepAlives:     true,
		Proxy:                 http.ProxyFromEnvironment,
	}}
}

// call 은 요청 하나를 보내고 본문까지 읽는다. body 가 []byte 면 그대로, 아니면 JSON 으로 보낸다.
func call(ctx context.Context, client *http.Client, method, target string, body any) (httpResult, error) {
	var reader io.Reader
	contentType := ""
	switch b := body.(type) {
	case nil:
	case []byte:
		reader, contentType = bytes.NewReader(b), "application/octet-stream"
	default:
		data, err := json.Marshal(b)
		if err != nil {
			return httpResult{}, err
		}
		reader, contentType = bytes.NewReader(data), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return httpResult{}, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := client.Do(req)
	if err != nil {
		return httpResult{}, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return httpResult{}, err
	}
	return httpResult{Status: resp.StatusCode, Body: data}, nil
}

// callWithRetry 는 _request_with_retry 다: 연결 오류·시간 초과·5xx 를 1·2·4초 간격으로 세 번까지 (마지막 5xx 는 그대로 준다).
// shortcut: httpx 는 연결 오류·시간 초과만 다시 보내고 그 밖의 전송 오류는 바로 올린다. 여기서는 전송 오류를 모두 다시 보낸다.
func (x *executor) callWithRetry(ctx context.Context, method, target string, body any) (httpResult, error) {
	var lastErr error
	for attempt := 1; attempt <= 3; attempt++ {
		res, err := call(ctx, x.http, method, target, body)
		switch {
		case err == nil && (res.Status < 500 || attempt == 3):
			return res, nil
		case err == nil:
			x.log.Warn(fmt.Sprintf("HTTP %d 응답, 재시도 %d/3: %s %s", res.Status, attempt, method, target))
		default:
			if ctx.Err() != nil {
				return httpResult{}, ctx.Err()
			}
			lastErr = err
			if attempt == 3 {
				return httpResult{}, err
			}
			x.log.Warn(fmt.Sprintf("HTTP 연결 오류, 재시도 %d/3: %s %s — %v", attempt, method, target, err))
		}
		if !sleep(ctx, x.retryBackoff<<(attempt-1)) {
			return httpResult{}, ctx.Err()
		}
	}
	return httpResult{}, lastErr
}

// ExecutionError 는 실행 단계의 실패다 (Python ExecutionError). Run 의 오류 메시지는 "실행 오류 (step=…): …".
type ExecutionError struct {
	Step, Message string
}

func (e *ExecutionError) Error() string { return e.Message }

func execErr(step, format string, args ...any) *ExecutionError {
	return &ExecutionError{Step: step, Message: fmt.Sprintf(format, args...)}
}

// settingsCache 는 잘 바뀌지 않는 설정(백엔드·조직 런타임)을 인스턴스마다 300초 둔다.
type settingsCache struct {
	mu    sync.Mutex
	ttl   time.Duration
	store map[string]cached
}

type cached struct {
	at    time.Time
	value pyjson.Object
}

func (c *settingsCache) get(key string) (pyjson.Object, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.store[key]
	if !ok || time.Since(e.at) > c.ttl {
		delete(c.store, key)
		return nil, false
	}
	return e.value, true
}

func (c *settingsCache) set(key string, v pyjson.Object) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.store[key] = cached{time.Now(), v}
}

func (x *executor) lockURL(workspaceID string) string {
	return x.lockManagerURL + "/api/v1/locks/" + workspaceID + "/lock"
}

// acquireLock 은 워크스페이스 잠금을 잡는다 (같은 Run 이 이미 쥐었으면 그대로 성공).
func (x *executor) acquireLock(ctx context.Context, workspaceID, runID, userID, operation string) error {
	x.log.Info(fmt.Sprintf("Lock 획득 요청: workspace_id=%s, run_id=%s", workspaceID, runID))
	res, err := x.callWithRetry(ctx, "POST", x.lockURL(workspaceID), map[string]string{"run_id": runID, "user_id": userID, "operation": operation})
	if err != nil {
		return execErr("lock_acquire", "Lock Manager 연결 실패: %v", err)
	}
	if res.Status == http.StatusConflict {
		detail := any("이미 잠금 상태")
		if body, err := res.json(); err == nil {
			detail, _ = pyGet(body, "detail", "이미 잠금 상태")
		}
		return execErr("lock_acquire", "워크스페이스 잠금 실패 (이미 잠금 상태): %s", pyStr(detail))
	}
	if res.Status != 200 && res.Status != 201 {
		return execErr("lock_acquire", "Lock 획득 실패: HTTP %d", res.Status)
	}
	x.log.Info(fmt.Sprintf("Lock 획득 완료: workspace_id=%s, run_id=%s", workspaceID, runID))
	return nil
}

// releaseLock 은 이 Run 이 잡은 잠금만 푼다. 풀렸거나 원래 없으면 true, 다른 Run 것이거나 실패면 false, 연결 실패는 오류.
func (x *executor) releaseLock(ctx context.Context, workspaceID, runID, userID string) (bool, error) {
	x.log.Info(fmt.Sprintf("Lock 해제 요청: workspace_id=%s, run_id=%s", workspaceID, runID))
	q := url.Values{"run_id": {runID}, "user_id": {userID}}
	res, err := x.callWithRetry(ctx, "DELETE", x.lockURL(workspaceID)+"?"+q.Encode(), nil)
	if err != nil {
		x.log.Error(fmt.Sprintf("Lock 해제 연결 실패: workspace_id=%s, run_id=%s, error=%v", workspaceID, runID, err))
		return false, err
	}
	switch res.Status {
	case 200, 204:
		x.log.Info(fmt.Sprintf("Lock 해제 완료: workspace_id=%s, run_id=%s", workspaceID, runID))
		return true, nil
	case 403:
		x.log.Info(fmt.Sprintf("다른 Run 의 잠금이라 해제하지 않음: workspace_id=%s, run_id=%s", workspaceID, runID))
	default:
		x.log.Warn(fmt.Sprintf("Lock 해제 실패 (status=%d): workspace_id=%s, run_id=%s", res.Status, workspaceID, runID))
	}
	return false, nil
}

// transferLock 은 from 이 쥔 잠금을 to 로 넘긴다 (승인: plan Run → apply Run).
func (x *executor) transferLock(ctx context.Context, workspaceID, from, to, userID, operation string) (bool, error) {
	res, err := x.callWithRetry(ctx, "POST", x.lockURL(workspaceID)+"/transfer",
		map[string]string{"from_run_id": from, "to_run_id": to, "user_id": userID, "operation": operation})
	if err != nil {
		return false, err
	}
	if res.Status == 200 || res.Status == 201 {
		x.log.Info(fmt.Sprintf("Lock 넘김: workspace_id=%s, %s → %s", workspaceID, from, to))
		return true, nil
	}
	x.log.Warn(fmt.Sprintf("Lock 넘기기 실패 (status=%d): workspace_id=%s, %s → %s", res.Status, workspaceID, from, to))
	return false, nil
}

// listLocks 는 잠금 전체다 (남은 잠금 정리가 쓴다). 2xx 가 아니면 오류.
func (x *executor) listLocks(ctx context.Context) (any, error) {
	res, err := x.callWithRetry(ctx, "GET", x.lockManagerURL+"/api/v1/locks", nil)
	if err != nil {
		return nil, err
	}
	if res.Status >= 400 {
		return nil, fmt.Errorf("Lock 목록 조회 실패: HTTP %d", res.Status)
	}
	return res.json()
}

// workspaceConfig 는 워크스페이스 설정이다 (GET /api/v1/workspaces/{id}).
func (x *executor) workspaceConfig(ctx context.Context, workspaceID string) (pyjson.Object, error) {
	x.log.Info(fmt.Sprintf("워크스페이스 설정 조회: workspace_id=%s", workspaceID))
	res, err := x.callWithRetry(ctx, "GET", x.workspaceURL+"/api/v1/workspaces/"+workspaceID, nil)
	if err != nil {
		return nil, execErr("fetch_workspace_config", "Workspace Service 연결 실패: %v", err)
	}
	if res.Status == 404 {
		return nil, execErr("fetch_workspace_config", "워크스페이스를 찾을 수 없습니다: %s", workspaceID)
	}
	if res.Status != 200 {
		return nil, execErr("fetch_workspace_config", "워크스페이스 설정 조회 실패: HTTP %d", res.Status)
	}
	return jsonObject(res)
}

// jsonObject 는 dict 로 쓰는 응답이다. JSON 이 아니거나 dict 가 아니면 Python 은 예외(예기치 않은 오류)를 낸다.
func jsonObject(res httpResult) (pyjson.Object, error) {
	v, err := res.json()
	if err != nil {
		return nil, fmt.Errorf("JSON 이 아닌 응답: %w", err)
	}
	obj, ok := v.(pyjson.Object)
	if !ok {
		return nil, errors.New("JSON 객체가 아닌 응답")
	}
	return obj, nil
}

// vcsCloneInfo 는 저장소 주소·브랜치·토큰이다. 받지 못하면 Run 을 실패시킨다 (빈 정보로 돌면 "모두 지우는" plan 이 나온다).
func (x *executor) vcsCloneInfo(ctx context.Context, workspaceID string) (pyjson.Object, error) {
	x.log.Info(fmt.Sprintf("VCS clone 정보 조회: workspace_id=%s", workspaceID))
	res, err := x.callWithRetry(ctx, "GET", x.workspaceURL+"/internal/workspaces/"+workspaceID+"/vcs-clone-info", nil)
	if err != nil {
		return nil, execErr("vcs", "VCS 정보를 받지 못했습니다: %v", err)
	}
	obj, err := objectIf200(res)
	if err != nil || obj != nil {
		return obj, err
	}
	return nil, execErr("vcs", "VCS 정보를 받지 못했습니다: HTTP %d", res.Status)
}

// objectIf200 은 `response.json() if status == 200 else None` 뒤 dict 인지 본 값이다. 200 인데 JSON 이 아니면 Python 처럼 오류.
func objectIf200(res httpResult) (pyjson.Object, error) {
	if res.Status != 200 {
		return nil, nil
	}
	v, err := res.json()
	if err != nil {
		return nil, fmt.Errorf("JSON 이 아닌 응답: %w", err)
	}
	obj, _ := v.(pyjson.Object)
	return obj, nil
}

// orgRuntimeSettings 는 조직 런타임 설정(cpu·메모리·제한 시간)이다. 받지 못하면 기본값({}), 받으면 300초 둔다.
func (x *executor) orgRuntimeSettings(ctx context.Context) pyjson.Object {
	if v, ok := x.cache.get("org_runtime_settings"); ok {
		return v
	}
	res, err := x.callWithRetry(ctx, "GET", x.workspaceURL+"/api/v1/org/runtime-settings", nil)
	if err == nil {
		var obj pyjson.Object
		// shortcut: 200 인데 dict 가 아닌 JSON 이면 Python 은 그 값을 두고 나중에 예외를 낸다. 여기서는 기본값으로 본다
		if obj, err = objectIf200(res); err == nil && obj != nil {
			x.cache.set("org_runtime_settings", obj)
			return obj
		}
	}
	if err != nil {
		x.log.Warn(fmt.Sprintf("조직 런타임 설정 조회 실패, 기본값 사용: %v", err))
	}
	return pyjson.Object{}
}

// backendSettings 는 상태 백엔드(S3 버킷·리전·잠금 테이블·assume_role)다. 받지 못하면 Run 을 실패시킨다 (기본 버킷으로 돌면 "모두 만드는" plan).
func (x *executor) backendSettings(ctx context.Context) (pyjson.Object, error) {
	if v, ok := x.cache.get("backend_settings"); ok {
		return v, nil
	}
	res, err := x.callWithRetry(ctx, "GET", x.workspaceURL+"/api/v1/admin/backend-settings", nil)
	if err != nil {
		return nil, execErr("backend", "상태 백엔드 설정을 받지 못했습니다: %v", err)
	}
	obj, err := objectIf200(res)
	if err != nil {
		return nil, execErr("backend", "상태 백엔드 설정을 받지 못했습니다: %v", err) // Python 도 이 단계의 예외를 모두 감싼다
	}
	if obj == nil {
		return nil, execErr("backend", "상태 백엔드 설정을 받지 못했습니다: HTTP %d", res.Status)
	}
	x.cache.set("backend_settings", obj)
	return obj, nil
}

// projectPolicies 는 프로젝트에 적용되는 유효 정책이다 (조직 전역 + 프로젝트). 캐시하지 않는다. 실패는 오류 (차단 여부는 부르는 쪽).
func (x *executor) projectPolicies(ctx context.Context, projectID string) ([]any, error) {
	if projectID == "" {
		return nil, nil
	}
	res, err := x.callWithRetry(ctx, "GET", x.workspaceURL+"/api/v1/projects/"+projectID+"/effective-policies", nil)
	if err != nil {
		return nil, err
	}
	if res.Status != 200 {
		return nil, execErr("fetch_project_policies", "정책 조회 실패: HTTP %d", res.Status)
	}
	data, err := res.json()
	if err != nil {
		return nil, err
	}
	if obj, ok := data.(pyjson.Object); ok {
		data, _ = pyGet(obj, "policies", nil)
	}
	if !pyTruthy(data) {
		return nil, nil
	}
	list, ok := data.([]any)
	if !ok {
		return nil, errPython
	}
	return list, nil
}

// effectiveTimeout 은 조직 런타임 설정의 실행 제한 시간(초)이다. 없으면 엔진 기본값.
func (x *executor) effectiveTimeout(ctx context.Context) (int, error) {
	v, _ := pyGet(x.orgRuntimeSettings(ctx), "execution_timeout_seconds", x.timeoutSeconds)
	return pyIntValue(v)
}

// pyIntValue 는 int(v) 다 (JSON 값: 정수, 실수는 버림, 문자열은 int(str), bool 은 0·1).
func pyIntValue(v any) (int, error) {
	switch x := v.(type) {
	case int:
		return x, nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case pyjson.Int:
		var n int
		_, err := fmt.Sscan(string(x), &n)
		return n, err
	case float64:
		return int(x), nil
	case string:
		return pyInt(x)
	}
	return 0, fmt.Errorf("int() argument must be a string, a bytes-like object or a real number, not '%s'", pyTypeName(v))
}

func pyTypeName(v any) string {
	switch v.(type) {
	case nil:
		return "NoneType"
	case []any:
		return "list"
	case pyjson.Object:
		return "dict"
	}
	return strings.ToLower(fmt.Sprintf("%T", v))
}
