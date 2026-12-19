package state

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/redis/go-redis/v9"

	"osi/internal/pytime"
)

// httpError 는 Python HTTPException 이다.
type httpError struct {
	status int
	detail string
}

func (e httpError) Error() string { return e.detail }

var errWorkspaceNotFound = httpError{http.StatusNotFound, "Workspace not found"}

// guard 는 이름 변경·삭제 중인 워크스페이스의 상태 쓰기를 막는 표시다 (Python WriteGuard).
// Redis 에 두어 모든 인스턴스(Python 판 포함)가 같은 표시를 본다. 처리하던 인스턴스가 죽어도 TTL 로 풀린다.
type guard interface {
	block(ctx context.Context, workspaceIDs []string, reason string) error
	unblock(ctx context.Context, workspaceIDs []string) error
	isBlocked(ctx context.Context, workspaceID string) (bool, error)
}

const guardPrefix = "state_write_block:"

type redisGuard struct {
	client *redis.Client
	ttl    time.Duration
}

func (g redisGuard) block(ctx context.Context, ids []string, reason string) error {
	pipe := g.client.Pipeline()
	for _, id := range ids {
		pipe.Set(ctx, guardPrefix+id, reason, g.ttl)
	}
	_, err := pipe.Exec(ctx)
	return err
}

func (g redisGuard) unblock(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = guardPrefix + id
	}
	return g.client.Del(ctx, keys...).Err()
}

func (g redisGuard) isBlocked(ctx context.Context, id string) (bool, error) {
	n, err := g.client.Exists(ctx, guardPrefix+id).Result()
	return n > 0, err
}

type service struct {
	s3           bucket
	guard        guard
	workspaceURL string // workspace 서비스 (이름 조회)
	http         *http.Client
	log          *slog.Logger
}

// names 는 workspace 서비스에서 조직 이름과 워크스페이스 이름을 받는다. 캐시하지 않는다:
// 다른 인스턴스가 이름을 바꾸면 캐시가 옛 S3 키를 가리킨다. 200 이 아니거나 닿지 않으면 404 다.
func (s service) names(ctx context.Context, workspaceID string) (string, string, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, s.workspaceURL+"/api/v1/workspaces/"+url.PathEscape(workspaceID), nil)
	resp, err := s.http.Do(req)
	if err != nil {
		s.log.Warn(fmt.Sprintf("워크스페이스 정보 조회 실패: workspace_id=%s, error=%s", workspaceID, err))
		return "", "", errWorkspaceNotFound
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		s.log.Warn(fmt.Sprintf("workspace-service 비정상 응답: status=%d, body=%s", resp.StatusCode, truncate(body, 500)))
		return "", "", errWorkspaceNotFound
	}
	var ws struct {
		OrganizationName string `json:"organization_name"`
		OrganizationSlug string `json:"organization_slug"`
		Name             string `json:"name"`
	}
	if err := json.Unmarshal(body, &ws); err != nil {
		s.log.Warn(fmt.Sprintf("워크스페이스 정보 조회 실패: workspace_id=%s, error=%s", workspaceID, err))
		return "", "", errWorkspaceNotFound
	}
	return or(ws.OrganizationName, ws.OrganizationSlug), ws.Name, nil
}

// StateResponse 는 Python StateResponse 다 (data 는 상태 파일 원문).
type StateResponse struct {
	WorkspaceID string       `json:"workspace_id"`
	Data        string       `json:"data"`
	VersionID   string       `json:"version_id"`
	Serial      *int64       `json:"serial"`
	Lineage     *string      `json:"lineage"`
	SizeBytes   int          `json:"size_bytes"`
	CreatedAt   *pytime.Time `json:"created_at"`
}

func (s service) read(ctx context.Context, workspaceID string, versionID *string, org, name string) ([]byte, Version, error) {
	raw, v, err := s.s3.get(ctx, workspaceID, versionID, org, name)
	if errors.Is(err, errNotFound) {
		if versionID != nil && *versionID != "" {
			return nil, v, httpError{http.StatusNotFound, "State version not found"}
		}
		return nil, v, httpError{http.StatusNotFound, "State not found"}
	}
	return raw, v, err
}

func (s service) getState(ctx context.Context, workspaceID string, versionID *string) (StateResponse, error) {
	org, name, err := s.names(ctx, workspaceID)
	if err != nil {
		return StateResponse{}, err
	}
	raw, v, err := s.read(ctx, workspaceID, versionID, org, name)
	if err != nil {
		return StateResponse{}, err
	}
	if !utf8.Valid(raw) {
		return StateResponse{}, errors.New("상태 파일이 UTF-8 이 아니다")
	}
	created := v.CreatedAt
	return StateResponse{WorkspaceID: workspaceID, Data: string(raw), VersionID: v.S3VersionID, Serial: v.Serial,
		Lineage: v.Lineage, SizeBytes: v.SizeBytes, CreatedAt: &created}, nil
}

