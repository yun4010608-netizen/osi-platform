package migration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// tfcError 는 Python TFCClientError 다 (status 는 HTTP 상태, 없으면 0).
type tfcError struct {
	msg    string
	status int
}

func (e tfcError) Error() string { return e.msg }

// tfcClient 는 Terraform Cloud API 클라이언트다: Bearer 인증, 429 면 Retry-After(없으면 1초)만큼 기다려 3번까지 다시.
type tfcClient struct {
	key, api string // api = {TFC_BASE_URL}/api/v2
	http     *http.Client
	sleep    func(time.Duration)
}

func newTFC(baseURL, key string) tfcClient {
	return tfcClient{key: key, api: strings.TrimRight(baseURL, "/") + "/api/v2", http: &http.Client{Timeout: 30 * time.Second}, sleep: time.Sleep}
}

// head 는 Python 문자열 자르기(문자 단위)다.
func head(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func (c tfcClient) get(ctx context.Context, path string, params url.Values) (map[string]any, error) {
	target := c.api + path
	if len(params) > 0 {
		target += "?" + params.Encode()
	}
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+c.key)
		req.Header.Set("Content-Type", "application/vnd.api+json")
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, err
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			if attempt < 3 {
				wait := 1.0
				if v, err := strconv.ParseFloat(resp.Header.Get("Retry-After"), 64); err == nil {
					wait = v
				}
				c.sleep(time.Duration(wait * float64(time.Second)))
				continue
			}
			return nil, tfcError{"TFC API 요청 한도 초과 (429)", 429}
		}
		if resp.StatusCode >= 400 {
			return nil, tfcError{fmt.Sprintf("TFC API 오류: %d - %s", resp.StatusCode, head(string(body), 500)), resp.StatusCode}
		}
		var out map[string]any
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, err
		}
		return out, nil
	}
}

