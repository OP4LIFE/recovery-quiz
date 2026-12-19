package dynamo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
	"recoveryquiz/internal/session/storetest"
)

const testTable = "sessions-test"

// fakeAPI is an in-memory DynamoDB table that understands exactly the
// requests Store sends, and fails the test on any other.
type fakeAPI struct {
	t     *testing.T
	mu    sync.Mutex
	items map[string]map[string]types.AttributeValue
}

func newFake(t *testing.T) *fakeAPI {
	return &fakeAPI{t: t, items: make(map[string]map[string]types.AttributeValue)}
}

func (f *fakeAPI) PutItem(_ context.Context, in *dynamodb.PutItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	if aws.ToString(in.TableName) != testTable {
		f.t.Errorf("PutItem table %q", aws.ToString(in.TableName))
	}
	if aws.ToString(in.ConditionExpression) != "attribute_not_exists(#id)" || in.ExpressionAttributeNames["#id"] != attrID {
		f.t.Errorf("PutItem without the create-only condition: %q %v", aws.ToString(in.ConditionExpression), in.ExpressionAttributeNames)
	}
	id, err := str(in.Item, attrID)
	if err != nil {
		f.t.Fatalf("PutItem item: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.items[id]; ok {
		return nil, &types.ConditionalCheckFailedException{Message: aws.String("The conditional request failed")}
	}
	f.items[id] = in.Item
	return &dynamodb.PutItemOutput{}, nil
}

func (f *fakeAPI) GetItem(_ context.Context, in *dynamodb.GetItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	if aws.ToString(in.TableName) != testTable {
		f.t.Errorf("GetItem table %q", aws.ToString(in.TableName))
	}
	if !aws.ToBool(in.ConsistentRead) {
		f.t.Error("GetItem is not strongly consistent: a refresh could miss the last answer")
	}
	if len(in.Key) != 1 {
		f.t.Errorf("GetItem key %v", in.Key)
	}
	id, err := str(in.Key, attrID)
	if err != nil {
		f.t.Fatalf("GetItem key: %v", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return &dynamodb.GetItemOutput{Item: f.items[id]}, nil
}

// UpdateItem applies exactly the conditional update Store.Update sends, and
// fails the test if the request is shaped any other way: in particular, an
// update without the version and existence condition would let two
// concurrent answers both win, or recreate an expired session.
func (f *fakeAPI) UpdateItem(_ context.Context, in *dynamodb.UpdateItemInput, _ ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	if aws.ToString(in.TableName) != testTable {
		f.t.Errorf("UpdateItem table %q", aws.ToString(in.TableName))
	}
	wantNames := map[string]string{"#id": attrID, "#a": attrAnswers, "#v": attrVersion}
	if aws.ToString(in.UpdateExpression) != "SET #a = :a, #v = :next" ||
		aws.ToString(in.ConditionExpression) != "attribute_exists(#id) AND #v = :prev" ||
		!reflect.DeepEqual(in.ExpressionAttributeNames, wantNames) || len(in.ExpressionAttributeValues) != 3 {
		f.t.Fatalf("UpdateItem is not the conditional answer update: %q if %q, names %v",
			aws.ToString(in.UpdateExpression), aws.ToString(in.ConditionExpression), in.ExpressionAttributeNames)
	}
	if len(in.Key) != 1 {
		f.t.Errorf("UpdateItem key %v", in.Key)
	}
	id, err := str(in.Key, attrID)
	if err != nil {
		f.t.Fatalf("UpdateItem key: %v", err)
	}
	prev, err := num(in.ExpressionAttributeValues, ":prev")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := num(in.ExpressionAttributeValues, ":next"); err != nil {
		f.t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	item, ok := f.items[id]
	if !ok {
		return nil, &types.ConditionalCheckFailedException{Message: aws.String("The conditional request failed")}
	}
	if v, err := num(item, attrVersion); err != nil || v != prev {
		return nil, &types.ConditionalCheckFailedException{Message: aws.String("The conditional request failed")}
	}
	updated := make(map[string]types.AttributeValue, len(item))
	for k, v := range item {
		updated[k] = v
	}
	updated[attrAnswers] = in.ExpressionAttributeValues[":a"]
	updated[attrVersion] = in.ExpressionAttributeValues[":next"]
	f.items[id] = updated
	return &dynamodb.UpdateItemOutput{}, nil
}

func TestStoreContractFake(t *testing.T) {
	storetest.Run(t, func(t *testing.T) session.Store { return New(newFake(t), testTable) })
}

// The item layout is what the SAM template's key and TTL attribute (M4) and
// anyone reading the table rely on.
func TestItemLayout(t *testing.T) {
	s := session.Session{
		ID:             "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d",
		Answers:        []quiz.Answer{{QuestionID: "sleep_hours", Value: "7_8"}, {QuestionID: "sleep_quality", Value: "3"}},
		ScoringVersion: "v1",
		Language:       quiz.Slovenian,
		Version:        3,
		ExpiresAt:      time.Unix(1_800_000_123, 0),
	}
	want := map[string]types.AttributeValue{
		"sessionId": &types.AttributeValueMemberS{Value: "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d"},
		"answers": &types.AttributeValueMemberL{Value: []types.AttributeValue{
			&types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
				"questionId": &types.AttributeValueMemberS{Value: "sleep_hours"},
				"value":      &types.AttributeValueMemberS{Value: "7_8"},
			}},
			&types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
				"questionId": &types.AttributeValueMemberS{Value: "sleep_quality"},
				"value":      &types.AttributeValueMemberS{Value: "3"},
			}},
		}},
		"scoringVersion": &types.AttributeValueMemberS{Value: "v1"},
		"language":       &types.AttributeValueMemberS{Value: "sl"},
		"version":        &types.AttributeValueMemberN{Value: "3"},
		"expiresAt":      &types.AttributeValueMemberN{Value: "1800000123"},
	}
	got := toItem(s)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("toItem = %#v\nwant %#v", got, want)
	}
	back, err := fromItem(got)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Answers, s.Answers) || back.ID != s.ID || back.Version != s.Version ||
		back.ScoringVersion != s.ScoringVersion || back.Language != s.Language || !back.ExpiresAt.Equal(s.ExpiresAt) {
		t.Errorf("fromItem(toItem(s)) = %+v, want %+v", back, s)
	}
	// A session without a language (written before US-20) has no language
	// attribute, and reads back without one: English (session.Service).
	old := toItem(session.Session{ID: s.ID, ScoringVersion: "v1", Version: 1})
	if _, ok := old[attrLanguage]; ok {
		t.Errorf("a session without a language stores %#v", old[attrLanguage])
	}
	if back, err := fromItem(old); err != nil || back.Language != "" {
		t.Errorf("an item without a language reads as %q, %v", back.Language, err)
	}
	// An empty session stores an empty list, not a missing attribute.
	if l, ok := toItem(session.Session{})[attrAnswers].(*types.AttributeValueMemberL); !ok || len(l.Value) != 0 {
		t.Errorf("empty answers stored as %#v", toItem(session.Session{})[attrAnswers])
	}
}

