package workspace

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"osi/internal/fernet"
	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// GitHub App manifest 흐름 (Python services/github_manifest.py): prepare 가 state 를 Redis 에 두고 GitHub 의 앱 생성 페이지로 보내면,
// GitHub 이 준 일회용 code 를 콜백이 App 자격 증명(PEM 포함)으로 바꿔 VCS 제공자로 저장한다.
//
// 콜백은 Python 과 다르다 (설계 결함 6). Python 은 state 를 먼저 지우고(GETDEL) 교환·저장해, 저장이 실패하면 한 번뿐인 PEM 을 잃고
// 같은 콜백이 다시 오면(새로 고침·이중 호출) 실패했다. Go 는
//  1. 같은 state 는 한 번에 한 요청만 처리한다 (처리 표시 SET NX, 1분). 다른 요청은 결과를 기다린다.
//  2. 교환 결과를 암호화해 Redis 에 먼저 남긴다 (1시간). 저장이 실패해도 다시 보내면 교환 없이 저장만 다시 한다.
//  3. 저장은 App id 이름 잠금 아래에서 하고 그 App 의 행이 이미 있으면 그 행을 쓴다. 이름이 겹치면 App id 를 붙인다.
//  4. 결과(제공자 id, 하루)를 남긴 뒤에 state 를 지운다. 같은 콜백은 같은 결과를 받는다.
// 교환 응답을 받은 뒤 Redis 에 남기기 전에 프로세스가 죽는 틈만 남는다 (App 은 GitHub 에 남으니 새 키를 만들어 직접 등록한다).

const (
	manifestState   = "github_manifest_state:" // Python 과 같은 키: 섞여 도는 동안 한쪽의 prepare 를 다른 쪽 콜백이 읽는다
	manifestClaim   = "github_manifest_claim:"
	manifestCreds   = "github_manifest_creds:"
	manifestResult  = "github_manifest_result:"
	manifestTimeout = 15 * time.Second // GitHubManifestService.TIMEOUT
	manifestDone    = "GitHub App이 성공적으로 생성되고 등록되었습니다."
)

func (s *service) prepareManifest(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	fields := []field{{name: "organization", kind: httpapi.String, min: 1, max: 255},
		{name: "account_type", kind: httpapi.Enum, nullable: true, values: []string{"Organization", "User"}},
		{name: "callback_url", kind: httpapi.String}}
	var missing []httpapi.ValidationError
	for _, name := range []string{"organization", "callback_url"} {
		if _, ok := obj[name]; !ok {
			missing = append(missing, httpapi.ValidationError{Type: "missing", Loc: []any{"body", name}, Msg: "Field required"})
		}
	}
	v, ferrs := readFields(obj, fields, false)
	if errs := mergeInOrder(missing, ferrs, fields); errs != nil {
		validationError(w, r, errs)
		return
	}
	ctx, org, callback := r.Context(), v["organization"].(string), v["callback_url"].(string)
	home, err := homepage(callback)
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	b := make([]byte, 32)
	rand.Read(b)
	state := base64.RawURLEncoding.EncodeToString(b) // secrets.token_urlsafe(32)
	short := org
	if runes := []rune(org); len(runes) > 20 {
		short = string(runes[:20])
	}
	manifest := pyjson.Dumps(pyjson.KV("name", "osi-platform-"+short, "url", home,
		"hook_attributes", pyjson.KV("url", home+"/api/v1/webhooks/github", "active", false), "redirect_url", callback,
		"callback_urls", []string{callback}, "public", false,
		"default_permissions", pyjson.KV("contents", "read", "metadata", "read", "pull_requests", "write", "statuses", "write"),
		"default_events", []string{"push", "pull_request"}))
	record := pyjson.Dumps(pyjson.KV("organization", org, "created_at", naiveISO(time.Now().UTC())))
	if err := s.redis.Set(ctx, manifestState+state, record, 10*time.Minute).Err(); err != nil {
		internalError(w, r, s.log, err)
		return
	}
	redirect := "https://github.com/organizations/" + org + "/settings/apps/new?state=" + state
	if kind, _ := v["account_type"].(string); kind == "User" || kind == "" && s.githubUser(ctx, org) {
		redirect = "https://github.com/settings/apps/new?state=" + state
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("manifest", manifest, "redirect_url", redirect, "state", state))
}