// items 는 JSON:API 응답의 data 목록과 각 항목의 attributes 다.
func items(data map[string]any) []map[string]any {
	list, _ := data["data"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, it := range list {
		if m, ok := it.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func attrs(item map[string]any) map[string]any {
	a, _ := item["attributes"].(map[string]any)
	if a == nil {
		return map[string]any{}
	}
	return a
}

func str(m map[string]any, k, fallback string) string {
	if v, ok := m[k].(string); ok {
		return v
	}
	return fallback
}

func optStr(m map[string]any, k string) *string {
	if v, ok := m[k].(string); ok {
		return &v
	}
	return nil
}

func boolean(m map[string]any, k string) bool {
	v, _ := m[k].(bool)
	return v
}

func number(m map[string]any, k string) int {
	v, _ := m[k].(float64)
	return int(v)
}

func strList(m map[string]any, k string) []string {
	list, ok := m[k].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, v := range list {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

func workspaceFrom(item map[string]any) tfcWorkspace {
	a := attrs(item)
	var vcs json.RawMessage = []byte("null")
	if v, ok := a["vcs-repo"].(map[string]any); ok {
		vcs, _ = json.Marshal(v)
	}
	return tfcWorkspace{
		ID: str(item, "id", ""), Name: str(a, "name", ""), TerraformVersion: optStr(a, "terraform-version"),
		WorkingDirectory: optStr(a, "working-directory"), VCSRepo: vcs, AutoApply: boolean(a, "auto-apply"),
		Description: optStr(a, "description"), ExecutionMode: optStr(a, "execution-mode"),
		FileTriggersEnabled: boolean(a, "file-triggers-enabled"),
		TriggerPrefixes:     strList(a, "trigger-prefixes"), TriggerPatterns: strList(a, "trigger-patterns"),
	}
}

func (c tfcClient) organizations(ctx context.Context) ([]string, error) {
	data, err := c.get(ctx, "/organizations", nil)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, it := range items(data) {
		names = append(names, str(attrs(it), "name", str(it, "id", "")))
	}
	return names, nil
}

// workspaces 는 조직(과 프로젝트)의 워크스페이스다. page 가 0 이면 모든 페이지를 읽는다.
func (c tfcClient) workspaces(ctx context.Context, org, projectID string, size, page int) ([]tfcWorkspace, error) {
	out := []tfcWorkspace{}
	current := max(page, 1)
	for {
		params := url.Values{}
		if projectID != "" {
			params.Set("filter[project][id]", projectID)
		}
		params.Set("page[size]", strconv.Itoa(size))
		params.Set("page[number]", strconv.Itoa(current))
		data, err := c.get(ctx, "/organizations/"+org+"/workspaces", params)
		if err != nil {
			return nil, err
		}
		for _, it := range items(data) {
			out = append(out, workspaceFrom(it))
		}
		if page > 0 {
			return out, nil
		}
		meta, _ := data["meta"].(map[string]any)
		pagination, _ := meta["pagination"].(map[string]any)
		cur, total := current, 1
		if pagination != nil {
			if _, ok := pagination["current-page"]; ok {
				cur = number(pagination, "current-page")
			}
			if _, ok := pagination["total-pages"]; ok {
				total = number(pagination, "total-pages")
			}
		}
		if cur >= total {
			return out, nil
		}
		current++
	}
}

func (c tfcClient) workspaceByID(ctx context.Context, id string) (tfcWorkspace, error) {
	data, err := c.get(ctx, "/workspaces/"+id, nil)
	if err != nil {
		return tfcWorkspace{}, err
	}
	item, err := dataItem(data)
	if err != nil {
		return tfcWorkspace{}, err
	}
	return workspaceFrom(item), nil
}

// dataItem 은 단건 응답의 data 다. 없으면 오류다 (Python data["data"] 의 KeyError: 그 워크스페이스를 건너뛰거나 실패로 남긴다).
func dataItem(data map[string]any) (map[string]any, error) {
	item, ok := data["data"].(map[string]any)
	if !ok {
		return nil, errors.New("'data'")
	}
	return item, nil
}

// currentState 는 현재 상태 버전이다. 없으면(404) nil.
func (c tfcClient) currentState(ctx context.Context, workspaceID string) (*tfcStateVersion, error) {
	data, err := c.get(ctx, "/workspaces/"+workspaceID+"/current-state-version", nil)
	if te, ok := err.(tfcError); ok && te.status == 404 {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	item, err := dataItem(data)
	if err != nil {
		return nil, err
	}
	a := attrs(item)
	return &tfcStateVersion{ID: str(item, "id", ""), Serial: number(a, "serial"), DownloadURL: optStr(a, "hosted-state-download-url")}, nil
}

// downloadState 는 상태 파일을 받는다 (hosted-state-download-url 은 Bearer 가 필요하고 리다이렉트할 수 있다).
func (c tfcClient) downloadState(ctx context.Context, target string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key)
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, tfcError{fmt.Sprintf("상태 파일 다운로드 실패: %d", resp.StatusCode), resp.StatusCode}
	}
	return io.ReadAll(resp.Body)
}

func (c tfcClient) variables(ctx context.Context, workspaceID string) ([]tfcVariable, error) {
	data, err := c.get(ctx, "/workspaces/"+workspaceID+"/vars", nil)
	if err != nil {
		return nil, err
	}
	var out []tfcVariable
	for _, it := range items(data) {
		a := attrs(it)
		out = append(out, tfcVariable{Key: str(a, "key", ""), Value: optStr(a, "value"), Category: str(a, "category", "terraform"),
			HCL: boolean(a, "hcl"), Sensitive: boolean(a, "sensitive"), Description: optStr(a, "description")})
	}
	return out, nil
}

func (c tfcClient) runCount(ctx context.Context, workspaceID string) (int, error) {
	data, err := c.get(ctx, "/workspaces/"+workspaceID+"/runs", url.Values{"page[size]": {"100"}, "page[number]": {"1"}})
	if err != nil {
		return 0, err
	}
	return len(items(data)), nil
}

// projects 는 조직의 프로젝트다. workspace-count 가 없으면 relationships.workspaces.data 길이.
func (c tfcClient) projects(ctx context.Context, org string) ([]tfcProject, error) {
	data, err := c.get(ctx, "/organizations/"+org+"/projects", nil)
	if err != nil {
		return nil, err
	}
	out := []tfcProject{}
	for _, it := range items(data) {
		a := attrs(it)
		count := 0
		if _, ok := a["workspace-count"]; ok && a["workspace-count"] != nil {
			count = number(a, "workspace-count")
		} else {
			rels, _ := it["relationships"].(map[string]any)
			ws, _ := rels["workspaces"].(map[string]any)
			list, _ := ws["data"].([]any)
			count = len(list)
		}
		out = append(out, tfcProject{ID: str(it, "id", ""), Name: str(a, "name", ""), Description: optStr(a, "description"), WorkspaceCount: count})
	}
	return out, nil
}
