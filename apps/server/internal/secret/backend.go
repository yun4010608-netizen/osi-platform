package secret

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
	smtypes "github.com/aws/aws-sdk-go-v2/service/secretsmanager/types"
)

// backend 는 시크릿 값 저장소다 (Python SecretBackend). read 는 없으면 nil.
type backend interface {
	read(ctx context.Context, path string) (map[string]json.RawMessage, error)
	write(ctx context.Context, path string, d data) error
	delete(ctx context.Context, path string) error
	list(ctx context.Context, prefix string) ([]string, error)
	connected(ctx context.Context) bool
}

// localBackend 는 값을 AES-256-GCM 으로 암호화해 secret_values 에 둔다 (인스턴스끼리 공유, 재시작해도 남는다).
type localBackend struct {
	db  *sql.DB
	key sealer
}

func (l localBackend) connected(context.Context) bool { return true }

func (l localBackend) read(ctx context.Context, path string) (map[string]json.RawMessage, error) {
	var raw string
	err := l.db.QueryRowContext(ctx, "SELECT data FROM secret_values WHERE path = ?", path).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	m, err := parseStored([]byte(raw))
	if err != nil {
		return nil, err
	}
	if enc, ok := m["encrypted_value"]; ok {
		var text string
		if err := json.Unmarshal(enc, &text); err != nil {
			return nil, err
		}
		plain, err := l.key.decrypt(text)
		if err != nil {
			return nil, err
		}
		delete(m, "encrypted_value")
		m["value"], _ = json.Marshal(plain)
	}
	return m, nil
}

// write 는 같은 경로가 있으면 덮어쓴다. 다른 인스턴스가 동시에 같은 경로를 만들어도 한 행이다.
func (l localBackend) write(ctx context.Context, path string, d data) error {
	encrypted, err := l.key.encrypt(d.Value)
	if err != nil {
		return err
	}
	_, err = l.db.ExecContext(ctx,
		"INSERT INTO secret_values (path, data) VALUES (?, ?) AS new ON DUPLICATE KEY UPDATE data = new.data",
		path, d.sealedJSON(encrypted))
	return err
}

func (l localBackend) delete(ctx context.Context, path string) error {
	_, err := l.db.ExecContext(ctx, "DELETE FROM secret_values WHERE path = ?", path)
	return err
}

