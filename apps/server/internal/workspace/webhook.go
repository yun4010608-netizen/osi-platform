package workspace

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"osi/internal/execution"
	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// GitHub webhook (Python routes/internal.py handle_github_webhook, services/webhook_service.py). gateway 가 서명이 있는
// push·pull_request 를 기다리지 않고 넘긴다. 이벤트를 delivery id 로 한 번만 기록하고(유일 키), 맞는 워크스페이스마다 plan Run 을 만든다.
//
// Python 과 다른 것 (설계 결함 2·3·10, 결정 1):
//   - 본문의 gateway_verified 는 보지 않는다. 원문 바이트의 서명을 다시 확인한다: 같은 컨테이너의 GATEWAY_GITHUB_WEBHOOK_SECRET
//     이나, 저장소 주소가 정확히 같은 워크스페이스의 제공자 webhook 비밀 중 하나와 맞아야 한다 (Python 은 vcs_repo_url LIKE %repo%).
//   - 처리하는 payload 도 서명을 확인한 원문에서 읽는다 (본문의 payload 를 따로 바꿔 보낼 수 없다).
//   - 처리 실패 응답에 원시 예외 문자열을 싣지 않는다 (DB 의 error_message 에는 남긴다).

const webhookFailed = "웹훅 처리 중 오류가 발생했습니다."

func (s *service) githubWebhook(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		if errs[0].Type == "model_attributes_type" { // 본문이 dict[str, Any] 다
			errs[0].Type, errs[0].Msg = "dict_type", "Input should be a valid dictionary"
		}
		validationError(w, r, errs)
		return
	}
	// gateway 는 응답을 기다리지 않는다. 끊겨도 기록한 이벤트를 끝까지 처리한다
	ctx := context.WithoutCancel(r.Context())
	event, delivery, signature := hookStr(obj["event_type"]), hookStr(obj["delivery_id"]), hookStr(obj["signature"])
	if delivery == "" {
		delivery = randomHex(32)
	}
	var raw []byte
	if b64 := hookStr(obj["raw_body_b64"]); b64 != "" {
		raw, _ = base64.StdEncoding.DecodeString(b64)
	}
	var payload map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if len(raw) == 0 || dec.Decode(&payload) != nil || !s.webhookSigned(ctx, payload, signature, raw) {
		s.log.Warn(fmt.Sprintf("웹훅 서명 검증 실패: delivery_id=%s, event=%s", delivery, event))
		httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "rejected", "reason", "signature_verification_failed"))
		return
	}
	eventID := "whe_" + randomHex(12)
	_, err := s.db.ExecContext(ctx, "INSERT INTO webhook_events (id, delivery_id, event_type, status, payload, retry_count, max_retries, created_at)"+
		" VALUES (?, ?, ?, 'processing', ?, 0, 3, ?)", eventID, delivery, event, raw, utcnow())
	if mysql.Duplicate(err) { // 같은 delivery 를 이미 받았다 (GitHub 재전송·gateway 중복)
		s.log.Info(fmt.Sprintf("중복 웹훅 이벤트 무시: delivery_id=%s", delivery))
		httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "duplicate", "delivery_id", delivery))
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	finish := func(result any) error {
		_, err := s.db.ExecContext(ctx, "UPDATE webhook_events SET status = 'completed', result = ?, processed_at = ? WHERE id = ?",
			pyjson.Dumps(result), utcnow(), eventID)
		return err
	}
	var runs []any
	switch event {
	case "push":
		runs, err = s.webhookPush(ctx, payload)
	case "pull_request":
		runs, err = s.webhookPullRequest(ctx, payload)
	default:
		if err = finish(pyjson.KV("status", "ignored", "reason", "unsupported_event")); err == nil {
			httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "ignored", "event", event))
			return
		}
	}
	if err == nil {
		err = finish(pyjson.KV("created_runs", runs))
	}
	if err != nil {
		s.log.Error(fmt.Sprintf("웹훅 이벤트 처리 실패: id=%s, error=%s", eventID, err))
		msg := err.Error()
		if len(msg) > 1000 {
			msg = msg[:1000]
		}
		if _, uerr := s.db.ExecContext(ctx, "UPDATE webhook_events SET status = 'failed', error_message = ?, retry_count = retry_count + 1,"+
			" processed_at = ? WHERE id = ?", msg, utcnow(), eventID); uerr != nil {
			s.log.Error(fmt.Sprintf("웹훅 이벤트 실패 기록 실패: id=%s, error=%s", eventID, uerr))
		}
		httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "failed", "event", event, "delivery_id", delivery, "error", webhookFailed))
		return
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("status", "processed", "event", event, "delivery_id", delivery, "created_runs", runs))
}