func TestFromItemRefusesMalformed(t *testing.T) {
	good := func() map[string]types.AttributeValue {
		return toItem(session.Session{
			ID: "3f1c2b9a-7d4e-4a6b-9c8d-0e1f2a3b4c5d", ScoringVersion: "v1", Version: 1, ExpiresAt: time.Unix(1, 0),
			Answers: []quiz.Answer{{QuestionID: "a", Value: "b"}},
		})
	}
	if _, err := fromItem(good()); err != nil {
		t.Fatalf("good item refused: %v", err)
	}
	tests := []struct {
		name   string
		change func(map[string]types.AttributeValue)
	}{
		{"no id", func(m map[string]types.AttributeValue) { delete(m, attrID) }},
		{"numeric id", func(m map[string]types.AttributeValue) { m[attrID] = &types.AttributeValueMemberN{Value: "1"} }},
		{"no answers", func(m map[string]types.AttributeValue) { delete(m, attrAnswers) }},
		{"answers as string set", func(m map[string]types.AttributeValue) {
			m[attrAnswers] = &types.AttributeValueMemberSS{Value: []string{"a"}}
		}},
		{"answer not a map", func(m map[string]types.AttributeValue) {
			m[attrAnswers] = &types.AttributeValueMemberL{Value: []types.AttributeValue{&types.AttributeValueMemberS{Value: "a"}}}
		}},
		{"answer without value", func(m map[string]types.AttributeValue) {
			m[attrAnswers] = &types.AttributeValueMemberL{Value: []types.AttributeValue{&types.AttributeValueMemberM{
				Value: map[string]types.AttributeValue{attrQuestionID: &types.AttributeValueMemberS{Value: "a"}},
			}}}
		}},
		{"no scoring version", func(m map[string]types.AttributeValue) { delete(m, attrScoringVersion) }},
		{"no version", func(m map[string]types.AttributeValue) { delete(m, attrVersion) }},
		{"fractional version", func(m map[string]types.AttributeValue) { m[attrVersion] = &types.AttributeValueMemberN{Value: "1.5"} }},
		{"no expiry", func(m map[string]types.AttributeValue) { delete(m, attrExpiresAt) }},
		{"expiry as string", func(m map[string]types.AttributeValue) { m[attrExpiresAt] = &types.AttributeValueMemberS{Value: "1"} }},
		{"language as number", func(m map[string]types.AttributeValue) { m[attrLanguage] = &types.AttributeValueMemberN{Value: "1"} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := good()
			tt.change(item)
			if s, err := fromItem(item); err == nil {
				t.Errorf("accepted: %+v", s)
			}
		})
	}
}

