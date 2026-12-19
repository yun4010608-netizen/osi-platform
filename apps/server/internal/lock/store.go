package lock

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

// item 은 잠금 항목의 문자열 속성이다 (Python 도 문자열만 쓴다). 파티션 키는 LockID.
type item map[string]string

// pair 는 UpdateExpression 에 넣는 값 하나다 (#k0 = :v0 … 순서를 지킨다).
type pair struct{ key, value string }

type store interface {
	get(ctx context.Context, workspaceID string) (item, bool, error)
	putIfAbsent(ctx context.Context, it item) (bool, error)
	delete(ctx context.Context, workspaceID string) error
	deleteIfRun(ctx context.Context, workspaceID, runID string) (bool, error)
	deleteIfOwner(ctx context.Context, workspaceID, lockedBy string) (bool, error)
	updateIfRun(ctx context.Context, workspaceID, runID string, values []pair) (bool, error)
	scan(ctx context.Context) ([]item, error)
}

// dynamoAPI 는 *dynamodb.Client 에서 쓰는 부분이다 (테스트에서 바꾼다).
type dynamoAPI interface {
	GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
	PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	DeleteItem(context.Context, *dynamodb.DeleteItemInput, ...func(*dynamodb.Options)) (*dynamodb.DeleteItemOutput, error)
	UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error)
	Scan(context.Context, *dynamodb.ScanInput, ...func(*dynamodb.Options)) (*dynamodb.ScanOutput, error)
}

type dynamo struct {
	api   dynamoAPI
	table string
}

func key(workspaceID string) map[string]types.AttributeValue {
	return map[string]types.AttributeValue{"LockID": &types.AttributeValueMemberS{Value: workspaceID}}
}

func s(v string) types.AttributeValue { return &types.AttributeValueMemberS{Value: v} }

// fromAttrs 는 문자열 속성만 남긴다. 다른 형식 속성은 Python 에서도 시각 해석에 실패해 건너뛴다.
func fromAttrs(attrs map[string]types.AttributeValue) item {
	it := item{}
	for k, v := range attrs {
		if sv, ok := v.(*types.AttributeValueMemberS); ok {
			it[k] = sv.Value
		}
	}
	return it
}

// conditional 은 조건이 맞지 않은 쓰기를 false 로 바꾼다. 다른 오류는 그대로 올린다.
func conditional(err error) (bool, error) {
	var failed *types.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		return false, nil
	}
	return err == nil, err
}

func (d dynamo) get(ctx context.Context, workspaceID string) (item, bool, error) {
	out, err := d.api.GetItem(ctx, &dynamodb.GetItemInput{TableName: &d.table, Key: key(workspaceID)})
	if err != nil || len(out.Item) == 0 {
		return nil, false, err
	}
	it := fromAttrs(out.Item)
	it["workspace_id"] = workspaceID
	if id, ok := it["LockID"]; ok {
		it["workspace_id"] = id
	}
	return it, true, nil
}

func (d dynamo) putIfAbsent(ctx context.Context, it item) (bool, error) {
	attrs := map[string]types.AttributeValue{}
	for k, v := range it {
		attrs[k] = s(v)
	}
	_, err := d.api.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           &d.table,
		Item:                attrs,
		ConditionExpression: aws.String("attribute_not_exists(LockID)"),
	})
	return conditional(err)
}

func (d dynamo) delete(ctx context.Context, workspaceID string) error {
	_, err := d.api.DeleteItem(ctx, &dynamodb.DeleteItemInput{TableName: &d.table, Key: key(workspaceID)})
	return err
}

// deleteIfRun 은 그 Run 이 잡은 잠금만 지운다 (그 사이 다른 Run 이 잡은 잠금은 두고).
func (d dynamo) deleteIfRun(ctx context.Context, workspaceID, runID string) (bool, error) {
	_, err := d.api.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:                 &d.table,
		Key:                       key(workspaceID),
		ConditionExpression:       aws.String("run_id = :run_id"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":run_id": s(runID)},
	})
	return conditional(err)
}

func (d dynamo) deleteIfOwner(ctx context.Context, workspaceID, lockedBy string) (bool, error) {
	_, err := d.api.DeleteItem(ctx, &dynamodb.DeleteItemInput{
		TableName:                 &d.table,
		Key:                       key(workspaceID),
		ConditionExpression:       aws.String("locked_by = :user_id"),
		ExpressionAttributeValues: map[string]types.AttributeValue{":user_id": s(lockedBy)},
	})
	return conditional(err)
}

// updateIfRun 은 잠금을 잡은 Run 이 runID 일 때만 값을 바꾼다 (잠금 넘기기·작업 이름 갱신).
func (d dynamo) updateIfRun(ctx context.Context, workspaceID, runID string, values []pair) (bool, error) {
	names := map[string]string{}
	attrValues := map[string]types.AttributeValue{":run_id": s(runID)}
	sets := make([]string, len(values))
	for i, p := range values {
		names[fmt.Sprintf("#k%d", i)] = p.key
		attrValues[fmt.Sprintf(":v%d", i)] = s(p.value)
		sets[i] = fmt.Sprintf("#k%d = :v%d", i, i)
	}
	_, err := d.api.UpdateItem(ctx, &dynamodb.UpdateItemInput{
		TableName:                 &d.table,
		Key:                       key(workspaceID),
		UpdateExpression:          aws.String("SET " + strings.Join(sets, ", ")),
		ConditionExpression:       aws.String("run_id = :run_id"),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: attrValues,
	})
	return conditional(err)
}

// scan 은 모든 페이지를 끝까지 읽는다.
func (d dynamo) scan(ctx context.Context) ([]item, error) {
	var items []item
	input := &dynamodb.ScanInput{TableName: &d.table}
	for {
		out, err := d.api.Scan(ctx, input)
		if err != nil {
			return nil, err
		}
		for _, attrs := range out.Items {
			items = append(items, fromAttrs(attrs))
		}
		if len(out.LastEvaluatedKey) == 0 {
			return items, nil
		}
		input.ExclusiveStartKey = out.LastEvaluatedKey
	}
}
