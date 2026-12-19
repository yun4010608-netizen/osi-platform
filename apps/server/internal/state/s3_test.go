package state

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// fakeS3 는 받은 요청을 남기고 정해 둔 목록·오류를 돌려준다.
type fakeS3 struct {
	pages     []*s3.ListObjectVersionsOutput
	lists     []*s3.ListObjectVersionsInput
	puts      []*s3.PutObjectInput
	copies    []*s3.CopyObjectInput
	deletes   []*s3.DeleteObjectInput
	batches   []*s3.DeleteObjectsInput
	getErr    error
	copyErrAt int // 몇 번째 복사에서 실패할지 (0 이면 실패 없음)
}

func (f *fakeS3) PutObject(_ context.Context, in *s3.PutObjectInput, _ ...func(*s3.Options)) (*s3.PutObjectOutput, error) {
	f.puts = append(f.puts, in)
	return &s3.PutObjectOutput{VersionId: aws.String("v-new")}, nil
}

func (f *fakeS3) GetObject(_ context.Context, in *s3.GetObjectInput, _ ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	return &s3.GetObjectOutput{Body: io.NopCloser(strings.NewReader(`{"serial":4}`)), VersionId: in.VersionId}, nil
}

func (f *fakeS3) ListObjectVersions(_ context.Context, in *s3.ListObjectVersionsInput, _ ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error) {
	cp := *in
	f.lists = append(f.lists, &cp)
	if len(f.pages) == 0 {
		return &s3.ListObjectVersionsOutput{}, nil
	}
	p := f.pages[0]
	f.pages = f.pages[1:]
	return p, nil
}

func (f *fakeS3) CopyObject(_ context.Context, in *s3.CopyObjectInput, _ ...func(*s3.Options)) (*s3.CopyObjectOutput, error) {
	f.copies = append(f.copies, in)
	if f.copyErrAt == len(f.copies) {
		return nil, errors.New("AccessDenied")
	}
	return &s3.CopyObjectOutput{}, nil
}

func (f *fakeS3) DeleteObject(_ context.Context, in *s3.DeleteObjectInput, _ ...func(*s3.Options)) (*s3.DeleteObjectOutput, error) {
	f.deletes = append(f.deletes, in)
	return &s3.DeleteObjectOutput{}, nil
}

func (f *fakeS3) DeleteObjects(_ context.Context, in *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	f.batches = append(f.batches, in)
	return &s3.DeleteObjectsOutput{}, nil
}

var t0 = time.Date(2026, 10, 29, 10, 0, 0, 0, time.UTC)

func ver(k, id string, minutes int, latest bool) types.ObjectVersion {
	return types.ObjectVersion{Key: aws.String(k), VersionId: aws.String(id), LastModified: aws.Time(t0.Add(time.Duration(minutes) * time.Minute)),
		IsLatest: aws.Bool(latest), Size: aws.Int64(10), ETag: aws.String(`"etag"`)}
}

func newBucket(api s3API) bucket {
	return bucket{api: api, name: "osi-platform-state", warnBytes: 100, log: slog.New(slog.DiscardHandler),
		now: func() time.Time { return t0 }, deleteBatch: 1000}
}

func TestStorePutsEncryptedWithMetadata(t *testing.T) {
	api := &fakeS3{}
	b := newBucket(api)
	b.kmsKeyID = "alias/osi"
	v, err := b.store(context.Background(), "ws-1", []byte(`{"serial":2,"lineage":"l"}`), ptr("run-1"), ptr(""), "acme", "net")
	if err != nil {
		t.Fatal(err)
	}
	in := api.puts[0]
	if *in.Key != "organizations/acme/workspaces/net/state.tfstate" || *in.ContentType != "application/json" ||
		in.ServerSideEncryption != types.ServerSideEncryptionAwsKms || *in.SSEKMSKeyId != "alias/osi" {
		t.Errorf("%+v", in)
	}
	// 빈 user_id 는 메타데이터에 넣지 않지만 응답의 created_by 는 "" 다 (Python 과 같다)
	if len(in.Metadata) != 1 || in.Metadata["run_id"] != "run-1" || v.CreatedBy == nil || *v.CreatedBy != "" {
		t.Errorf("metadata %v, created_by %v", in.Metadata, v.CreatedBy)
	}
	if v.ID != "v-new" || *v.Serial != 2 || *v.Lineage != "l" || v.SizeBytes != 26 || v.MD5Hash == "" {
		t.Errorf("%+v", v)
	}
}

func TestGetMapsMissingToNotFound(t *testing.T) {
	for _, c := range []struct {
		code    string
		version *string
		want    bool
	}{
		{"NoSuchKey", nil, true}, {"NoSuchVersion", ptr("v"), true}, {"InvalidArgument", ptr("v"), true},
		{"InvalidArgument", nil, false}, {"AccessDenied", nil, false},
	} {
		api := &fakeS3{getErr: &smithy.GenericAPIError{Code: c.code}}
		_, _, err := newBucket(api).get(context.Background(), "ws", c.version, "o", "n")
		if errors.Is(err, errNotFound) != c.want {
			t.Errorf("%s (version %v): %v", c.code, c.version != nil, err)
		}
	}
}

