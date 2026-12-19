package migration

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"osi/internal/pytime"
)

// orchestrator 는 TFC → 플랫폼 이전이다 (Python MigrationOrchestrator).
type orchestrator struct {
	tfc           tfcClient
	workspaceURL  string // workspace 서비스
	stateURL      string // state 서비스
	maxConcurrent int
	http          *http.Client // 리다이렉트(끝 슬래시 307)를 따라간다 (httpx follow_redirects=True)
	log           *slog.Logger
	now           func() time.Time
}

func (o orchestrator) stamp() *pytime.Time {
	return &pytime.Time{Time: o.now().UTC().Truncate(time.Microsecond)}
}

// call 은 내부 서비스 호출이다. 응답 상태와 본문을 준다.
func (o orchestrator) call(ctx context.Context, method, target string, body any, timeout time.Duration, contentType string) (int, []byte, error) {
	var reader io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		reader = bytes.NewReader(b)
	default:
		encoded, err := json.Marshal(b)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(encoded)
		contentType = "application/json"
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, target, reader)
	if err != nil {
		return 0, nil, err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	resp, err := o.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, out, err
}

// execute 는 작업을 실행한다. 워크스페이스를 maxConcurrent(작업 값이 있으면 그것)개씩 함께 옮긴다.
func (o orchestrator) execute(ctx context.Context, job *Job, req JobCreate) error {
	job.Status, job.UpdatedAt = statusInProgress, o.stamp()
	var workspaces []tfcWorkspace
	if len(req.WorkspaceIDs) > 0 {
		for _, id := range req.WorkspaceIDs {
			ws, err := o.tfc.workspaceByID(ctx, id)
			if err != nil {
				o.log.Warn(fmt.Sprintf("워크스페이스 ID %s를 찾을 수 없음, 건너뜀", id))
				continue
			}
			workspaces = append(workspaces, ws)
		}
	} else {
		var err error
		if workspaces, err = o.tfc.workspaces(ctx, req.TFCOrganization, "", 100, 0); err != nil {
			return err
		}
	}
	job.TotalWorkspaces = len(workspaces)

	limit := o.maxConcurrent
	if req.MaxConcurrent != nil && *req.MaxConcurrent > 0 {
		limit = int(*req.MaxConcurrent)
	}
	sem := make(chan struct{}, max(limit, 1))
	results := make([]WorkspaceResult, len(workspaces))
	var wg sync.WaitGroup
	for i, ws := range workspaces {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			results[i] = o.migrateWorkspace(ctx, req, ws)
		})
	}
	wg.Wait()

	job.WorkspaceResults = append(job.WorkspaceResults, results...)
	job.CompletedWorkspaces, job.FailedWorkspaces, job.SkippedWorkspaces = 0, 0, 0
	for _, r := range job.WorkspaceResults {
		switch r.Status {
		case statusCompleted:
			job.CompletedWorkspaces++
		case statusFailed:
			job.FailedWorkspaces++
		case statusSkipped:
			job.SkippedWorkspaces++
		}
	}
	// 모두 실패면 실패, 일부만 실패해도 완료 (Python 과 같다: 워크스페이스가 없으면 0 == 0 이라 실패)
	job.Status = statusCompleted
	if job.FailedWorkspaces == job.TotalWorkspaces {
		job.Status = statusFailed
	}
	job.CompletedAt = o.stamp()
	job.UpdatedAt = job.CompletedAt
	return nil
}

func (o orchestrator) migrateWorkspace(ctx context.Context, req JobCreate, ws tfcWorkspace) (r WorkspaceResult) {
	r = WorkspaceResult{WorkspaceID: ws.ID, WorkspaceName: ws.Name, Status: statusPending, StartedAt: o.stamp()}
	fail := func(err error) WorkspaceResult {
		o.log.Error(fmt.Sprintf("워크스페이스 %s (%s) 마이그레이션 실패: %s", ws.Name, ws.ID, err))
		r.Status, r.Error, r.CompletedAt = statusFailed, ptr(err.Error()), o.stamp()
		return r
	}
	current, err := o.tfc.currentState(ctx, ws.ID)
	if err != nil {
		return fail(err)
	}
	if current == nil {
		r.Status, r.Error, r.CompletedAt = statusSkipped, ptr("TFC 워크스페이스에 tfstate가 없습니다."), o.stamp()
		return r
	}
	target, err := o.createWorkspace(ctx, req, ws)
	if err != nil {
		return fail(err)
	}
	r.TargetWorkspaceID = &target
	// 실패한 단계의 개수는 남기지 않는다 (Python 은 예외가 나면 그 필드에 넣지 않는다)
	states, err := o.migrateState(ctx, ws.ID, target)
	if err != nil {
		return fail(err)
	}
	r.StateVersionsMigrated = states
	vars, err := o.migrateVariables(ctx, ws.ID, target)
	if err != nil {
		return fail(err)
	}
	r.VariablesMigrated = vars
	if req.IncludeRunHistory {
		if n, err := o.tfc.runCount(ctx, ws.ID); err == nil {
			r.RunsMigrated = n
		} else {
			o.log.Warn(fmt.Sprintf("실행 이력 조회 실패 (ws=%s): %s — 건너뜀", ws.ID, err))
		}
	}
	r.Status, r.CompletedAt = statusCompleted, o.stamp()
	return r
}

