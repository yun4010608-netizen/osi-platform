package state

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"osi/internal/pytime"
)

// s3API 는 *s3.Client 에서 쓰는 부분이다 (테스트에서 바꾼다).
type s3API interface {
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	ListObjectVersions(context.Context, *s3.ListObjectVersionsInput, ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error)
	CopyObject(context.Context, *s3.CopyObjectInput, ...func(*s3.Options)) (*s3.CopyObjectOutput, error)
	DeleteObject(context.Context, *s3.DeleteObjectInput, ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
	DeleteObjects(context.Context, *s3.DeleteObjectsInput, ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
}

// Version 은 Python StateVersion 과 같은 필드·순서다.
type Version struct {
	ID          string      `json:"id"`
	WorkspaceID string      `json:"workspace_id"`
	RunID       *string     `json:"run_id"`
	Serial      *int64      `json:"serial"`
	Lineage     *string     `json:"lineage"`
	SizeBytes   int         `json:"size_bytes"`
	MD5Hash     string      `json:"md5_hash"`
	CreatedAt   pytime.Time `json:"created_at"`
	CreatedBy   *string     `json:"created_by"`
	S3Bucket    string      `json:"s3_bucket"`
	S3Key       string      `json:"s3_key"`
	S3VersionID string      `json:"s3_version_id"`
}

// runtimeError 는 Python RuntimeError 다. 라우트가 500 {"detail": 메시지} 로 바꾼다.
type runtimeError struct{ msg string }

func (e runtimeError) Error() string { return e.msg }

func runtimef(format string, args ...any) error { return runtimeError{fmt.Sprintf(format, args...)} }

type bucket struct {
	api         s3API
	name        string
	kmsKeyID    string
	warnBytes   int
	log         *slog.Logger
	now         func() time.Time
	deleteBatch int // S3 DeleteObjects 는 한 번에 1000개까지
}

// key 는 Python STATE_KEY_TEMPLATE 이다.
func key(org, workspace string) string {
	return "organizations/" + org + "/workspaces/" + workspace + "/state.tfstate"
}

func (b bucket) encryption() (types.ServerSideEncryption, *string) {
	if b.kmsKeyID == "" {
		return types.ServerSideEncryptionAwsKms, nil
	}
	return types.ServerSideEncryptionAwsKms, aws.String(b.kmsKeyID)
}

func md5hex(data []byte) string {
	sum := md5.Sum(data)
	return hex.EncodeToString(sum[:])
}

func (b bucket) store(ctx context.Context, workspaceID string, data []byte, runID, userID *string, org, workspace string) (Version, error) {
	if len(data) > b.warnBytes {
		b.log.Warn(fmt.Sprintf("상태 파일 크기가 %dMB를 초과합니다: workspace_id=%s, size=%d bytes",
			b.warnBytes/(1024*1024), workspaceID, len(data)))
	}
	serial, lineage, err := serialLineage(data)
	if err != nil {
		return Version{}, err
	}
	k := key(org, workspace)
	sse, kms := b.encryption()
	metadata := map[string]string{}
	if runID != nil && *runID != "" {
		metadata["run_id"] = *runID
	}
	if userID != nil && *userID != "" {
		metadata["user_id"] = *userID
	}
	in := &s3.PutObjectInput{
		Bucket: &b.name, Key: &k, Body: bytes.NewReader(data), ContentType: aws.String("application/json"),
		ServerSideEncryption: sse, SSEKMSKeyId: kms,
	}
	if len(metadata) > 0 {
		in.Metadata = metadata
	}
	out, err := b.api.PutObject(ctx, in)
	if err != nil {
		return Version{}, err
	}
	versionID := or(aws.ToString(out.VersionId), "null")
	b.log.Info(fmt.Sprintf("상태 파일 저장 완료: workspace_id=%s, version_id=%s, size=%d", workspaceID, versionID, len(data)))
	return Version{
		ID: versionID, WorkspaceID: workspaceID, RunID: runID, Serial: serial, Lineage: lineage,
		SizeBytes: len(data), MD5Hash: md5hex(data), CreatedAt: pytime.Time{Time: b.now().UTC()},
		CreatedBy: userID, S3Bucket: b.name, S3Key: k, S3VersionID: versionID,
	}, nil
}

// errNotFound 는 상태(또는 그 버전)가 없을 때다. Python 은 NoSuchKey·NoSuchVersion·404, 버전을 줬을 때의 InvalidArgument 를 404 로 바꾼다.
var errNotFound = errors.New("state not found")

func (b bucket) get(ctx context.Context, workspaceID string, versionID *string, org, workspace string) ([]byte, Version, error) {
	k := key(org, workspace)
	in := &s3.GetObjectInput{Bucket: &b.name, Key: &k}
	if versionID != nil && *versionID != "" {
		in.VersionId = versionID
	}
	out, err := b.api.GetObject(ctx, in)
	if err != nil {
		var ae smithy.APIError
		if errors.As(err, &ae) {
			code := ae.ErrorCode()
			if code == "NoSuchKey" || code == "NoSuchVersion" || code == "404" || code == "NotFound" ||
				(in.VersionId != nil && code == "InvalidArgument") {
				return nil, Version{}, errNotFound
			}
		}
		return nil, Version{}, err
	}
	defer out.Body.Close()
	body, err := io.ReadAll(out.Body)
	if err != nil {
		return nil, Version{}, err
	}
	serial, lineage, err := serialLineage(body)
	if err != nil {
		return nil, Version{}, err
	}
	actual := or(aws.ToString(out.VersionId), "null")
	created := b.now().UTC()
	if out.LastModified != nil {
		created = out.LastModified.UTC()
	}
	return body, Version{
		ID: actual, WorkspaceID: workspaceID, Serial: serial, Lineage: lineage, SizeBytes: len(body),
		MD5Hash: md5hex(body), CreatedAt: pytime.Time{Time: created}, S3Bucket: b.name, S3Key: k, S3VersionID: actual,
	}, nil
}

// listVersions 는 그 키의 버전을 S3 가 준 순서(최신부터)로 준다. 조회에 실패하면 빈 목록이다.
func (b bucket) listVersions(ctx context.Context, workspaceID, org, workspace string) []Version {
	k := key(org, workspace)
	raw, _, err := b.listAll(ctx, k)
	if err != nil {
		b.log.Warn(fmt.Sprintf("S3 버전 목록 조회 실패: workspace_id=%s, error=%s", workspaceID, err))
		return []Version{}
	}
	versions := []Version{}
	for _, v := range raw {
		id := aws.ToString(v.VersionId)
		versions = append(versions, Version{
			ID: id, WorkspaceID: workspaceID, SizeBytes: int(aws.ToInt64(v.Size)),
			MD5Hash: strings.Trim(aws.ToString(v.ETag), `"`), CreatedAt: pytime.Time{Time: aws.ToTime(v.LastModified).UTC()},
			S3Bucket: b.name, S3Key: k, S3VersionID: id,
		})
	}
	return versions
}

// listAll 은 key 의 모든 버전과 삭제 표시를 페이지 끝까지 읽는다 (같은 접두사의 다른 키는 뺀다).
func (b bucket) listAll(ctx context.Context, k string) ([]types.ObjectVersion, []types.DeleteMarkerEntry, error) {
	var versions []types.ObjectVersion
	var markers []types.DeleteMarkerEntry
	in := &s3.ListObjectVersionsInput{Bucket: &b.name, Prefix: &k}
	for {
		out, err := b.api.ListObjectVersions(ctx, in)
		if err != nil {
			return nil, nil, runtimef("S3 버전 목록 조회 실패: key=%s, error=%s", k, err)
		}
		for _, v := range out.Versions {
			if aws.ToString(v.Key) == k {
				versions = append(versions, v)
			}
		}
		for _, m := range out.DeleteMarkers {
			if aws.ToString(m.Key) == k {
				markers = append(markers, m)
			}
		}
		if !aws.ToBool(out.IsTruncated) {
			return versions, markers, nil
		}
		in.KeyMarker = aws.String(aws.ToString(out.NextKeyMarker))
		in.VersionIdMarker = aws.String(aws.ToString(out.NextVersionIdMarker))
	}
}

// deleteAll 은 key 의 모든 버전과 삭제 표시를 영구히 지운다.
func (b bucket) deleteAll(ctx context.Context, k string, versions []types.ObjectVersion, markers []types.DeleteMarkerEntry) error {
	var objects []types.ObjectIdentifier
	for _, v := range versions {
		objects = append(objects, types.ObjectIdentifier{Key: aws.String(k), VersionId: v.VersionId})
	}
	for _, m := range markers {
		objects = append(objects, types.ObjectIdentifier{Key: aws.String(k), VersionId: m.VersionId})
	}
	for batch := range slices.Chunk(objects, b.deleteBatch) {
		out, err := b.api.DeleteObjects(ctx, &s3.DeleteObjectsInput{
			Bucket: &b.name, Delete: &types.Delete{Objects: batch, Quiet: aws.Bool(false)},
		})
		if err != nil {
			return err
		}
		if len(out.Errors) > 0 {
			b.log.Error(fmt.Sprintf("S3 삭제 일부 실패: key=%s, errors=%d", k, len(out.Errors)))
			return runtimef("S3 삭제 일부 실패: key=%s, failed=%d/%d", k, len(out.Errors), len(batch))
		}
	}
	return nil
}

// oldestFirst 는 버전을 오래된 것부터 둔다. 같은 시각이면 S3 목록 순서(최신부터)의 역순, 최신(IsLatest)은 맨 뒤.
func oldestFirst(versions []types.ObjectVersion) []types.ObjectVersion {
	idx := make([]int, len(versions))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, c int) int {
		if d := aws.ToTime(versions[a].LastModified).Compare(aws.ToTime(versions[c].LastModified)); d != 0 {
			return d
		}
		return c - a
	})
	var ordered, latest []types.ObjectVersion
	for _, i := range idx {
		if aws.ToBool(versions[i].IsLatest) {
			latest = append(latest, versions[i])
		} else {
			ordered = append(ordered, versions[i])
		}
	}
	return append(ordered, latest...)
}