// list 는 prefix 바로 아래의 이름만 준다 (더 깊은 경로는 뺀다). LIKE 는 SQLAlchemy startswith(autoescape) 처럼 '/' 로 이스케이프한다.
func (l localBackend) list(ctx context.Context, prefix string) ([]string, error) {
	prefix = strings.TrimRight(prefix, "/") + "/"
	escaped := strings.NewReplacer("/", "//", "%", "/%", "_", "/_").Replace(prefix)
	rows, err := l.db.QueryContext(ctx, "SELECT path FROM secret_values WHERE path LIKE ? ESCAPE '/'", escaped+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []string
	for rows.Next() {
		var full string
		if err := rows.Scan(&full); err != nil {
			return nil, err
		}
		if rest := full[len(prefix):]; !strings.Contains(rest, "/") {
			keys = append(keys, rest)
		}
	}
	return keys, rows.Err()
}

// vaultBackend 는 KV v2 다. 토큰 파일(Vault Agent 가 갱신)이 있으면 요청마다 다시 읽는다.
type vaultBackend struct {
	url, mount, staticToken, tokenFile string
	http                               *http.Client
	log                                *slog.Logger
}

func (v vaultBackend) token() string {
	if v.tokenFile != "" {
		if b, err := os.ReadFile(v.tokenFile); err == nil {
			return strings.TrimSpace(string(b))
		}
	}
	return v.staticToken
}

func (v vaultBackend) do(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(v.url, "/")+path, reader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-Vault-Token", v.token())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := v.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	return resp.StatusCode, out, err
}

func (v vaultBackend) connected(ctx context.Context) bool {
	status, _, err := v.do(ctx, http.MethodGet, "/v1/auth/token/lookup-self", nil)
	return err == nil && status == http.StatusOK
}

func (v vaultBackend) read(ctx context.Context, path string) (map[string]json.RawMessage, error) {
	status, body, err := v.do(ctx, http.MethodGet, "/v1/"+v.mount+"/data/"+path, nil)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNotFound {
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("vault 읽기 실패: %d", status)
	}
	var out struct {
		Data struct {
			Data map[string]json.RawMessage `json:"data"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out.Data.Data, nil
}

func (v vaultBackend) write(ctx context.Context, path string, d data) error {
	status, _, err := v.do(ctx, http.MethodPost, "/v1/"+v.mount+"/data/"+path, map[string]any{"data": json.RawMessage(d.plainJSON())})
	if err == nil && status >= 300 {
		err = fmt.Errorf("vault 쓰기 실패: %d", status)
	}
	return err
}

func (v vaultBackend) delete(ctx context.Context, path string) error {
	status, _, err := v.do(ctx, http.MethodDelete, "/v1/"+v.mount+"/metadata/"+path, nil)
	if err == nil && status >= 300 {
		err = fmt.Errorf("vault 삭제 실패: %d", status)
	}
	return err
}

// list 는 Vault 오류(권한 없음, 경로 없음 포함)면 빈 목록이다 (Python 과 같다).
func (v vaultBackend) list(ctx context.Context, prefix string) ([]string, error) {
	status, body, err := v.do(ctx, "LIST", "/v1/"+v.mount+"/metadata/"+prefix, nil)
	if err != nil || status != http.StatusOK {
		v.log.Warn(fmt.Sprintf("Vault list 실패 (권한 없음 또는 경로 미존재): %s", prefix))
		return []string{}, nil
	}
	var out struct {
		Data struct {
			Keys []string `json:"keys"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		v.log.Warn(fmt.Sprintf("Vault list 오류: path=%s, error=%s", prefix, err))
		return []string{}, nil
	}
	return out.Data.Keys, nil
}

// smAPI 는 *secretsmanager.Client 에서 쓰는 부분이다.
type smAPI interface {
	GetSecretValue(context.Context, *secretsmanager.GetSecretValueInput, ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error)
	CreateSecret(context.Context, *secretsmanager.CreateSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.CreateSecretOutput, error)
	UpdateSecret(context.Context, *secretsmanager.UpdateSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.UpdateSecretOutput, error)
	DeleteSecret(context.Context, *secretsmanager.DeleteSecretInput, ...func(*secretsmanager.Options)) (*secretsmanager.DeleteSecretOutput, error)
	ListSecrets(context.Context, *secretsmanager.ListSecretsInput, ...func(*secretsmanager.Options)) (*secretsmanager.ListSecretsOutput, error)
}

// awsBackend 는 AWS Secrets Manager 다. 값은 Secrets Manager 가 암호화한다.
type awsBackend struct{ api smAPI }

func (a awsBackend) connected(ctx context.Context) bool {
	_, err := a.api.ListSecrets(ctx, &secretsmanager.ListSecretsInput{MaxResults: aws.Int32(1)})
	return err == nil
}

func (a awsBackend) read(ctx context.Context, path string) (map[string]json.RawMessage, error) {
	out, err := a.api.GetSecretValue(ctx, &secretsmanager.GetSecretValueInput{SecretId: &path})
	var missing *smtypes.ResourceNotFoundException
	if errors.As(err, &missing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return parseStored([]byte(aws.ToString(out.SecretString)))
}

func (a awsBackend) write(ctx context.Context, path string, d data) error {
	body := d.plainJSON()
	_, err := a.api.CreateSecret(ctx, &secretsmanager.CreateSecretInput{Name: &path, SecretString: &body})
	var exists *smtypes.ResourceExistsException
	if errors.As(err, &exists) {
		_, err = a.api.UpdateSecret(ctx, &secretsmanager.UpdateSecretInput{SecretId: &path, SecretString: &body})
	}
	return err
}

func (a awsBackend) delete(ctx context.Context, path string) error {
	_, err := a.api.DeleteSecret(ctx, &secretsmanager.DeleteSecretInput{SecretId: &path, ForceDeleteWithoutRecovery: aws.Bool(true)})
	var missing *smtypes.ResourceNotFoundException
	if errors.As(err, &missing) {
		return nil
	}
	return err
}

// list 는 이름 필터로 찾은 시크릿에서 prefix/ 를 뗀 이름을 준다 (prefix 로 시작하지 않으면 전체 이름).
func (a awsBackend) list(ctx context.Context, prefix string) ([]string, error) {
	withSlash := strings.TrimRight(prefix, "/") + "/"
	var names []string
	p := secretsmanager.NewListSecretsPaginator(a.api, &secretsmanager.ListSecretsInput{
		Filters: []smtypes.Filter{{Key: smtypes.FilterNameStringTypeName, Values: []string{prefix}}},
	})
	for p.HasMorePages() {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, err
		}
		for _, s := range page.SecretList {
			name := aws.ToString(s.Name)
			names = append(names, strings.TrimPrefix(name, withSlash))
		}
	}
	return names, nil
}
