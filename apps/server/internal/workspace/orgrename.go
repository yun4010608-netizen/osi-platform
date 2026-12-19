package workspace

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/httpapi"
	"osi/internal/pyjson"
)

// 조직 이름 바꾸기 (Python routes/org.py update_org, services/org_rename.py). 상태 파일 키가 organizations/<이름>/... 라
// 이름을 바꾸면 state 서비스가 키를 옮긴다. 그동안 조직의 모든 워크스페이스를 org-rename:{조직} 주인으로 잠근다.
// 여러 인스턴스: org_rename:{조직}(60초, 15초마다 갱신)을 잡은 한 요청만 진행한다. 진행하던 인스턴스가 죽으면 pending_name 이
// 남는다 — 이어받기 루프가 진행 표시 없이 60초 넘게 남은 이름 바꾸기를 이어서 끝낸다. 키·잠금 주인이 Python 과 같아 섞여 돌아도 된다.
//
// Python 과 다른 것 (설계 결함 5): 잠금 해제 실패를 삼키면 org-rename: 잠금이 남는다 (실행 엔진의 reaper 는 이 주인을 건너뛴다).
// 이어받기 루프가 진행 표시를 잡은 채로, 이름 바꾸기가 끝난 조직의 org-rename: 잠금을 푼다.

const (
	orgRenameKey     = "org_rename:" // 진행 표시 (Python PROGRESS_KEY_PREFIX)
	orgRenameOwner   = "org-rename:" // 잠금 주인 (osi.common.locks.ORG_RENAME_LOCK_PREFIX)
	orgRenameTTL     = 60 * time.Second
	orgRenameRefresh = 15 * time.Second
)

// Python re 의 \w 는 유니코드 글자·숫자와 _ 다.
var orgNamePattern = regexp.MustCompile(`^[\p{L}\p{N}_ .:=+\-@]+$`)

var (
	releaseIfOwner = redis.NewScript("if redis.call('get', KEYS[1]) == ARGV[1] then return redis.call('del', KEYS[1]) end\nreturn 0")
	refreshIfOwner = redis.NewScript("if redis.call('get', KEYS[1]) == ARGV[1] then return redis.call('expire', KEYS[1], ARGV[2]) end\nreturn 0")
)

type renameError struct {
	status int
	detail string
}

func (e *renameError) Error() string { return e.detail }

func validateOrgName(name string) (string, error) {
	cleaned := strings.TrimSpace(name)
	if n := len([]rune(cleaned)); n == 0 || n > 120 {
		return "", &renameError{http.StatusUnprocessableEntity, "조직 이름은 1~120자여야 합니다."}
	}
	if strings.ContainsFunc(cleaned, func(r rune) bool { return r == '/' || r < 32 }) {
		return "", &renameError{http.StatusUnprocessableEntity, "조직 이름에 '/' 나 제어 문자를 쓸 수 없습니다."}
	}
	if !orgNamePattern.MatchString(cleaned) {
		return "", &renameError{http.StatusUnprocessableEntity, "조직 이름에는 문자·숫자·공백과 _ . : = + - @ 만 쓸 수 있습니다."}
	}
	return cleaned, nil
}