// githubUser 는 GitHub 계정이 개인인지다 (앱 생성 페이지 주소가 다르다). 확인하지 못하면 조직으로 본다.
func (s *service) githubUser(ctx context.Context, name string) bool {
	var u struct {
		Type any `json:"type"`
	}
	if err := s.github(ctx, manifestTimeout, http.MethodGet, "/users/"+name, "", &u); err != nil {
		s.log.Warn(fmt.Sprintf("GitHub 계정 종류 확인 실패, 조직으로 본다: %s (%s)", name, err))
		return false
	}
	return u.Type == "User"
}

// homepage 는 콜백 주소의 scheme://netloc 이다 (Python urlsplit 처럼: scheme 은 소문자, netloc 은 // 뒤 /?# 앞까지).
func homepage(raw string) (string, error) {
	scheme, rest := "", raw
	if i := strings.IndexByte(raw, ':'); i > 0 && isScheme(raw[:i]) {
		scheme, rest = strings.ToLower(raw[:i]), raw[i+1:]
	}
	netloc := ""
	if strings.HasPrefix(rest, "//") {
		netloc = rest[2:]
		if i := strings.IndexAny(netloc, "/?#"); i >= 0 {
			netloc = netloc[:i]
		}
		if strings.Contains(netloc, "[") != strings.Contains(netloc, "]") {
			return "", errors.New("Invalid IPv6 URL")
		}
	}
	return scheme + "://" + netloc, nil
}

func isScheme(s string) bool {
	if c := s[0]; !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z') {
		return false
	}
	for _, c := range s {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '+' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func (s *service) manifestCallback(w http.ResponseWriter, r *http.Request) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	v, errs := httpapi.Validate(obj, []any{"body"}, httpapi.Spec{Name: "code", Kind: httpapi.String, Required: true},
		httpapi.Spec{Name: "state", Kind: httpapi.String, Required: true})
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	reply := func(ok bool, id any, msg string) {
		httpapi.JSON(w, http.StatusOK, pyjson.KV("success", ok, "provider_id", id, "message", msg))
	}
	// 교환한 뒤에는 클라이언트가 끊어도 끝까지 한다 (교환한 code 는 다시 못 쓴다)
	ctx, code, state := context.WithoutCancel(r.Context()), v["code"].(string), v["state"].(string)
	result := func() (string, bool, error) {
		id, err := s.redis.Get(ctx, manifestResult+state).Result()
		if errors.Is(err, redis.Nil) {
			return "", false, nil
		}
		return id, err == nil, err
	}
	if id, ok, err := result(); err != nil || ok {
		if err != nil {
			internalError(w, r, s.log, err)
		} else {
			reply(true, id, manifestDone)
		}
		return
	}
	claimed, err := s.redis.SetNX(ctx, manifestClaim+state, "1", time.Minute).Result()
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if !claimed {
		// 같은 콜백을 다른 요청이 처리하고 있다: 끝날 때까지 (최대 20초) 기다려 그 결과를 준다
		for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(250 * time.Millisecond):
			}
			if id, ok, _ := result(); ok {
				reply(true, id, manifestDone)
				return
			}
			if n, err := s.redis.Exists(ctx, manifestClaim+state).Result(); err == nil && n == 0 {
				break
			}
		}
		reply(false, nil, "같은 요청을 처리하고 있습니다. 잠시 뒤 다시 시도해 주세요.")
		return
	}
	defer s.redis.Del(ctx, manifestClaim+state)
	if id, ok, err := result(); err != nil || ok { // 기다리던 요청이 끝내고 표시를 지운 사이에 잡았다
		if err != nil {
			internalError(w, r, s.log, err)
		} else {
			reply(true, id, manifestDone)
		}
		return
	}
	key, err := s.cryptoKey()
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	var creds []byte
	switch enc, err := s.redis.Get(ctx, manifestCreds+state).Result(); {
	case err == nil: // 저장이 실패했던 콜백을 다시 받았다: 교환하지 않는다
		if creds, err = key.Decrypt(enc); err != nil {
			internalError(w, r, s.log, err)
			return
		}
	case !errors.Is(err, redis.Nil):
		internalError(w, r, s.log, err)
		return
	default:
		if n, err := s.redis.Exists(ctx, manifestState+state).Result(); err != nil || n == 0 {
			if err != nil {
				internalError(w, r, s.log, err)
			} else {
				reply(false, nil, "유효하지 않거나 만료된 state입니다.")
			}
			return
		}
		var raw json.RawMessage
		if err := s.github(ctx, manifestTimeout, http.MethodPost, "/app-manifests/"+code+"/conversions", "", &raw); err != nil {
			var ge *githubError
			if errors.As(err, &ge) && ge.status != 0 {
				s.log.Error(fmt.Sprintf("GitHub manifest code 교환 실패: %d", ge.status))
				reply(false, nil, fmt.Sprintf("GitHub API 오류: %d", ge.status))
			} else {
				s.log.Error(fmt.Sprintf("GitHub manifest code 교환 중 예외: %s", err))
				reply(false, nil, "GitHub API에 접근할 수 없습니다.")
			}
			return
		}
		creds = raw
		if enc, err := key.Encrypt(creds); err != nil {
			s.log.Error(fmt.Sprintf("manifest 교환 결과 암호화 실패: %s", err))
		} else if err := s.redis.Set(ctx, manifestCreds+state, enc, time.Hour).Err(); err != nil {
			s.log.Error(fmt.Sprintf("manifest 교환 결과를 Redis 에 남기지 못했다 (저장이 실패하면 PEM 을 잃는다): %s", err))
		}
	}
	id, err := s.saveManifestProvider(ctx, creds, key, callerFrom(r).actor())
	if err != nil {
		s.log.Error(fmt.Sprintf("VCS Provider 생성 실패: %s", err))
		reply(false, nil, "VCS Provider 생성에 실패했습니다.")
		return
	}
	if err := s.redis.Set(ctx, manifestResult+state, id, 24*time.Hour).Err(); err != nil {
		s.log.Error(fmt.Sprintf("manifest 결과를 남기지 못했다: %s", err))
	}
	s.redis.Del(ctx, manifestState+state, manifestCreds+state)
	reply(true, id, manifestDone)
}