// createWorkspace 는 플랫폼에 워크스페이스를 만든다. 같은 이름이 이미 있으면 그것을 쓴다 (다시 돌려도 하나).
func (o orchestrator) createWorkspace(ctx context.Context, req JobCreate, ws tfcWorkspace) (string, error) {
	if req.TargetProjectID == nil || *req.TargetProjectID == "" {
		return "", errors.New("target_project_id가 필요합니다.")
	}
	project := *req.TargetProjectID
	orgID := ""
	if status, body, err := o.call(ctx, http.MethodGet, o.workspaceURL+"/api/v1/projects/"+project, nil, 30*time.Second, ""); err != nil {
		return "", err
	} else if status < 400 {
		var p struct {
			OrganizationID string `json:"organization_id"`
		}
		json.Unmarshal(body, &p)
		orgID = p.OrganizationID
	} else {
		o.log.Error(fmt.Sprintf("프로젝트 조회 실패: %d - %s", status, head(string(body), 200)))
	}
	if orgID == "" {
		return "", fmt.Errorf("프로젝트 %s에서 organization_id를 찾을 수 없습니다.", project)
	}

	q := url.Values{"project_id": {project}, "name": {ws.Name}}
	if status, body, err := o.call(ctx, http.MethodGet, o.workspaceURL+"/api/v1/workspaces?"+q.Encode(), nil, 30*time.Second, ""); err != nil {
		return "", err
	} else if status < 400 {
		// 목록 응답은 {"workspaces": [...], "total", "status_counts"} 다 (WorkspaceListResponse)
		var existing struct {
			Workspaces []map[string]any `json:"workspaces"`
		}
		if json.Unmarshal(body, &existing) == nil {
			for _, e := range existing.Workspaces {
				if e["name"] == ws.Name {
					if id, ok := e["id"].(string); ok {
						o.log.Info(fmt.Sprintf("워크스페이스 '%s' 이미 존재 (id=%s), 기존 것 사용", ws.Name, id))
						return id, nil
					}
				}
			}
		}
	}

	vcs := map[string]any{}
	json.Unmarshal(ws.VCSRepo, &vcs)
	description := "Migrated from TFC (" + req.TFCOrganization + ")"
	if ws.Description != nil && *ws.Description != "" {
		description = *ws.Description
	}
	payload := map[string]any{
		"name": ws.Name, "description": description, "opentofu_version": "1.11.5",
		"working_directory": deref(ws.WorkingDirectory), "vcs_repo_url": stringOr(vcs["repository-http-url"]),
		"vcs_branch": stringOr(vcs["branch"]), "organization_id": orgID, "project_id": project,
	}
	if req.VCSProviderID != nil && *req.VCSProviderID != "" {
		payload["vcs_provider_id"] = *req.VCSProviderID
	}
	status, body, err := o.call(ctx, http.MethodPost, o.workspaceURL+"/api/v1/workspaces", payload, 30*time.Second, "")
	if err != nil {
		return "", err
	}
	if status >= 400 {
		return "", fmt.Errorf("워크스페이스 생성 실패: %d - %s", status, head(string(body), 200))
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return "", fmt.Errorf("워크스페이스 생성 응답 body가 비어있습니다. status=%d", status)
	}
	var created map[string]any
	if err := json.Unmarshal(body, &created); err != nil {
		return "", fmt.Errorf("워크스페이스 생성 응답 파싱 실패: %s, status=%d, body=%s", err, status, head(string(body), 200))
	}
	id, _ := created["id"].(string)
	if id == "" {
		return "", fmt.Errorf("워크스페이스 생성 응답에 id가 없습니다: %s", head(string(body), 200))
	}

	// TFC 파일 트리거 → 플랫폼 VCS 트리거 (trigger-patterns 우선, 없으면 trigger-prefixes)
	if ws.FileTriggersEnabled {
		patterns := ws.TriggerPatterns
		if len(patterns) == 0 {
			patterns = ws.TriggerPrefixes
		}
		trigger := map[string]any{"file_trigger_enabled": true}
		if len(patterns) > 0 {
			trigger["file_trigger_patterns"] = patterns
		}
		status, body, err := o.call(ctx, http.MethodPatch, o.workspaceURL+"/api/v1/workspaces/"+id+"/vcs-trigger", trigger, 30*time.Second, "")
		if err != nil {
			return "", err
		}
		if status >= 400 {
			o.log.Warn(fmt.Sprintf("VCS 트리거 설정 실패: %d - %s", status, head(string(body), 200)))
		}
	}
	return id, nil
}