// erroringAPI fails every call.
type erroringAPI struct{ err error }

func (e erroringAPI) PutItem(context.Context, *dynamodb.PutItemInput, ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error) {
	return nil, e.err
}

func (e erroringAPI) UpdateItem(context.Context, *dynamodb.UpdateItemInput, ...func(*dynamodb.Options)) (*dynamodb.UpdateItemOutput, error) {
	return nil, e.err
}

func (e erroringAPI) GetItem(context.Context, *dynamodb.GetItemInput, ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error) {
	return nil, e.err
}

// Errors other than a failed condition pass through, and never as ErrExists
// or ErrNotFound (or ErrConflict, which would be retried as if another
// request had won): a throttled read must not tell the client to start over.
func TestStoreErrors(t *testing.T) {
	cause := &types.ProvisionedThroughputExceededException{Message: aws.String("slow down")}
	st := New(erroringAPI{cause}, testTable)
	ctx := context.Background()
	err := st.Create(ctx, session.Session{ID: "x"})
	if !errors.As(err, new(*types.ProvisionedThroughputExceededException)) || errors.Is(err, session.ErrExists) {
		t.Errorf("Create error = %v", err)
	}
	_, err = st.Get(ctx, "x")
	if !errors.As(err, new(*types.ProvisionedThroughputExceededException)) || errors.Is(err, session.ErrNotFound) {
		t.Errorf("Get error = %v", err)
	}
	err = st.Update(ctx, "x", 1, nil)
	if !errors.As(err, new(*types.ProvisionedThroughputExceededException)) ||
		errors.Is(err, session.ErrConflict) || errors.Is(err, session.ErrNotFound) {
		t.Errorf("Update error = %v", err)
	}
}

// TestStoreContractDynamoDBLocal runs the contract against a real DynamoDB
// API. It needs DynamoDB Local, so it only runs when DYNAMODB_ENDPOINT is
// set, for example:
//
//	docker run --rm -p 8000:8000 amazon/dynamodb-local
//	DYNAMODB_ENDPOINT=http://localhost:8000 go test ./internal/session/dynamo
//
// Each subtest gets its own table, deleted afterwards.
func TestStoreContractDynamoDBLocal(t *testing.T) {
	endpoint := os.Getenv("DYNAMODB_ENDPOINT")
	if endpoint == "" {
		t.Skip("DYNAMODB_ENDPOINT not set; skipping the DynamoDB Local test")
	}
	client := dynamodb.New(dynamodb.Options{
		Region:       "eu-central-1",
		BaseEndpoint: aws.String(endpoint),
		// DynamoDB Local accepts any credentials; these are not real keys.
		Credentials: credentials.NewStaticCredentialsProvider("local", "local", ""),
	})
	n := 0
	storetest.Run(t, func(t *testing.T) session.Store {
		n++
		table := fmt.Sprintf("sessions-test-%d-%d", time.Now().UnixNano(), n)
		createTable(t, client, table)
		return New(client, table)
	})
}

// createTable creates a table shaped like the production one (M4's SAM
// template must match it) and deletes it when t ends.
func createTable(t *testing.T, client *dynamodb.Client, table string) {
	t.Helper()
	ctx := context.Background()
	_, err := client.CreateTable(ctx, &dynamodb.CreateTableInput{
		TableName:            aws.String(table),
		BillingMode:          types.BillingModePayPerRequest,
		AttributeDefinitions: []types.AttributeDefinition{{AttributeName: aws.String(attrID), AttributeType: types.ScalarAttributeTypeS}},
		KeySchema:            []types.KeySchemaElement{{AttributeName: aws.String(attrID), KeyType: types.KeyTypeHash}},
	})
	if err != nil {
		if strings.Contains(err.Error(), "connect") {
			t.Fatalf("cannot reach DynamoDB Local: %v", err)
		}
		t.Fatalf("creating table: %v", err)
	}
	t.Cleanup(func() {
		if _, err := client.DeleteTable(context.Background(), &dynamodb.DeleteTableInput{TableName: aws.String(table)}); err != nil {
			t.Errorf("deleting table %s: %v", table, err)
		}
	})
}
