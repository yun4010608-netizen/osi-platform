package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"osi/internal/fernet"
	"osi/internal/httpapi"
	"osi/internal/mysql"
	"osi/internal/pyjson"
)

// VCS 제공자(GitHub App) 관리 (Python routes/vcs_provider.py, services/vcs_provider.py·github_app.py), 실행 엔진의 clone 정보
// (routes/internal.py /internal/workspaces/{id}/vcs-clone-info). 비밀 칸(private_key_pem·webhook_secret·client_secret)은
// WS_ENCRYPTION_KEY 의 Fernet 암호문으로 둔다. manifest 흐름은 manifest.go, webhook 은 8d-3.

func (s *service) vcsRoutes(mux *http.ServeMux) {
	p := "/api/v1/admin/vcs-providers"
	mux.HandleFunc("GET "+p, s.listVCSProviders)
	mux.HandleFunc("POST "+p, s.createVCSProvider)
	mux.HandleFunc("GET "+p+"/{provider_id}", s.getVCSProvider)
	mux.HandleFunc("PUT "+p+"/{provider_id}", s.updateVCSProvider)
	mux.HandleFunc("DELETE "+p+"/{provider_id}", s.deleteVCSProvider)
	mux.HandleFunc("POST "+p+"/{provider_id}/test-connection", s.testVCSConnection)
	mux.HandleFunc("GET "+p+"/{provider_id}/repos", s.listVCSRepos)
	mux.HandleFunc("GET /internal/workspaces/{workspace_id}/vcs-clone-info", s.vcsCloneInfo)
	mux.HandleFunc("POST "+p+"/manifest/prepare", s.prepareManifest)
	mux.HandleFunc("POST "+p+"/manifest/callback", s.manifestCallback)
	mux.HandleFunc("POST /internal/webhooks/github", s.githubWebhook)
}

const providerNotFound = "VCS Provider를 찾을 수 없습니다."

const githubTimeout = 10 * time.Second // GitHubAppService.TIMEOUT (manifest 는 15초)

// cryptoKey 는 WS_ENCRYPTION_KEY 다. 없거나 틀리면 그 요청만 실패한다 (Python EncryptionService 처럼 쓸 때 읽는다).
func (s *service) cryptoKey() (fernet.Key, error) {
	if s.encryptionKey == "" {
		return fernet.Key{}, errors.New("WS_ENCRYPTION_KEY 환경변수가 설정되지 않았습니다.")
	}
	return fernet.ParseKey(s.encryptionKey)
}

const providerColumns = "id, name, provider_type, app_id, app_name, private_key_pem, installation_id, created_at, updated_at, created_by"

type vcsProvider struct {
	id, name, kind, appName, pem, createdBy string
	appID                                   int64
	installation                            sql.NullInt64
	created, updated                        sql.NullTime
}

func scanProvider(row interface{ Scan(...any) error }) (*vcsProvider, error) {
	var p vcsProvider
	err := row.Scan(&p.id, &p.name, &p.kind, &p.appID, &p.appName, &p.pem, &p.installation, &p.created, &p.updated, &p.createdBy)
	return &p, err
}

// json 은 VCSProviderResponse 다 (비밀 칸은 내보내지 않는다).
func (p *vcsProvider) json() any {
	return pyjson.KV("id", p.id, "name", p.name, "provider_type", p.kind, "app_id", p.appID, "app_name", p.appName,
		"installation_id", nullInt(p.installation), "created_at", nullTime(p.created), "updated_at", nullTime(p.updated), "created_by", p.createdBy)
}