// migrateState 는 현재 상태 파일을 옮긴다. 조회 실패·URL 없음·업로드 거절(4xx·5xx)은 건너뛰고 0,
// 내려받기 실패와 state 서비스에 닿지 않는 것은 오류다 (Python 에서 예외가 그대로 올라가 그 워크스페이스가 실패한다).
func (o orchestrator) migrateState(ctx context.Context, tfcWorkspaceID, target string) (int, error) {
	current, err := o.tfc.currentState(ctx, tfcWorkspaceID)
	if err != nil {
		o.log.Warn(fmt.Sprintf("현재 상태 조회 실패 (ws=%s): %s — 건너뜀", tfcWorkspaceID, err))
		return 0, nil
	}
	if current == nil || current.DownloadURL == nil || *current.DownloadURL == "" {
		o.log.Warn(fmt.Sprintf("상태 다운로드 URL 없음 (ws=%s) — 건너뜀", tfcWorkspaceID))
		return 0, nil
	}
	state, err := o.tfc.downloadState(ctx, *current.DownloadURL)
	if err != nil {
		return 0, err
	}
	status, body, err := o.call(ctx, http.MethodPut, o.stateURL+"/api/v1/state/"+target, state, 60*time.Second, "application/json")
	if err != nil {
		return 0, err
	}
	if status >= 400 {
		o.log.Warn(fmt.Sprintf("상태 업로드 실패 (ws=%s): %d - %s", tfcWorkspaceID, status, head(string(body), 200)))
		return 0, nil
	}
	o.log.Info(fmt.Sprintf("상태 업로드 성공 (ws=%s, serial=%d)", tfcWorkspaceID, current.Serial))
	return 1, nil
}

// migrateVariables 는 변수를 옮긴다 (민감 값은 TFC 가 주지 않아 빈 값). 성공한 개수다.
// workspace 서비스에 닿지 않으면 오류다 (Python 과 같다).
func (o orchestrator) migrateVariables(ctx context.Context, tfcWorkspaceID, target string) (int, error) {
	vars, err := o.tfc.variables(ctx, tfcWorkspaceID)
	if err != nil {
		o.log.Warn(fmt.Sprintf("변수 목록 조회 실패 (ws=%s): %s — 건너뜀", tfcWorkspaceID, err))
		return 0, nil
	}
	count := 0
	for _, v := range vars {
		value := ""
		if !v.Sensitive {
			value = deref(v.Value)
		}
		payload := map[string]any{"key": v.Key, "value": value, "category": v.Category, "hcl": v.HCL,
			"sensitive": v.Sensitive, "description": deref(v.Description)}
		status, _, err := o.call(ctx, http.MethodPost, o.workspaceURL+"/api/v1/workspaces/"+target+"/variables", payload, 30*time.Second, "")
		if err != nil {
			return count, err
		}
		if status < 400 {
			count++
		} else {
			o.log.Warn(fmt.Sprintf("변수 '%s' 마이그레이션 실패: %d", v.Key, status))
		}
	}
	return count, nil
}

// rollback 은 만든 워크스페이스를 지운다. 지운 결과는 skipped, 작업은 failed.
func (o orchestrator) rollback(ctx context.Context, job *Job) {
	for i := range job.WorkspaceResults {
		r := &job.WorkspaceResults[i]
		if r.Status != statusCompleted || r.TargetWorkspaceID == nil || *r.TargetWorkspaceID == "" {
			continue
		}
		if _, _, err := o.call(ctx, http.MethodDelete, o.workspaceURL+"/api/v1/workspaces/"+*r.TargetWorkspaceID, nil, 30*time.Second, ""); err != nil {
			o.log.Error(fmt.Sprintf("워크스페이스 %s 롤백 실패: %s", *r.TargetWorkspaceID, err))
			continue
		}
		r.Status = statusSkipped
	}
	job.Status, job.UpdatedAt = statusFailed, o.stamp()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func stringOr(v any) string {
	s, _ := v.(string)
	return s
}