// webhookSigned 는 원문 서명이 전역 webhook 비밀이나, 저장소가 정확히 같은 워크스페이스의 제공자 webhook 비밀과 맞는지다.
func (s *service) webhookSigned(ctx context.Context, payload map[string]any, signature string, raw []byte) bool {
	if signature == "" {
		return false
	}
	if s.webhookSecret != "" && signedWith(s.webhookSecret, raw, signature) {
		return true
	}
	repo := strings.ToLower(hookStr(dig(payload, "repository", "full_name")))
	if repo == "" {
		return false
	}
	key, err := s.cryptoKey()
	if err != nil {
		return false
	}
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT w.vcs_repo_url, p.webhook_secret FROM workspaces w JOIN vcs_providers p ON p.id = w.vcs_provider_id"+
		" WHERE w.deleted_at IS NULL AND p.webhook_secret IS NOT NULL")
	if err != nil {
		s.log.Error(fmt.Sprintf("웹훅 서명 검증용 제공자 조회 실패: %s", err))
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var repoURL sql.NullString
		var enc string
		if rows.Scan(&repoURL, &enc) != nil || strings.ToLower(normalizeRepoURL(repoURL.String)) != repo {
			continue
		}
		if secret, err := key.Decrypt(enc); err == nil && signedWith(string(secret), raw, signature) {
			return true
		}
	}
	return false
}

func signedWith(secret string, raw []byte, signature string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	return hmac.Equal([]byte("sha256="+hex.EncodeToString(mac.Sum(nil))), []byte(signature))
}

// hookStr 는 payload 의 문자열 값이다 (없거나 문자열이 아니면 빈 값).
func hookStr(v any) string {
	s, _ := v.(string)
	return s
}