func (s *service) provider(w http.ResponseWriter, r *http.Request, id string) *vcsProvider {
	p, err := scanProvider(s.db.QueryRowContext(r.Context(), "SELECT "+providerColumns+" FROM vcs_providers WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, providerNotFound)
		return nil
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return nil
	}
	return p
}

// appJWT 는 GitHub App JWT 다 (RS256, iat 60초 전, 10분, iss = App ID). 비밀키는 암호문을 풀어 쓴다.
func (s *service) appJWT(p *vcsProvider) (string, error) {
	key, err := s.cryptoKey()
	if err != nil {
		return "", err
	}
	pem, err := key.Decrypt(p.pem)
	if err != nil {
		return "", err
	}
	priv, err := jwt.ParseRSAPrivateKeyFromPEM(pem)
	if err != nil {
		return "", err
	}
	now := time.Now().Unix()
	return jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{"iat": now - 60, "exp": now + 600,
		"iss": strconv.FormatInt(p.appID, 10)}).SignedString(priv)
}

// githubError 는 GitHub API 호출 실패의 종류다 (httpx 의 HTTPStatusError·TimeoutException·ConnectError).
type githubError struct {
	status           int // HTTP 상태 (응답을 받았을 때)
	timeout, connect bool
	err              error
}

func (e *githubError) Error() string {
	if e.status != 0 {
		return fmt.Sprintf("GitHub API %d", e.status)
	}
	return e.err.Error()
}

// github 은 GitHub API 를 부른다 (auth 가 비면 인증 없이). 2xx 가 아니면 githubError.
func (s *service) github(ctx context.Context, timeout time.Duration, method, path, auth string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, s.githubURL+path, nil)
	if err != nil {
		return &githubError{err: err}
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := s.http.Do(req)
	if err != nil {
		var nerr net.Error
		var op *net.OpError
		switch {
		case errors.Is(err, context.DeadlineExceeded) || errors.As(err, &nerr) && nerr.Timeout():
			return &githubError{timeout: true, err: err}
		case errors.As(err, &op) && op.Op == "dial":
			return &githubError{connect: true, err: err}
		}
		return &githubError{err: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &githubError{status: resp.StatusCode}
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return &githubError{err: err}
	}
	if raw, ok := out.(*any); ok {
		*raw, err = pyjson.Loads(body) // 키 순서를 지킨다 (permissions 를 그대로 내보낸다)
		return err
	}
	return json.Unmarshal(body, out)
}

// listVCSProviders 는 제공자 목록이다. 설치 id 가 없는 것은 GitHub 에서 첫 설치를 찾아 채운다 (실패는 넘긴다).
func (s *service) listVCSProviders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.db.QueryContext(ctx, "SELECT "+providerColumns+" FROM vcs_providers")
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	var providers []*vcsProvider
	for rows.Next() {
		p, err := scanProvider(rows)
		if err != nil {
			rows.Close()
			internalError(w, r, s.log, err)
			return
		}
		providers = append(providers, p)
	}
	rows.Close()
	out := []any{}
	for _, p := range providers {
		if !p.installation.Valid {
			if token, err := s.appJWT(p); err == nil {
				var installs []struct {
					ID int64 `json:"id"`
				}
				if err := s.github(ctx, githubTimeout, http.MethodGet, "/app/installations", "Bearer "+token, &installs); err == nil && len(installs) > 0 {
					now := utcnow()
					// 다른 요청이 먼저 채웠으면 그대로 둔다
					if _, err := s.db.ExecContext(ctx, "UPDATE vcs_providers SET installation_id = ?, updated_at = ? WHERE id = ? AND installation_id IS NULL",
						installs[0].ID, now, p.id); err == nil {
						p.installation, p.updated = sql.NullInt64{Int64: installs[0].ID, Valid: true}, sql.NullTime{Time: now, Valid: true}
					}
				}
			}
		}
		out = append(out, p.json())
	}
	httpapi.JSON(w, http.StatusOK, out)
}

var providerSecretFields = map[string]bool{"private_key_pem": true, "webhook_secret": true, "client_secret": true}