func copySource(bucketName, k, versionID string) string {
	return (&url.URL{Path: bucketName + "/" + k}).EscapedPath() + "?versionId=" + url.QueryEscape(versionID)
}

// rename 은 old key 의 모든 버전을 오래된 것부터 new key 로 복사한 뒤 old key 를 영구히 지운다.
// S3 는 최신부터 돌려주므로 그대로 복사하면 new key 에서 가장 오래된 버전이 최신이 된다.
func (b bucket) rename(ctx context.Context, oldOrg, oldWorkspace, newOrg, newWorkspace string) error {
	oldKey, newKey := key(oldOrg, oldWorkspace), key(newOrg, newWorkspace)
	if oldKey == newKey {
		b.log.Info("rename_state_key: old key와 new key가 동일하여 skip합니다.")
		return nil
	}
	versions, markers, err := b.listAll(ctx, oldKey)
	if err != nil {
		return err
	}
	if len(versions) == 0 {
		b.log.Warn("rename_state_key: old key에 버전이 없습니다: " + oldKey)
		return nil
	}
	latestDeleted := slices.ContainsFunc(markers, func(m types.DeleteMarkerEntry) bool { return aws.ToBool(m.IsLatest) })
	sse, kms := b.encryption()
	copied := 0
	for _, v := range oldestFirst(versions) {
		_, err := b.api.CopyObject(ctx, &s3.CopyObjectInput{
			Bucket: &b.name, Key: &newKey, CopySource: aws.String(copySource(b.name, oldKey, aws.ToString(v.VersionId))),
			ServerSideEncryption: sse, SSEKMSKeyId: kms,
		})
		if err != nil {
			return runtimef("S3 복사 실패: old_key=%s, new_key=%s, copied=%d/%d, error=%s", oldKey, newKey, copied, len(versions), err)
		}
		copied++
	}
	if latestDeleted {
		// 최신이 삭제 표시였다 (상태를 지운 워크스페이스). 옮긴 뒤에도 최신 상태가 없어야 한다.
		if _, err := b.api.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: &b.name, Key: &newKey}); err != nil {
			return runtimef("S3 복사 실패: old_key=%s, new_key=%s, copied=%d/%d, error=%s", oldKey, newKey, copied, len(versions), err)
		}
	}
	if err := b.deleteAll(ctx, oldKey, versions, markers); err != nil {
		return runtimef("S3 old key 삭제 실패: old_key=%s, error=%s. new key(%s)에 복사는 완료되었으나 old key가 남아있습니다.", oldKey, err, newKey)
	}
	// 지운 뒤 남은 것이 있으면 한 번 더 지운다 (검증 실패는 무시)
	if remaining, remainingMarkers, err := b.listAll(ctx, oldKey); err == nil && len(remaining)+len(remainingMarkers) > 0 {
		b.log.Warn("rename_state_key: old key에 잔여 버전 발견, 재삭제 시도: " + oldKey)
		if err := b.deleteAll(ctx, oldKey, remaining, remainingMarkers); err != nil {
			b.log.Warn("rename_state_key: 삭제 검증 중 오류 (무시): " + err.Error())
		}
	}
	b.log.Info(fmt.Sprintf("rename_state_key: 완료: %s → %s (%d versions)", oldKey, newKey, len(versions)))
	return nil
}

func (b bucket) deleteKey(ctx context.Context, org, workspace string) error {
	k := key(org, workspace)
	versions, markers, err := b.listAll(ctx, k)
	if err != nil {
		return err
	}
	if len(versions)+len(markers) == 0 {
		b.log.Warn("delete_state_key: key에 버전이 없습니다: " + k)
		return nil
	}
	if err := b.deleteAll(ctx, k, versions, markers); err != nil {
		var rt runtimeError
		if errors.As(err, &rt) {
			return err
		}
		return runtimef("S3 state 삭제 실패: key=%s, error=%s", k, err)
	}
	return nil
}