// updateOrg 는 PUT /api/v1/org/ 다 (description 은 저장할 칸이 없어 받기만 한다).
func (s *service) updateOrg(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	fields := []field{{name: "name", kind: httpapi.String, nullable: true}, {name: "description", kind: httpapi.String, nullable: true}}
	v, errs := readFields(obj, fields, false)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx := r.Context()
	o, err := s.defaultOrg(ctx, true)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if name, ok := v["name"].(string); ok {
		// 상태 파일을 옮기기 시작하면 클라이언트가 끊어도 끝까지 한다
		if err := s.renameOrg(context.WithoutCancel(ctx), o, name, callerFrom(r).actor()); err != nil {
			var re *renameError
			if errors.As(err, &re) {
				httpError(w, r, re.status, re.detail)
			} else {
				internalError(w, r, s.log, err)
			}
			return
		}
		if o, err = s.readOrgByID(ctx, o.id); err != nil {
			internalError(w, r, s.log, err)
			return
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("message", "ok", "name", o.name))
}

func (s *service) readOrgByID(ctx context.Context, id string) (organization, error) {
	var o organization
	err := s.db.QueryRowContext(ctx, "SELECT id, name, pending_name, slug, created_at FROM organizations WHERE id = ?", id).
		Scan(&o.id, &o.name, &o.pendingName, &o.slug, &o.createdAt)
	return o, err
}

func (s *service) renameOrg(ctx context.Context, o organization, newName, user string) error {
	newName, err := validateOrgName(newName)
	if err != nil {
		return err
	}
	pending := o.pendingName.String
	if pending != "" && pending != newName {
		return &renameError{http.StatusConflict, fmt.Sprintf("이전 이름 변경('%s')이 아직 끝나지 않았습니다. 끝난 뒤 다시 시도하세요.", pending)}
	}
	if pending == "" && newName == o.name {
		return nil
	}
	token, err := s.claimRename(ctx, o.id)
	if err != nil {
		return err
	}
	if token == "" {
		return &renameError{http.StatusConflict, "이 조직의 이름 변경이 이미 진행 중입니다."}
	}
	defer s.releaseRename(o.id, token)
	return s.runRename(ctx, o, newName, user, token, pending != "")
}

func (s *service) claimRename(ctx context.Context, orgID string) (string, error) {
	token := randomHex(32)
	ok, err := s.redis.SetNX(ctx, orgRenameKey+orgID, token, orgRenameTTL).Result()
	if err != nil || !ok {
		return "", err
	}
	return token, nil
}

func (s *service) releaseRename(orgID, token string) {
	if err := releaseIfOwner.Run(context.Background(), s.redis, []string{orgRenameKey + orgID}, token).Err(); err != nil {
		s.log.Warn(fmt.Sprintf("조직 이름 변경 진행 표시 해제 실패 (TTL 로 사라진다): org_id=%s", orgID))
	}
}

// keepRenameProgress 는 진행 표시를 15초마다 늘린다. 다른 인스턴스가 가져갔으면 lost 를 세워 다음 단계로 넘어가지 않게 한다.
func (s *service) keepRenameProgress(ctx context.Context, orgID, token string, lost *atomic.Bool) {
	key := orgRenameKey + orgID
	t := time.NewTicker(orgRenameRefresh)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		n, err := refreshIfOwner.Run(ctx, s.redis, []string{key}, token, int(orgRenameTTL.Seconds())).Int()
		if err == nil && n == 1 {
			continue
		}
		if err == nil {
			if ok, err := s.redis.SetNX(ctx, key, token, orgRenameTTL).Result(); err == nil && ok {
				s.log.Warn(fmt.Sprintf("조직 이름 변경 진행 표시가 만료되어 다시 잡음: org_id=%s", orgID))
				continue
			}
			if v, err := s.redis.Get(ctx, key).Result(); err == nil && v != token {
				lost.Store(true)
				s.log.Error(fmt.Sprintf("조직 이름 변경 진행 표시를 다른 인스턴스가 가져감, 다음 단계로 넘어가지 않음: org_id=%s", orgID))
				return
			}
		}
		if err != nil && ctx.Err() == nil {
			s.log.Warn(fmt.Sprintf("조직 이름 변경 진행 표시 갱신 실패: org_id=%s", orgID))
		}
	}
}

type renameWorkspace struct{ id, name string }