// readProvider 는 VCSProviderCreate (create) 또는 VCSProviderUpdate 다.
func readProvider(r *http.Request, create bool) (map[string]any, []httpapi.ValidationError) {
	obj, errs := httpapi.Object(r)
	if errs != nil {
		return nil, errs
	}
	fields := []field{{name: "name", kind: httpapi.String, nullable: !create, min: 1, max: 255}}
	if create {
		fields = append(fields, field{name: "provider_type", kind: httpapi.String, def: "github_app"})
	}
	fields = append(fields, field{name: "app_id", kind: httpapi.Int, nullable: !create},
		field{name: "app_name", kind: httpapi.String, nullable: !create, min: 1, max: 255},
		field{name: "private_key_pem", kind: httpapi.String, nullable: !create},
		field{name: "webhook_secret", kind: httpapi.String, nullable: true}, field{name: "client_id", kind: httpapi.String, nullable: true},
		field{name: "client_secret", kind: httpapi.String, nullable: true}, field{name: "installation_id", kind: httpapi.Int, nullable: true})
	var missing []httpapi.ValidationError
	if create {
		for _, name := range []string{"name", "app_id", "app_name", "private_key_pem"} {
			if _, ok := obj[name]; !ok {
				missing = append(missing, httpapi.ValidationError{Type: "missing", Loc: []any{"body", name}, Msg: "Field required"})
			}
		}
	}
	v, ferrs := readFields(obj, fields, !create)
	return v, mergeInOrder(missing, ferrs, fields)
}

func (s *service) createVCSProvider(w http.ResponseWriter, r *http.Request) {
	v, errs := readProvider(r, true)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	key, err := s.cryptoKey()
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	enc := map[string]any{}
	for name := range providerSecretFields {
		if text, ok := v[name].(string); ok {
			if enc[name], err = key.Encrypt([]byte(text)); err != nil {
				internalError(w, r, s.log, err)
				return
			}
		}
	}
	id, now := uuid4(), utcnow()
	// updated_at 도 채운다 (Python 모델의 default=utcnow)
	_, err = s.db.ExecContext(r.Context(), "INSERT INTO vcs_providers (id, name, provider_type, app_id, app_name, private_key_pem, webhook_secret,"+
		" client_id, client_secret, installation_id, created_at, updated_at, created_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)", id, v["name"],
		v["provider_type"], v["app_id"], v["app_name"], enc["private_key_pem"], enc["webhook_secret"], v["client_id"], enc["client_secret"],
		v["installation_id"], now, now, callerFrom(r).actor())
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, "이미 사용 중인 이름입니다.")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if p := s.provider(w, r, id); p != nil {
		httpapi.JSON(w, http.StatusCreated, p.json())
	}
}

func (s *service) getVCSProvider(w http.ResponseWriter, r *http.Request) {
	if p := s.provider(w, r, r.PathValue("provider_id")); p != nil {
		httpapi.JSON(w, http.StatusOK, p.json())
	}
}

