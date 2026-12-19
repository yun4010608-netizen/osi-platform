package secret

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"osi/internal/mysql"
	"osi/internal/pytime"
)

var scopeDirs = map[string]string{"organization": "organizations", "project": "projects", "workspace": "workspaces"}

// resolvePath 는 {prefix}/{organizations|projects|workspaces}/{scope_id}/secrets/{name} 이다.
func resolvePath(prefix, scope, scopeID, name string) string {
	return prefix + "/" + scopeDirs[scope] + "/" + scopeID + "/secrets/" + name
}

// Response 는 Python SecretResponse · SecretMetadata 다 (값은 넣지 않는다).
type Response struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Scope       string      `json:"scope"`
	ScopeID     string      `json:"scope_id"`
	Sensitive   bool        `json:"sensitive"`
	Description *string     `json:"description"`
	CreatedAt   pytime.Time `json:"created_at"`
	UpdatedAt   pytime.Time `json:"updated_at"`
}

type meta struct {
	Response
	path string
}

var (
	errNotFound = errors.New("시크릿을 찾을 수 없습니다.")
	errConflict = errors.New("conflict")
)

type service struct {
	db      *sql.DB
	backend backend
	prefix  string
	audit   *auditLogger // nil 이면 감사 로그 없음
	log     *slog.Logger
	now     func() time.Time
}

// metaColumns 는 백틱으로 감싼다: sensitive 는 MySQL 8 예약어다 (SQLAlchemy 도 감싸서 보낸다).
const metaColumns = "`id`, `name`, `scope`, `scope_id`, `sensitive`, `description`, `path`, `created_at`, `updated_at`"

func scanMeta(row interface{ Scan(...any) error }) (meta, error) {
	var m meta
	var desc sql.NullString
	var created, updated time.Time
	if err := row.Scan(&m.ID, &m.Name, &m.Scope, &m.ScopeID, &m.Sensitive, &desc, &m.path, &created, &updated); err != nil {
		return m, err
	}
	if desc.Valid {
		m.Description = &desc.String
	}
	m.CreatedAt, m.UpdatedAt = pytime.Time{Time: created.UTC()}, pytime.Time{Time: updated.UTC()}
	return m, nil
}