func (s *service) runRename(ctx context.Context, o organization, newName, user, token string, resuming bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var lost atomic.Bool
	go s.keepRenameProgress(ctx, o.id, token, &lost)
	owner := orgRenameOwner + o.id
	stillOwner := func() error {
		if lost.Load() {
			return &renameError{http.StatusConflict, "다른 인스턴스가 이 이름 변경을 이어받아 여기서는 멈춥니다."}
		}
		return nil
	}
	clearPending := func() error {
		_, err := s.db.ExecContext(ctx, "UPDATE organizations SET pending_name = NULL WHERE id = ?", o.id)
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE organizations SET pending_name = ? WHERE id = ?", newName, o.id); err != nil {
		return err
	}
	var workspaces []renameWorkspace
	rows, err := s.db.QueryContext(ctx, "SELECT id, name FROM workspaces WHERE organization_id = ? ORDER BY id", o.id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var ws renameWorkspace
		if err := rows.Scan(&ws.id, &ws.name); err != nil {
			rows.Close()
			return err
		}
		workspaces = append(workspaces, ws)
	}
	rows.Close()
	// 잠금 서비스에 닿지 못하면 잡은 잠금·pending_name 을 그대로 두고 멈춘다 (이어받기 루프가 같은 주인으로 다시 잡고 끝낸다)
	blocked, err := s.lockForRename(ctx, workspaces, owner, user)
	if err != nil {
		return err
	}
	unlockAll := func() {
		for _, ws := range workspaces {
			s.releaseLock(ctx, ws.id, owner, user) // 실패는 기록만 (이어받기 루프가 남은 잠금을 푼다, 결함 5)
		}
	}
	if len(blocked) > 0 {
		unlockAll()
		if err := clearPending(); err != nil {
			return err
		}
		sort.Strings(blocked)
		quoted := make([]string, len(blocked))
		for i, b := range blocked {
			quoted[i] = pyRepr(b)
		}
		// Python 은 dict 를 str() 로 메시지에 넣는다
		msg := "실행 중이거나 승인을 기다리는 Run 이 있어 이름을 바꿀 수 없습니다: " + strings.Join(blocked, ", ")
		return &renameError{http.StatusConflict, "{'message': " + pyRepr(msg) + ", 'workspaces': [" + strings.Join(quoted, ", ") + "]}"}
	}
	if err := stillOwner(); err != nil {
		return err
	}
	if err := s.moveStates(ctx, o.id, o.name, newName, workspaces); err != nil {
		if cerr := clearPending(); cerr != nil {
			return cerr
		}
		unlockAll()
		return err
	}
	if err := stillOwner(); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE organizations SET name = ?, pending_name = NULL WHERE id = ?", newName, o.id); err != nil {
		return err
	}
	unlockAll()
	suffix := ""
	if resuming {
		suffix = " (이어받음)"
	}
	s.log.Info(fmt.Sprintf("조직 이름 변경 완료: org_id=%s, %s → %s, workspaces=%d%s", o.id, o.name, newName, len(workspaces), suffix))
	return nil
}

// lockForRename 은 조직의 워크스페이스를 모두 잠그고 잡지 못한 이름을 돌려준다 (각 10초). 200 이 아니면 잡지 못한 것이고,
// 400 이상(409 빼고)·연결 실패는 오류다.
func (s *service) lockForRename(ctx context.Context, workspaces []renameWorkspace, owner, user string) ([]string, error) {
	var blocked []string
	for _, ws := range workspaces {
		body, _ := json.Marshal(pyjson.KV("run_id", owner, "user_id", user, "operation", "org-rename"))
		rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		req, _ := http.NewRequestWithContext(rctx, http.MethodPost, s.lockURL+"/api/v1/locks/"+url.PathEscape(ws.id)+"/lock", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.http.Do(req)
		if err != nil {
			cancel()
			return nil, &renameError{http.StatusBadGateway, "잠금 서비스에 닿지 못했습니다: " + err.Error()}
		}
		resp.Body.Close()
		cancel()
		switch {
		case resp.StatusCode == http.StatusOK:
		case resp.StatusCode == http.StatusConflict || resp.StatusCode < 400:
			blocked = append(blocked, ws.name)
		default:
			return nil, &renameError{http.StatusBadGateway, fmt.Sprintf("잠금 서비스에 닿지 못했습니다: HTTP %d", resp.StatusCode)}
		}
	}
	return blocked, nil
}

// moveStates 는 state 서비스가 조직의 상태 파일 키를 옮기게 한다 (10분). 실패면 502.
func (s *service) moveStates(ctx context.Context, orgID, oldName, newName string, workspaces []renameWorkspace) error {
	list := make([]any, len(workspaces))
	for i, ws := range workspaces {
		list[i] = pyjson.KV("id", ws.id, "name", ws.name)
	}
	body, _ := json.Marshal(pyjson.KV("organization_id", orgID, "old_org_name", oldName, "new_org_name", newName, "workspaces", list))
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.stateURL+"/api/v1/state/rename-organization", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return &renameError{http.StatusBadGateway, "상태 서비스에 닿지 못했습니다: " + err.Error()}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		text, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if r := []rune(string(text)); len(r) > 300 {
			text = []byte(string(r[:300]))
		}
		return &renameError{http.StatusBadGateway, "상태 파일을 옮기지 못해 되돌렸습니다: " + string(text)}
	}
	return nil
}

// ── 이어받기 루프 ──

// orgRenameLoop 는 30초마다 끊긴 이름 바꾸기를 이어서 끝내고, 끝난 조직의 남은 org-rename: 잠금을 푼다.
func (s *service) orgRenameLoop(ctx context.Context) {
	suspected := map[string]time.Time{} // 진행 표시 없이 처음 본 시각 (한 번 더 보고 60초 지나야 이어받는다)
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if err := s.resumeRenames(ctx, suspected, time.Now()); err != nil {
			s.log.Error(fmt.Sprintf("조직 이름 변경 이어받기 주기 실패: %s", err))
		}
		s.releaseLeftoverRenameLocks(ctx)
	}
}