// updateVCSProvider 는 본문에 있고 null 이 아닌 필드만 바꾼다 (비밀 칸은 다시 암호화).
func (s *service) updateVCSProvider(w http.ResponseWriter, r *http.Request) {
	v, errs := readProvider(r, false)
	if errs != nil {
		validationError(w, r, errs)
		return
	}
	id := r.PathValue("provider_id")
	if s.provider(w, r, id) == nil {
		return
	}
	key, err := s.cryptoKey()
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	sets, args := []string{}, []any{}
	for _, name := range []string{"name", "app_id", "app_name", "private_key_pem", "webhook_secret", "client_id", "client_secret", "installation_id"} {
		val, ok := v[name]
		if !ok || val == nil {
			continue
		}
		if providerSecretFields[name] {
			if val, err = key.Encrypt([]byte(val.(string))); err != nil {
				internalError(w, r, s.log, err)
				return
			}
		}
		sets, args = append(sets, name+" = ?"), append(args, val)
	}
	sets, args = append(sets, "updated_at = ?"), append(args, utcnow(), id)
	_, err = s.db.ExecContext(r.Context(), "UPDATE vcs_providers SET "+strings.Join(sets, ", ")+" WHERE id = ?", args...)
	if mysql.Duplicate(err) {
		httpError(w, r, http.StatusConflict, "이미 사용 중인 이름입니다.")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	if p := s.provider(w, r, id); p != nil {
		httpapi.JSON(w, http.StatusOK, p.json())
	}
}

func (s *service) deleteVCSProvider(w http.ResponseWriter, r *http.Request) {
	s.deleteOr404(w, r, providerNotFound, "DELETE FROM vcs_providers WHERE id = ?", r.PathValue("provider_id"))
}

// testVCSConnection 은 GitHub App 인증(GET /app)과, 설치 id 가 있으면 설치 토큰 발급을 시험한다. 늘 200 이고 실패는 문구로.
func (s *service) testVCSConnection(w http.ResponseWriter, r *http.Request) {
	p := s.provider(w, r, r.PathValue("provider_id"))
	if p == nil {
		return
	}
	ctx := r.Context()
	reply := func(ok bool, msg string, appName, perms, verified any) {
		httpapi.JSON(w, http.StatusOK, pyjson.KV("success", ok, "message", msg, "app_name", appName, "permissions", perms,
			"installation_verified", verified))
	}
	token, err := s.appJWT(p)
	if err != nil {
		reply(false, "Private Key PEM 형식이 올바르지 않습니다.", nil, nil, nil)
		return
	}
	var info any
	if err := s.github(ctx, githubTimeout, http.MethodGet, "/app", "Bearer "+token, &info); err != nil {
		var ge *githubError
		errors.As(err, &ge)
		switch {
		case ge.status == http.StatusUnauthorized:
			reply(false, "GitHub App 인증 실패: 잘못된 App ID 또는 Private Key입니다.", nil, nil, nil)
		case ge.status != 0:
			reply(false, fmt.Sprintf("GitHub API 오류: %d", ge.status), nil, nil, nil)
		case ge.timeout:
			reply(false, "연결 시간이 초과되었습니다 (10초).", nil, nil, nil)
		default:
			reply(false, "GitHub API에 접근할 수 없습니다.", nil, nil, nil)
		}
		return
	}
	appName, perms := any(""), any(pyjson.KV())
	if obj, ok := info.(pyjson.Object); ok {
		for _, f := range obj {
			switch f.Key {
			case "name":
				appName = f.Value
			case "permissions":
				perms = f.Value
			}
		}
	}
	if !p.installation.Valid {
		reply(true, "GitHub App 인증 성공", appName, perms, false)
		return
	}
	var tok any
	if err := s.github(ctx, githubTimeout, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", p.installation.Int64), "Bearer "+token, &tok); err != nil {
		var ge *githubError
		errors.As(err, &ge)
		switch {
		case ge.status == http.StatusNotFound:
			reply(false, "Installation을 찾을 수 없거나 접근할 수 없습니다.", nil, nil, nil)
		case ge.status != 0:
			reply(false, fmt.Sprintf("Installation 검증 실패: GitHub API 오류 %d", ge.status), nil, nil, nil)
		case ge.timeout:
			reply(false, "연결 시간이 초과되었습니다 (10초).", nil, nil, nil)
		case ge.connect:
			reply(false, "GitHub API에 접근할 수 없습니다.", nil, nil, nil)
		default:
			reply(false, "Installation 검증 중 예기치 않은 오류가 발생했습니다.", nil, nil, nil)
		}
		return
	}
	reply(true, "GitHub App 인증 및 Installation 검증 성공", appName, perms, true)
}

// installationToken 은 설치 토큰이다.
func (s *service) installationToken(ctx context.Context, appJWT string, installation int64) (string, error) {
	var out struct {
		Token string `json:"token"`
	}
	err := s.github(ctx, githubTimeout, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", installation), "Bearer "+appJWT, &out)
	return out.Token, err
}

// listVCSRepos 는 설치가 볼 수 있는 저장소다 (한 쪽 100개, search 는 full_name 에 들어 있는지).
func (s *service) listVCSRepos(w http.ResponseWriter, r *http.Request) {
	p := s.provider(w, r, r.PathValue("provider_id"))
	if p == nil {
		return
	}
	if !p.installation.Valid {
		httpError(w, r, http.StatusBadRequest, "GitHub App Installation이 설정되지 않았습니다.")
		return
	}
	ctx := r.Context()
	appJWT, err := s.appJWT(p)
	if err != nil {
		// Python 은 암호문·PEM 을 읽지 못하면 잡지 않은 예외로 500 이다
		internalError(w, r, s.log, err)
		return
	}
	token, err := s.installationToken(ctx, appJWT, p.installation.Int64)
	var list struct {
		Repositories []struct {
			ID            int64   `json:"id"`
			FullName      string  `json:"full_name"`
			HTMLURL       string  `json:"html_url"`
			DefaultBranch string  `json:"default_branch"`
			Private       bool    `json:"private"`
			Description   *string `json:"description"`
		} `json:"repositories"`
	}
	if err == nil {
		err = s.github(ctx, githubTimeout, http.MethodGet, "/installation/repositories?per_page=100", "token "+token, &list)
	}
	if err != nil {
		var ge *githubError
		switch {
		case errors.As(err, &ge) && ge.status != 0:
			httpError(w, r, http.StatusBadGateway, "GitHub API 인증에 실패했습니다.")
		case errors.As(err, &ge) && ge.timeout:
			httpError(w, r, http.StatusGatewayTimeout, "GitHub API 요청 시간이 초과되었습니다.")
		default:
			internalError(w, r, s.log, err)
		}
		return
	}
	term := strings.ToLower(r.URL.Query().Get("search"))
	out := []any{}
	for _, repo := range list.Repositories {
		if term != "" && !strings.Contains(strings.ToLower(repo.FullName), term) {
			continue
		}
		out = append(out, pyjson.KV("id", repo.ID, "full_name", repo.FullName, "html_url", repo.HTMLURL, "default_branch", repo.DefaultBranch,
			"private", repo.Private, "description", repo.Description))
	}
	httpapi.JSON(w, http.StatusOK, out)
}

// vcsCloneInfo 는 실행 엔진이 git clone 에 쓰는 워크스페이스 VCS 설정과 설치 토큰이다 (토큰을 못 받으면 빈 값).
func (s *service) vcsCloneInfo(w http.ResponseWriter, r *http.Request) {
	ctx, id := r.Context(), r.PathValue("workspace_id")
	var repo, branch, dir, providerID sql.NullString
	var submodules sql.NullBool
	err := s.db.QueryRowContext(ctx, "SELECT vcs_repo_url, vcs_branch, working_directory, include_submodules, vcs_provider_id FROM workspaces"+
		" WHERE id = ? AND deleted_at IS NULL", id).Scan(&repo, &branch, &dir, &submodules, &providerID)
	if errors.Is(err, sql.ErrNoRows) {
		httpError(w, r, http.StatusNotFound, "Workspace not found")
		return
	}
	if err != nil {
		internalError(w, r, s.log, err)
		return
	}
	token := ""
	if providerID.String != "" {
		p, err := scanProvider(s.db.QueryRowContext(ctx, "SELECT "+providerColumns+" FROM vcs_providers WHERE id = ?", providerID.String))
		if err == nil && p.installation.Valid && p.installation.Int64 != 0 {
			appJWT, err := s.appJWT(p)
			if err == nil {
				token, err = s.installationToken(ctx, appJWT, p.installation.Int64)
			}
			if err != nil {
				token = ""
				s.log.Error(fmt.Sprintf("VCS token 발급 실패: workspace_id=%s, error=%s", id, err))
			}
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			internalError(w, r, s.log, err)
			return
		}
	}
	httpapi.JSON(w, http.StatusOK, pyjson.KV("vcs_repo_url", repo.String, "vcs_branch", or(branch.String, "main"),
		"working_directory", dir.String, "include_submodules", submodules.Bool, "vcs_token", token))
}
