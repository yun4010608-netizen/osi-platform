package secret

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"osi/internal/pytime"
)

// auditEvent 는 Python AuditEvent 다 (필드 순서도 같다).
type auditEvent struct {
	EventType      string         `json:"event_type"`
	UserID         string         `json:"user_id"`
	OrganizationID string         `json:"organization_id"`
	WorkspaceID    *string        `json:"workspace_id"`
	ProjectID      *string        `json:"project_id"`
	SecretName     *string        `json:"secret_name"`
	SecretID       *string        `json:"secret_id"`
	Scope          *string        `json:"scope"`
	Timestamp      string         `json:"timestamp"`
	IPAddress      *string        `json:"ip_address"`
	Metadata       map[string]any `json:"metadata"`
}

type s3Putter interface {
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
}

// auditLogger 는 시크릿 접근 기록을 S3 에 묶어서 올린다: batch 개가 쌓이거나 every 마다, 끝낼 때 남은 것.
// 조직마다 {org}/{YYYY}/{MM}/{DD}/{HH}/{uuid}.json 하나. 올리기 실패는 로그만 남긴다 (Python 과 같다).
// shortcut: 버퍼가 메모리에 있어 프로세스가 갑자기 죽으면 아직 올리지 않은 기록은 사라진다 (Python 도 같다).
type auditLogger struct {
	s3          s3Putter
	bucket, kms string
	batch       int
	every       time.Duration
	log         *slog.Logger
	now         func() time.Time
	mu          sync.Mutex
	buf         []auditEvent
	stop, done  chan struct{}
	stopOnce    sync.Once
}

func (a *auditLogger) start() {
	a.stop, a.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(a.done)
		t := time.NewTicker(a.every)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				a.flush()
			case <-a.stop:
				return
			}
		}
	}()
	a.log.Info(fmt.Sprintf("감사 로거 시작: bucket=%s, interval=%ds, batch=%d", a.bucket, int(a.every.Seconds()), a.batch))
}

// record 는 기록을 버퍼에 넣는다. 감사 로그를 켜지 않았으면(nil) 아무것도 하지 않는다.
func (a *auditLogger) record(e auditEvent) {
	if a == nil {
		return
	}
	if e.UserID == "" {
		e.UserID = "system"
	}
	e.Timestamp = pytime.IsoFormat(a.now().UTC())
	a.mu.Lock()
	a.buf = append(a.buf, e)
	full := len(a.buf) >= a.batch
	a.mu.Unlock()
	if full {
		a.flush()
	}
}

func (a *auditLogger) flush() {
	a.mu.Lock()
	events := a.buf
	a.buf = nil
	a.mu.Unlock()
	if len(events) == 0 {
		return
	}
	var orgs []string
	groups := map[string][]auditEvent{}
	for _, e := range events {
		if _, ok := groups[e.OrganizationID]; !ok {
			orgs = append(orgs, e.OrganizationID)
		}
		groups[e.OrganizationID] = append(groups[e.OrganizationID], e)
	}
	for _, org := range orgs {
		body, _ := json.Marshal(groups[org])
		now := a.now().UTC()
		key := fmt.Sprintf("%s/%d/%02d/%02d/%02d/%s.json", org, now.Year(), now.Month(), now.Day(), now.Hour(), uuid4())
		in := &s3.PutObjectInput{Bucket: &a.bucket, Key: &key, Body: bytes.NewReader(body), ContentType: aws.String("application/json")}
		if a.kms != "" {
			in.ServerSideEncryption, in.SSEKMSKeyId = types.ServerSideEncryptionAwsKms, &a.kms
		}
		if _, err := a.s3.PutObject(context.Background(), in); err != nil {
			a.log.Error(fmt.Sprintf("감사 로그 업로드 실패: org=%s: %s", org, err))
			continue
		}
		a.log.Info(fmt.Sprintf("감사 로그 업로드: org=%s, events=%d, key=%s", org, len(groups[org]), key))
	}
}

// Close 는 주기 올리기를 멈추고 남은 기록을 올린다.
func (a *auditLogger) Close() error {
	if a == nil {
		return nil
	}
	a.stopOnce.Do(func() {
		close(a.stop)
		<-a.done
		a.flush()
		a.log.Info("감사 로거 종료")
	})
	return nil
}
