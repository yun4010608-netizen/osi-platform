package lock

import (
	"context"
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// fakeAPI 는 받은 요청을 남기고 정해 둔 오류를 돌려준다.
type fakeAPI struct {
	err   error
	puts  []*dynamodb.PutItemInput
	dels  []*dynamodb.DeleteItemInput
	upds  []*dynamodb.UpdateItemInput
	pages []*dynamodb.ScanOutput
	scans []*dynamodb.ScanInput
}

func (f *fakeAPI) GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return &dynamodb.GetItemOutput{Item: map[string]types.AttributeValue{
		"LockID": s("ws-1"), "locked_by": s("u"), "count": &types.AttributeValueMemberN{Value: "3"},
	}}, f.err
}

func (f *fakeAPI) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	f.puts = append(f.puts, in)
	return &dynamodb.PutItemOutput{}, f.err
}

func (f *fakeAPI) DeleteItem(_ context.Context, in *dynamodb.DeleteItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error) {
	f.dels = append(f.dels, in)
	return &dynamodb.DeleteItemOutput{}, f.err
}

func (f *fakeAPI) UpdateItem(_ context.Context, in *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	f.upds = append(f.upds, in)
	return &dynamodb.UpdateItemOutput{}, f.err
}

func (f *fakeAPI) Scan(_ context.Context, in *dynamodb.ScanInput, _ ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error) {
	cp := *in
	f.scans = append(f.scans, &cp)
	page := f.pages[0]
	f.pages = f.pages[1:]
	return page, f.err
}

var conditionFailed = &types.ConditionalCheckFailedException{}

func TestPutIfAbsentCondition(t *testing.T) {
	api := &fakeAPI{}
	d := dynamo{api: api, table: "locks"}
	if ok, err := d.putIfAbsent(context.Background(), item{"LockID": "ws-1"}); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if got := *api.puts[0].ConditionExpression; got != "attribute_not_exists(LockID)" {
		t.Errorf("%s", got)
	}
	api.err = conditionFailed
	if ok, err := d.putIfAbsent(context.Background(), item{"LockID": "ws-1"}); ok || err != nil {
		t.Errorf("조건 실패는 false: %v %v", ok, err)
	}
	api.err = errors.New("AccessDenied")
	if _, err := d.putIfAbsent(context.Background(), item{"LockID": "ws-1"}); err == nil {
		t.Error("다른 오류는 그대로 올라가야 한다")
	}
}

func TestDeleteConditions(t *testing.T) {
	api := &fakeAPI{}
	d := dynamo{api: api, table: "locks"}
	d.deleteIfRun(context.Background(), "ws-1", "run-1")
	d.deleteIfOwner(context.Background(), "ws-1", "user-1")
	if got := *api.dels[0].ConditionExpression; got != "run_id = :run_id" {
		t.Errorf("%s", got)
	}
	if v := api.dels[0].ExpressionAttributeValues[":run_id"].(*types.AttributeValueMemberS).Value; v != "run-1" {
		t.Errorf("%s", v)
	}
	if got := *api.dels[1].ConditionExpression; got != "locked_by = :user_id" {
		t.Errorf("%s", got)
	}
	api.err = conditionFailed
	if ok, err := d.deleteIfRun(context.Background(), "ws-1", "run-1"); ok || err != nil {
		t.Errorf("%v %v", ok, err)
	}
}

func TestUpdateIfRunExpression(t *testing.T) {
	api := &fakeAPI{}
	d := dynamo{api: api, table: "locks"}
	d.updateIfRun(context.Background(), "ws-1", "run-plan", []pair{{"run_id", "run-apply"}, {"locked_by", "u"}})
	in := api.upds[0]
	if *in.UpdateExpression != "SET #k0 = :v0, #k1 = :v1" || *in.ConditionExpression != "run_id = :run_id" {
		t.Errorf("%s / %s", *in.UpdateExpression, *in.ConditionExpression)
	}
	if in.ExpressionAttributeNames["#k0"] != "run_id" || in.ExpressionAttributeNames["#k1"] != "locked_by" {
		t.Errorf("%v", in.ExpressionAttributeNames)
	}
	if v := in.ExpressionAttributeValues[":run_id"].(*types.AttributeValueMemberS).Value; v != "run-plan" {
		t.Errorf("조건 값 %s", v)
	}
}

func TestScanReadsEveryPage(t *testing.T) {
	last := map[string]types.AttributeValue{"LockID": s("ws-1")}
	api := &fakeAPI{pages: []*dynamodb.ScanOutput{
		{Items: []map[string]types.AttributeValue{{"LockID": s("ws-1")}}, LastEvaluatedKey: last},
		{Items: []map[string]types.AttributeValue{{"LockID": s("ws-2")}}},
	}}
	items, err := dynamo{api: api, table: "locks"}.scan(context.Background())
	if err != nil || len(items) != 2 || items[1]["LockID"] != "ws-2" {
		t.Fatalf("%v %v", items, err)
	}
	if api.scans[0].ExclusiveStartKey != nil || api.scans[1].ExclusiveStartKey["LockID"] != last["LockID"] {
		t.Error("다음 페이지는 LastEvaluatedKey 부터 읽어야 한다")
	}
}

func TestGetKeepsOnlyStringsAndSetsWorkspaceID(t *testing.T) {
	it, found, err := dynamo{api: &fakeAPI{}, table: "locks"}.get(context.Background(), "ws-1")
	if err != nil || !found || it["workspace_id"] != "ws-1" || it["locked_by"] != "u" {
		t.Fatalf("%v %v %v", it, found, err)
	}
	if _, ok := it["count"]; ok {
		t.Error("문자열이 아닌 속성은 버린다")
	}
}