type resourceItem struct {
	Address    string          `json:"address"`
	Type       string          `json:"type"`
	Name       string          `json:"name"`
	Provider   string          `json:"provider"`
	Attributes json.RawMessage `json:"attributes"`
}

type resourceList struct {
	WorkspaceID   string         `json:"workspace_id"`
	Resources     []resourceItem `json:"resources"`
	Total         int            `json:"total"`
	ResourceCount int            `json:"resource_count"`
}

// getResources 는 managed 리소스 목록이다. 상태가 없거나(새 워크스페이스) 읽지 못하면 빈 목록이다.
func (s service) getResources(ctx context.Context, workspaceID string) (resourceList, error) {
	empty := resourceList{WorkspaceID: workspaceID, Resources: []resourceItem{}}
	org, name, err := s.names(ctx, workspaceID)
	if err != nil {
		return empty, err
	}
	raw, _, err := s.s3.get(ctx, workspaceID, nil, org, name)
	if err != nil {
		return empty, nil
	}
	list, ok, err := resources(raw)
	if !ok {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	for _, r := range list {
		var attrs map[string]json.RawMessage
		if json.Unmarshal(r.attributes, &attrs) != nil || attrs == nil {
			return empty, errors.New("attributes 가 객체가 아니다") // pydantic dict[str, Any]
		}
		empty.Resources = append(empty.Resources, resourceItem{r.address, r.typ, r.name, r.provider, r.attributes})
	}
	empty.Total, empty.ResourceCount = len(empty.Resources), len(empty.Resources)
	return empty, nil
}

func (s service) updateState(ctx context.Context, workspaceID string, data []byte, runID, userID *string) (Version, error) {
	blocked, err := s.guard.isBlocked(ctx, workspaceID)
	if err != nil {
		return Version{}, err
	}
	if blocked {
		return Version{}, httpError{http.StatusLocked, "Workspace is locked"}
	}
	org, name, err := s.names(ctx, workspaceID)
	if err != nil {
		return Version{}, err
	}
	return s.s3.store(ctx, workspaceID, data, runID, userID, org, name)
}

type versionList struct {
	WorkspaceID string    `json:"workspace_id"`
	Versions    []Version `json:"versions"`
	Total       int       `json:"total"`
}

func (s service) listVersions(ctx context.Context, workspaceID string) (versionList, error) {
	org, name, err := s.names(ctx, workspaceID)
	if err != nil {
		return versionList{}, err
	}
	versions := s.s3.listVersions(ctx, workspaceID, org, name)
	return versionList{WorkspaceID: workspaceID, Versions: versions, Total: len(versions)}, nil
}

type stateDiff struct {
	WorkspaceID      string       `json:"workspace_id"`
	Version1ID       string       `json:"version1_id"`
	Version2ID       string       `json:"version2_id"`
	AddedResources   []diffChange `json:"added_resources"`
	RemovedResources []diffChange `json:"removed_resources"`
	ChangedResources []diffChange `json:"changed_resources"`
}

func (s service) diffVersions(ctx context.Context, workspaceID, v1, v2 string) (stateDiff, error) {
	org, name, err := s.names(ctx, workspaceID)
	if err != nil {
		return stateDiff{}, err
	}
	raw1, _, err := s.read(ctx, workspaceID, &v1, org, name)
	if err != nil {
		return stateDiff{}, err
	}
	raw2, _, err := s.read(ctx, workspaceID, &v2, org, name)
	if err != nil {
		return stateDiff{}, err
	}
	added, removed, changed := diff(raw1, raw2)
	return stateDiff{workspaceID, v1, v2, nonNil(added), nonNil(removed), nonNil(changed)}, nil
}

// renameWorkspace 는 이름 변경 동안 그 워크스페이스의 쓰기를 막고 상태 키를 옮긴다.
func (s service) renameWorkspace(ctx context.Context, workspaceID, oldOrg, oldName, newOrg, newName string) error {
	if err := s.guard.block(ctx, []string{workspaceID}, "rename"); err != nil {
		return err
	}
	defer s.unblock(ctx, []string{workspaceID})
	if err := s.s3.rename(ctx, oldOrg, oldName, newOrg, newName); err != nil {
		s.log.Error(fmt.Sprintf("rename_workspace_state 실패: workspace_id=%s, %s/%s → %s/%s: %s", workspaceID, oldOrg, oldName, newOrg, newName, err))
		return err
	}
	s.log.Info(fmt.Sprintf("rename_workspace_state 완료: workspace_id=%s, %s/%s → %s/%s", workspaceID, oldOrg, oldName, newOrg, newName))
	return nil
}

func (s service) deleteState(ctx context.Context, workspaceID string) error {
	if err := s.guard.block(ctx, []string{workspaceID}, "delete"); err != nil {
		return err
	}
	defer s.unblock(ctx, []string{workspaceID})
	org, name, err := s.names(ctx, workspaceID)
	if err != nil {
		return err
	}
	if err := s.s3.deleteKey(ctx, org, name); err != nil {
		s.log.Error(fmt.Sprintf("delete_workspace_state 실패: workspace_id=%s: %s", workspaceID, err))
		return err
	}
	s.log.Info(fmt.Sprintf("delete_workspace_state 완료: workspace_id=%s, org=%s, ws=%s", workspaceID, org, name))
	return nil
}

type workspaceRef struct{ id, name string }

// renameOrganization 은 조직의 모든 워크스페이스 상태 키를 옮긴다. workspaces 가 nil 이면 workspace 서비스에서 목록을 받는다
// (예전 동작). 하나라도 실패하면 옮긴 것을 되돌린다. 이미 옮긴 워크스페이스는 건너뛰므로 다시 돌려도 된다.
func (s service) renameOrganization(ctx context.Context, organizationID, oldOrg, newOrg string, workspaces []workspaceRef) error {
	if workspaces == nil {
		var err error
		if workspaces, err = s.organizationWorkspaces(ctx, organizationID); err != nil {
			return err
		}
	}
	ids := make([]string, len(workspaces))
	for i, ws := range workspaces {
		ids[i] = ws.id
	}
	if err := s.guard.block(ctx, ids, "rename-organization"); err != nil {
		return err
	}
	defer s.unblock(ctx, ids)
	var done []string
	for _, ws := range workspaces {
		if err := s.s3.rename(ctx, oldOrg, ws.name, newOrg, ws.name); err != nil {
			s.log.Error(fmt.Sprintf("rename_organization_states: 실패, rollback 시작: org_id=%s, completed=%d, error=%s", organizationID, len(done), err))
			for _, name := range done {
				if rerr := s.s3.rename(ctx, newOrg, name, oldOrg, name); rerr != nil {
					s.log.Error(fmt.Sprintf("rename_organization_states: rollback 실패: ws_name=%s, error=%s", name, rerr))
				}
			}
			return runtimef("Organization rename 실패 (rollback 완료): %s", err)
		}
		done = append(done, ws.name)
	}
	s.log.Info(fmt.Sprintf("rename_organization_states: 모든 workspace 이동 완료: org_id=%s, count=%d", organizationID, len(done)))
	return nil
}

// organizationWorkspaces 는 Python 과 같은 주소를 부르고 리다이렉트를 따라가지 않는다.
func (s service) organizationWorkspaces(ctx context.Context, organizationID string) ([]workspaceRef, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet,
		s.workspaceURL+"/api/v1/workspaces?organization_id="+url.QueryEscape(organizationID), nil)
	client := *s.http
	client.Timeout = 30 * time.Second
	resp, err := client.Do(req)
	if err != nil {
		return nil, httpError{http.StatusBadGateway, "Workspace Service 조회 실패: " + err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, httpError{http.StatusBadGateway, fmt.Sprintf("Workspace Service 비정상 응답: %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var items []struct{ ID, Name string }
	if json.Unmarshal(body, &items) != nil {
		var page struct {
			Items []struct{ ID, Name string } `json:"items"`
		}
		if err := json.Unmarshal(body, &page); err != nil {
			return nil, err
		}
		items = page.Items
	}
	refs := make([]workspaceRef, len(items))
	for i, it := range items {
		refs[i] = workspaceRef{it.ID, it.Name}
	}
	return refs, nil
}

// unblock 은 쓰기 차단을 푼다. 실패해도 TTL 이 지나면 풀린다.
func (s service) unblock(ctx context.Context, ids []string) {
	if err := s.guard.unblock(context.WithoutCancel(ctx), ids); err != nil {
		s.log.Error("쓰기 차단 해제 실패 (TTL 뒤 풀린다): " + err.Error())
	}
}

func nonNil(c []diffChange) []diffChange {
	if c == nil {
		return []diffChange{}
	}
	return c
}

func truncate(b []byte, n int) string {
	if len(b) > n {
		b = b[:n]
	}
	return string(b)
}

func or(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}