func TestListAllFollowsPagesAndFiltersKey(t *testing.T) {
	k := key("o", "n")
	api := &fakeS3{pages: []*s3.ListObjectVersionsOutput{
		{Versions: []types.ObjectVersion{ver(k, "v2", 2, true), ver(k+".backup", "x", 1, true)}, IsTruncated: aws.Bool(true),
			NextKeyMarker: aws.String(k), NextVersionIdMarker: aws.String("v2")},
		{Versions: []types.ObjectVersion{ver(k, "v1", 1, false)}},
	}}
	versions := newBucket(api).listVersions(context.Background(), "ws", "o", "n")
	if len(versions) != 2 || versions[0].ID != "v2" || versions[1].ID != "v1" || versions[0].MD5Hash != "etag" {
		t.Fatalf("%+v", versions)
	}
	if *api.lists[1].KeyMarker != k || *api.lists[1].VersionIdMarker != "v2" {
		t.Error("다음 페이지 표시를 넘겨야 한다")
	}
}

// 이름을 바꾸면 상태가 처음 버전으로 돌아가던 결함: 오래된 것부터 복사해 최신이 그대로 최신이어야 한다.
func TestRenameCopiesOldestFirstAndKeepsDeleteMarker(t *testing.T) {
	oldKey := key("o1", "n")
	api := &fakeS3{pages: []*s3.ListObjectVersionsOutput{{
		// S3 는 최신부터 준다. v2 와 v1b 는 같은 시각.
		Versions:      []types.ObjectVersion{ver(oldKey, "v3", 3, false), ver(oldKey, "v2", 2, false), ver(oldKey, "v1b", 2, false), ver(oldKey, "v1", 1, false)},
		DeleteMarkers: []types.DeleteMarkerEntry{{Key: aws.String(oldKey), VersionId: aws.String("dm"), IsLatest: aws.Bool(true)}},
	}}}
	if err := newBucket(api).rename(context.Background(), "o1", "n", "o2", "n"); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, c := range api.copies {
		order = append(order, (*c.CopySource)[strings.Index(*c.CopySource, "versionId=")+10:])
		if *c.Key != key("o2", "n") || c.ServerSideEncryption != types.ServerSideEncryptionAwsKms {
			t.Errorf("%+v", c)
		}
	}
	if fmt.Sprint(order) != "[v1 v1b v2 v3]" {
		t.Errorf("복사 순서 %v", order)
	}
	if len(api.deletes) != 1 || *api.deletes[0].Key != key("o2", "n") {
		t.Error("최신이 삭제 표시였으면 새 키에도 삭제 표시를 남겨야 한다")
	}
	if objs := api.batches[0].Delete.Objects; len(objs) != 5 {
		t.Errorf("옛 키의 버전 4개 + 삭제 표시 1개를 지워야 한다: %d", len(objs))
	}
}

func TestRenameSkipsSameKeyOrNoVersions(t *testing.T) {
	api := &fakeS3{}
	b := newBucket(api)
	if err := b.rename(context.Background(), "o", "n", "o", "n"); err != nil || len(api.lists) != 0 {
		t.Error("같은 키면 아무것도 하지 않는다")
	}
	if err := b.rename(context.Background(), "o", "n", "o2", "n"); err != nil || len(api.copies) != 0 {
		t.Error("옛 키에 버전이 없으면(이미 옮김) 건너뛴다")
	}
}

func TestRenameCopyFailureIsRuntimeError(t *testing.T) {
	k := key("o1", "n")
	api := &fakeS3{copyErrAt: 2, pages: []*s3.ListObjectVersionsOutput{{Versions: []types.ObjectVersion{ver(k, "v2", 2, true), ver(k, "v1", 1, false)}}}}
	err := newBucket(api).rename(context.Background(), "o1", "n", "o2", "n")
	var rt runtimeError
	if !errors.As(err, &rt) || !strings.Contains(rt.msg, "copied=1/2") || len(api.batches) != 0 {
		t.Errorf("%v (옛 키는 지우지 않아야 한다)", err)
	}
}

func TestDeleteAllInBatchesOf1000(t *testing.T) {
	k := key("o", "n")
	var versions []types.ObjectVersion
	for i := range 2500 {
		versions = append(versions, ver(k, fmt.Sprint(i), i, i == 2499))
	}
	api := &fakeS3{}
	if err := newBucket(api).deleteAll(context.Background(), k, versions, nil); err != nil {
		t.Fatal(err)
	}
	if len(api.batches) != 3 || len(api.batches[2].Delete.Objects) != 500 || *api.batches[0].Delete.Quiet {
		t.Errorf("%d 묶음", len(api.batches))
	}
}

func TestCopySourceIsEscaped(t *testing.T) {
	got := copySource("b", "organizations/my org/workspaces/네트워크/state.tfstate", "v+1")
	if got != "b/organizations/my%20org/workspaces/%EB%84%A4%ED%8A%B8%EC%9B%8C%ED%81%AC/state.tfstate?versionId=v%2B1" {
		t.Error(got)
	}
}