func (s *service) resumeRenames(ctx context.Context, suspected map[string]time.Time, now time.Time) error {
	ids, err := s.ids(ctx, "SELECT id FROM organizations WHERE pending_name IS NOT NULL")
	if err != nil {
		return err
	}
	pending := map[string]bool{}
	for _, id := range ids {
		pending[id] = true
	}
	for id := range suspected {
		if !pending[id] {
			delete(suspected, id)
		}
	}
	for _, id := range ids {
		if n, err := s.redis.Exists(ctx, orgRenameKey+id).Result(); err != nil || n > 0 {
			delete(suspected, id)
			continue
		}
		first, seen := suspected[id]
		if !seen {
			suspected[id] = now
			continue
		}
		if now.Sub(first) < orgRenameTTL {
			continue
		}
		delete(suspected, id)
		token, err := s.claimRename(ctx, id)
		if err != nil || token == "" {
			continue
		}
		func() {
			defer s.releaseRename(id, token)
			o, err := s.readOrgByID(ctx, id)
			if err != nil || !o.pendingName.Valid || o.pendingName.String == "" {
				return
			}
			s.log.Warn(fmt.Sprintf("끊긴 조직 이름 변경을 이어서 끝냄: org_id=%s, %s → %s", id, o.name, o.pendingName.String))
			if err := s.runRename(ctx, o, o.pendingName.String, "system", token, true); err != nil {
				s.log.Error(fmt.Sprintf("조직 이름 변경 이어받기 실패: org_id=%s, %s", id, err))
			}
		}()
	}
	return nil
}

// releaseLeftoverRenameLocks 는 이름 바꾸기가 끝난(pending_name 없음) 조직의 org-rename: 잠금을 푼다 (설계 결함 5).
// 그 조직의 진행 표시를 잡은 채로 확인하고 푼다 — 새로 시작한 이름 바꾸기의 잠금을 풀지 않게.
func (s *service) releaseLeftoverRenameLocks(ctx context.Context) {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(rctx, http.MethodGet, s.lockURL+"/api/v1/locks", nil)
	resp, err := s.http.Do(req)
	if err != nil {
		return
	}
	var items []map[string]any
	err = json.NewDecoder(resp.Body).Decode(&items)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		return
	}
	byOrg := map[string][]string{}
	for _, it := range items {
		runID, _ := it["run_id"].(string)
		wsID, _ := it["workspace_id"].(string)
		if strings.HasPrefix(runID, orgRenameOwner) && wsID != "" {
			org := strings.TrimPrefix(runID, orgRenameOwner)
			byOrg[org] = append(byOrg[org], wsID)
		}
	}
	for org, workspaces := range byOrg {
		token, err := s.claimRename(ctx, org)
		if err != nil || token == "" {
			continue // 이름 바꾸기가 진행 중이다
		}
		func() {
			defer s.releaseRename(org, token)
			var pending sql.NullString
			err := s.db.QueryRowContext(ctx, "SELECT pending_name FROM organizations WHERE id = ?", org).Scan(&pending)
			if (err != nil && !errors.Is(err, sql.ErrNoRows)) || pending.Valid {
				return // 끝나지 않은 이름 바꾸기는 이어받기가 끝내며 푼다
			}
			for _, ws := range workspaces {
				s.log.Warn(fmt.Sprintf("끝난 조직 이름 변경이 남긴 잠금을 푼다: org_id=%s, workspace_id=%s", org, ws))
				s.releaseLock(ctx, ws, orgRenameOwner+org, "system")
			}
		}()
	}
}

// pyRepr 는 Python repr(str) 이다 (작은따옴표, 작은따옴표만 있고 큰따옴표가 없으면 큰따옴표).
func pyRepr(s string) string {
	quote := byte('\'')
	if strings.Contains(s, "'") && !strings.Contains(s, `"`) {
		quote = '"'
	}
	var b strings.Builder
	b.WriteByte(quote)
	for _, r := range s {
		switch {
		case r == '\\':
			b.WriteString(`\\`)
		case r == rune(quote):
			b.WriteString(`\` + string(r))
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\r':
			b.WriteString(`\r`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			fmt.Fprintf(&b, `\x%02x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte(quote)
	return b.String()
}