// saveManifestProvider 는 교환 결과를 VCS 제공자로 저장한다. 그 App 의 행이 이미 있으면 그 id 다.
func (s *service) saveManifestProvider(ctx context.Context, raw []byte, key fernet.Key, actor string) (string, error) {
	var c struct {
		ID            *int64  `json:"id"`
		Name          *string `json:"name"`
		PEM           *string `json:"pem"`
		WebhookSecret *string `json:"webhook_secret"`
		ClientID      *string `json:"client_id"`
		ClientSecret  *string `json:"client_secret"`
	}
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", err
	}
	if c.ID == nil || c.PEM == nil {
		return "", errors.New("교환 결과에 id·pem 이 없다")
	}
	name, appName := fmt.Sprintf("github-app-%d", *c.ID), ""
	if c.Name != nil {
		name, appName = *c.Name, *c.Name
	}
	pem, err := key.Encrypt([]byte(*c.PEM))
	if err != nil {
		return "", err
	}
	secret := func(p *string) (any, error) {
		if p == nil || *p == "" {
			return nil, nil
		}
		return key.Encrypt([]byte(*p))
	}
	hook, err := secret(c.WebhookSecret)
	if err != nil {
		return "", err
	}
	client, err := secret(c.ClientSecret)
	if err != nil {
		return "", err
	}
	var id string
	_, err = s.withNameLock(ctx, fmt.Sprintf("osi-vcs-app:%d", *c.ID), func(conn *sql.Conn) (bool, error) {
		err := conn.QueryRowContext(ctx, "SELECT id FROM vcs_providers WHERE app_id = ? ORDER BY created_at, id LIMIT 1", *c.ID).Scan(&id)
		if !errors.Is(err, sql.ErrNoRows) {
			return false, err // 이미 저장했다 (저장 뒤 결과를 남기기 전에 끊긴 콜백) 또는 오류
		}
		id = uuid4()
		now := utcnow()
		insert := func(name string) error {
			_, err := conn.ExecContext(ctx, "INSERT INTO vcs_providers (id, name, provider_type, app_id, app_name, private_key_pem, webhook_secret,"+
				" client_id, client_secret, installation_id, created_at, updated_at, created_by) VALUES (?, ?, 'github_app', ?, ?, ?, ?, ?, ?, NULL, ?, ?, ?)",
				id, name, *c.ID, appName, pem, hook, c.ClientID, client, now, now, actor)
			return err
		}
		if err = insert(name); mysql.Duplicate(err) {
			err = insert(fmt.Sprintf("%s-%d", name, *c.ID)) // 이름이 겹쳐도 PEM 을 잃지 않게
		}
		return false, err
	})
	return id, err
}