func (s service) getMeta(ctx context.Context, id string) (meta, error) {
	m, err := scanMeta(s.db.QueryRowContext(ctx, "SELECT "+metaColumns+" FROM secret_metadata WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return m, errNotFound
	}
	return m, err
}

func (s service) create(ctx context.Context, name, value, scope, scopeID string, sensitive bool, description *string) (Response, error) {
	id := uuid4()
	now := s.now().UTC().Truncate(time.Microsecond)
	path := resolvePath(s.prefix, scope, scopeID, name)
	// 메타데이터를 먼저 넣는다. 같은 범위·이름이 있으면(다른 인스턴스와 동시 생성 포함) 값을 덮어쓰기 전에 409 로 멈춘다.
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO secret_metadata ("+metaColumns+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
		id, name, scope, scopeID, sensitive, description, path, now, now)
	if mysql.Duplicate(err) {
		return Response{}, errConflict
	}
	if err != nil {
		return Response{}, err
	}
	if err := s.backend.write(ctx, path, data{Value: value, Name: name, Scope: scope, ScopeID: scopeID, Sensitive: sensitive, SecretID: id}); err != nil {
		if _, derr := s.db.ExecContext(context.WithoutCancel(ctx), "DELETE FROM secret_metadata WHERE id = ?", id); derr != nil {
			s.log.Error("시크릿 생성 되돌리기 실패: id=" + id + ": " + derr.Error())
		}
		return Response{}, err
	}
	s.log.Info(fmt.Sprintf("시크릿 생성: id=%s, name=%s, scope=%s, scope_id=%s", id, name, scope, scopeID))
	org := ""
	if scope == "organization" {
		org = scopeID
	}
	s.audit.record(auditEvent{EventType: "secret_create", OrganizationID: org, SecretName: &name, SecretID: &id, Scope: &scope})
	t := pytime.Time{Time: now}
	return Response{ID: id, Name: name, Scope: scope, ScopeID: scopeID, Sensitive: sensitive, Description: description, CreatedAt: t, UpdatedAt: t}, nil
}

func (s service) get(ctx context.Context, id string) (Response, error) {
	m, err := s.getMeta(ctx, id)
	if err != nil {
		return Response{}, err
	}
	s.audit.record(auditEvent{EventType: "secret_read", SecretName: &m.Name, SecretID: &id, Scope: &m.Scope})
	return m.Response, nil
}

func (s service) list(ctx context.Context, scope, scopeID string) ([]Response, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT "+metaColumns+" FROM secret_metadata WHERE scope = ? AND scope_id = ? ORDER BY created_at", scope, scopeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Response{}
	for rows.Next() {
		m, err := scanMeta(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m.Response)
	}
	return out, rows.Err()
}

// rotate 는 값을 바꾼다 (경로·메타데이터는 그대로, updated_at 만).
func (s service) rotate(ctx context.Context, id, value string) (Response, error) {
	m, err := s.getMeta(ctx, id)
	if err != nil {
		return Response{}, err
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	if err := s.backend.write(ctx, m.path, data{Value: value, Name: m.Name, Scope: m.Scope, ScopeID: m.ScopeID, Sensitive: m.Sensitive, SecretID: id}); err != nil {
		return Response{}, err
	}
	if _, err := s.db.ExecContext(ctx, "UPDATE secret_metadata SET updated_at = ? WHERE id = ?", now, id); err != nil {
		return Response{}, err
	}
	s.log.Info(fmt.Sprintf("시크릿 로테이션: id=%s, name=%s", id, m.Name))
	s.audit.record(auditEvent{EventType: "secret_rotate", SecretName: &m.Name, SecretID: &id, Scope: &m.Scope})
	m.UpdatedAt = pytime.Time{Time: now}
	return m.Response, nil
}

func (s service) delete(ctx context.Context, id string) error {
	m, err := s.getMeta(ctx, id)
	if err != nil {
		return err
	}
	if err := s.backend.delete(ctx, m.path); err != nil {
		return err
	}
	s.audit.record(auditEvent{EventType: "secret_delete", SecretName: &m.Name, SecretID: &id, Scope: &m.Scope})
	if _, err := s.db.ExecContext(ctx, "DELETE FROM secret_metadata WHERE id = ?", id); err != nil {
		return err
	}
	s.log.Info(fmt.Sprintf("시크릿 삭제: id=%s, name=%s", id, m.Name))
	return nil
}

// resolve 는 Run 에 넣을 시크릿 값이다. 조직 → 프로젝트 → 워크스페이스 순서로, 같은 이름은 아래 범위가 덮는다.
// id 가 빈 범위는 건너뛴다.
func (s service) resolve(ctx context.Context, workspaceID, projectID, organizationID string) (orderedStrings, error) {
	result := orderedStrings{values: map[string]string{}}
	for _, sc := range []struct{ scope, id string }{{"organization", organizationID}, {"project", projectID}, {"workspace", workspaceID}} {
		if sc.id == "" {
			continue
		}
		prefix := strings.TrimRight(resolvePath(s.prefix, sc.scope, sc.id, ""), "/")
		keys, err := s.backend.list(ctx, prefix)
		if err != nil {
			return result, err
		}
		for _, k := range keys {
			d, err := s.backend.read(ctx, prefix+"/"+k)
			if err != nil {
				return result, err
			}
			if d == nil {
				continue
			}
			value, err := stringField(d, "value")
			if err != nil || value == nil {
				if err != nil {
					return result, err
				}
				continue
			}
			name := k
			if n, err := stringField(d, "name"); err != nil {
				return result, err
			} else if n != nil {
				name = *n
			}
			result.set(name, *value)
		}
	}
	s.log.Info(fmt.Sprintf("실행 시크릿 해석: workspace=%s, project=%s, org=%s, 총 %d개", workspaceID, projectID, organizationID, len(result.keys)))
	s.audit.record(auditEvent{EventType: "secret_resolve", OrganizationID: organizationID, WorkspaceID: &workspaceID,
		ProjectID: &projectID, Metadata: map[string]any{"resolved_count": len(result.keys)}})
	return result, nil
}

// orderedStrings 는 Python dict 처럼 처음 넣은 순서를 지키는 JSON 객체다 (덮어써도 자리는 그대로).
type orderedStrings struct {
	keys   []string
	values map[string]string
}

func (o *orderedStrings) set(k, v string) {
	if _, ok := o.values[k]; !ok {
		o.keys = append(o.keys, k)
	}
	o.values[k] = v
}

func (o orderedStrings) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		vb, _ := json.Marshal(o.values[k])
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// uuid4 는 Python str(uuid.uuid4()) 와 같은 꼴이다.
func uuid4() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