func dig(v any, keys ...string) any {
	for _, k := range keys {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

// normalizeRepoURL 은 https://github.com/org/repo(.git)(/) 를 org/repo 로 줄인다 (그 밖의 주소는 그대로).
func normalizeRepoURL(u string) string {
	u = strings.TrimSuffix(strings.TrimRight(u, "/"), ".git")
	for _, p := range []string{"https://github.com/", "http://github.com/"} {
		if len(u) >= len(p) && strings.EqualFold(u[:len(p)], p) {
			return u[len(p):]
		}
	}
	return u
}

type hookWorkspace struct {
	id, name, dir, provider         string
	org, project                    sql.NullString
	trigger, prTrigger, fileTrigger bool
	patterns                        []string
}

// webhookWorkspaces 는 저장소(대소문자 무시)와 브랜치(비었으면 모든 브랜치)가 맞고 트리거가 켜진 VCS 워크스페이스다.
func (s *service) webhookWorkspaces(ctx context.Context, repo, branch string) ([]hookWorkspace, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id, name, organization_id, project_id, working_directory, vcs_provider_id, vcs_repo_url, vcs_branch,"+
		" trigger_enabled, pr_trigger_enabled, file_trigger_enabled, file_trigger_patterns FROM workspaces"+
		" WHERE deleted_at IS NULL AND vcs_provider_id IS NOT NULL AND trigger_enabled = 1 ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []hookWorkspace
	for rows.Next() {
		var ws hookWorkspace
		var dir, repoURL, wsBranch sql.NullString
		var prTrigger, fileTrigger sql.NullBool
		var patterns []byte
		if err := rows.Scan(&ws.id, &ws.name, &ws.org, &ws.project, &dir, &ws.provider, &repoURL, &wsBranch, &ws.trigger, &prTrigger,
			&fileTrigger, &patterns); err != nil {
			return nil, err
		}
		if strings.ToLower(normalizeRepoURL(repoURL.String)) != strings.ToLower(repo) {
			continue
		}
		if b := strings.TrimSpace(wsBranch.String); b != "" && b != branch {
			continue
		}
		ws.dir, ws.prTrigger, ws.fileTrigger, ws.patterns = dir.String, prTrigger.Bool, fileTrigger.Bool, jsonStrings(patterns)
		out = append(out, ws)
	}
	return out, rows.Err()
}

func (s *service) webhookPush(ctx context.Context, payload map[string]any) ([]any, error) {
	branch := strings.TrimPrefix(hookStr(payload["ref"]), "refs/heads/")
	repo, sha := hookStr(dig(payload, "repository", "full_name")), hookStr(payload["after"])
	head, _ := payload["head_commit"].(map[string]any)
	author := dig(head, "author")
	commitAuthor := or(hookStr(dig(author, "username")), hookStr(dig(author, "name")))
	sender := or(hookStr(dig(payload, "sender", "login")), commitAuthor)
	var files []string
	seen := map[string]bool{}
	commits, _ := payload["commits"].([]any)
	for _, c := range commits {
		for _, key := range []string{"added", "modified", "removed"} {
			list, _ := dig(c, key).([]any)
			for _, f := range list {
				if name := hookStr(f); !seen[name] {
					files, seen[name] = append(files, name), true
				}
			}
		}
	}
	s.log.Info(fmt.Sprintf("Push 이벤트 처리 시작: repo=%s, branch=%s, files=%d", repo, branch, len(files)))
	workspaces, err := s.webhookWorkspaces(ctx, repo, branch)
	if err != nil {
		return nil, err
	}
	createdBy := or(commitAuthor, "webhook")
	var meta any
	if sha != "" {
		meta = pyjson.KV("commit_sha", sha, "commit_message", hookStr(head["message"]), "commit_email", hookStr(dig(author, "email")),
			"commit_date", hookStr(head["timestamp"]), "sender_username", or(sender, createdBy))
	}
	runs := []any{}
	for _, ws := range workspaces {
		if !shouldTriggerForFiles(files, true, ws.fileTrigger, ws.patterns, ws.dir) {
			continue
		}
		if id, err := s.webhookRun(ctx, ws, createdBy, meta, false); err != nil {
			s.log.Error(fmt.Sprintf("Run 생성 실패, 다음 워크스페이스 계속 처리: workspace=%s, error=%s", ws.id, err))
		} else {
			runs = append(runs, pyjson.KV("run_id", id, "workspace_id", ws.id, "workspace_name", ws.name))
		}
	}
	return runs, nil
}

func (s *service) webhookPullRequest(ctx context.Context, payload map[string]any) ([]any, error) {
	base, repo := hookStr(dig(payload, "pull_request", "base", "ref")), hookStr(dig(payload, "repository", "full_name"))
	head := hookStr(dig(payload, "pull_request", "head", "sha"))
	sender := "webhook" // sender.login 이 없을 때만 (빈 값이면 빈 값)
	if sm, ok := payload["sender"].(map[string]any); ok {
		if login, ok := sm["login"]; ok {
			sender = hookStr(login)
		}
	}
	number, _ := payload["number"].(json.Number)
	s.log.Info(fmt.Sprintf("PR 이벤트 처리 시작: repo=%s, target_branch=%s, pr=#%s", repo, base, number))
	workspaces, err := s.webhookWorkspaces(ctx, repo, base)
	if err != nil {
		return nil, err
	}
	var files []string
	known := false
	if slicesAnyWS(workspaces, func(ws hookWorkspace) bool { return ws.fileTrigger }) {
		// 파일 패턴을 보는 워크스페이스가 있을 때만 PR 의 바뀐 파일을 GitHub 에 묻는다 (비어 있지 않은 첫 제공자로)
		for _, ws := range workspaces {
			if ws.provider != "" {
				files, known = s.pullRequestFiles(ctx, ws.provider, repo, number.String())
				break
			}
		}
	}
	var meta any
	if head != "" {
		meta = pyjson.KV("commit_sha", head, "commit_message", "", "commit_email", "", "commit_date", "", "sender_username", sender)
	}
	runs := []any{}
	for _, ws := range workspaces {
		// PR 은 PR 트리거와 파일 패턴을 둘 다 켠 워크스페이스만
		if !ws.prTrigger || !ws.fileTrigger || !shouldTriggerForFiles(files, known, ws.fileTrigger, ws.patterns, ws.dir) {
			continue
		}
		if id, err := s.webhookRun(ctx, ws, sender, meta, true); err != nil {
			s.log.Error(fmt.Sprintf("PR Run 생성 실패, 다음 워크스페이스 계속 처리: workspace=%s, error=%s", ws.id, err))
		} else {
			runs = append(runs, pyjson.KV("run_id", id, "workspace_id", ws.id, "workspace_name", ws.name))
		}
	}
	return runs, nil
}

// pullRequestFiles 는 PR 이 바꾼 파일이다 (설치 토큰, 한 쪽 100개씩 300개 남짓까지). 알 수 없으면 known=false (거르지 않는다).
func (s *service) pullRequestFiles(ctx context.Context, providerID, repo, number string) (files []string, known bool) {
	p, err := scanProvider(s.db.QueryRowContext(ctx, "SELECT "+providerColumns+" FROM vcs_providers WHERE id = ?", providerID))
	if err != nil || !p.installation.Valid {
		return nil, false
	}
	appJWT, err := s.appJWT(p)
	var token string
	if err == nil {
		token, err = s.installationToken(ctx, appJWT, p.installation.Int64)
	}
	for page := 1; err == nil && len(files) < 300; page++ {
		var batch []struct {
			Filename *string `json:"filename"`
		}
		q := url.Values{"per_page": {"100"}, "page": {fmt.Sprint(page)}}
		if err = s.github(ctx, githubTimeout, http.MethodGet, "/repos/"+repo+"/pulls/"+number+"/files?"+q.Encode(), "token "+token, &batch); err != nil {
			break
		}
		for _, f := range batch {
			if f.Filename != nil {
				files = append(files, *f.Filename)
			}
		}
		if len(batch) < 100 {
			return files, true
		}
	}
	if err != nil {
		s.log.Warn(fmt.Sprintf("PR 변경 파일 조회 실패 (필터 없이 진행): repo=%s, pr=#%s, error=%s", repo, number, err))
		return nil, false
	}
	return files, true
}

// webhookRun 은 webhook 이 만드는 plan Run 이다. 큐에 못 넣으면 failed 로 남긴다 (Run 은 응답에 그대로 들어간다).
func (s *service) webhookRun(ctx context.Context, ws hookWorkspace, createdBy string, meta any, speculative bool) (string, error) {
	id := "run_" + randomHex(12)
	var vcs any
	if meta != nil {
		vcs = pyjson.Dumps(meta)
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO runs (id, workspace_id, operation, status, triggered_by, user_id, organization_id, project_id,"+
		" auto_apply, vcs_metadata, priority, queue_position, created_by, created_at, is_speculative, plan_ai_summary_status, policy_status)"+
		" VALUES (?, ?, 'plan', 'queued', 'webhook', ?, ?, ?, 'false', ?, 0, 0, ?, ?, ?, 'none', 'none')",
		id, ws.id, createdBy, ws.org, ws.project, vcs, createdBy, utcnow(), speculative)
	if err != nil {
		return "", err
	}
	position, err := s.enqueueRun(ctx, id, execution.RunMeta{WorkspaceID: ws.id, Operation: "plan", OrganizationID: ws.org.String,
		ProjectID: ws.project.String, UserID: createdBy}, 0)
	if err != nil {
		s.log.Error(fmt.Sprintf("Run 큐 등록 실패: run=%s, error=%s", id, err))
		_, err = s.db.ExecContext(ctx, "UPDATE runs SET status = 'failed', error_message = ? WHERE id = ? AND status = 'queued'",
			"큐 등록 실패: "+err.Error(), id)
		return id, err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE runs SET queue_position = ? WHERE id = ?", position, id)
	return id, err
}

// ── 파일 필터 (Python webhook_service 의 _should_trigger_for_files) ──

func shouldTriggerForFiles(files []string, known, fileTrigger bool, patterns []string, dir string) bool {
	if !known { // 바뀐 파일을 모르면 거르지 않는다
		return true
	}
	base := normalizeBasePath(dir)
	if base != "" && !slicesAny(files, func(f string) bool { return underDir(f, base) }) {
		return false
	}
	if !fileTrigger {
		return true
	}
	if len(patterns) == 0 {
		return false
	}
	var expanded []string
	for _, p := range patterns {
		p = strings.Trim(p, "/")
		if strings.ContainsAny(p, "*?[") {
			expanded = append(expanded, p)
		} else {
			expanded = append(expanded, p, p+"/**")
		}
	}
	for _, f := range files {
		if base != "" && !underDir(f, base) {
			continue
		}
		for _, p := range expanded {
			if matchGlob(f, p) {
				return true
			}
		}
	}
	return false
}

func normalizeBasePath(dir string) string {
	wd := strings.Trim(strings.TrimSpace(dir), "/")
	if wd == "." {
		return ""
	}
	return wd
}

func underDir(f, dir string) bool { return f == dir || strings.HasPrefix(f, dir+"/") }

func slicesAnyWS(list []hookWorkspace, f func(hookWorkspace) bool) bool {
	for _, v := range list {
		if f(v) {
			return true
		}
	}
	return false
}

func slicesAny(list []string, f func(string) bool) bool {
	for _, v := range list {
		if f(v) {
			return true
		}
	}
	return false
}

// matchGlob 은 ** 가 있으면 그 앞 디렉터리 아래 전부, 없으면 Python fnmatch (* 가 / 도 넘는다).
func matchGlob(f, pattern string) bool {
	if i := strings.Index(pattern, "**"); i >= 0 {
		prefix := strings.TrimRight(pattern[:i], "/")
		return prefix == "" || underDir(f, prefix)
	}
	re, err := regexp.Compile(`(?s)\A` + fnmatchRegexp(pattern) + `\z`)
	return err == nil && re.MatchString(f)
}

// fnmatchRegexp 는 Python fnmatch.translate 다 (*·?·[...]·[!...], 닫히지 않은 [ 는 글자).
// shortcut: Python 3.12 가 지우는 거꾸로 된 범위([z-a])는 정규식 오류로 맞지 않음이 된다 — 그런 패턴이 쓰이면 범위 정리를 옮긴다.
func fnmatchRegexp(pat string) string {
	var b strings.Builder
	rs := []rune(pat)
	for i := 0; i < len(rs); {
		c := rs[i]
		i++
		switch c {
		case '*':
			b.WriteString(".*")
			for i < len(rs) && rs[i] == '*' {
				i++
			}
		case '?':
			b.WriteString(".")
		case '[':
			j := i
			if j < len(rs) && rs[j] == '!' {
				j++
			}
			if j < len(rs) && rs[j] == ']' {
				j++
			}
			for j < len(rs) && rs[j] != ']' {
				j++
			}
			if j >= len(rs) {
				b.WriteString(`\[`)
				continue
			}
			stuff := strings.ReplaceAll(string(rs[i:j]), `\`, `\\`)
			i = j + 1
			switch {
			case strings.HasPrefix(stuff, "!"):
				stuff = "^" + stuff[1:]
			case strings.HasPrefix(stuff, "^"):
				stuff = `\` + stuff
			}
			b.WriteString("[" + stuff + "]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}
