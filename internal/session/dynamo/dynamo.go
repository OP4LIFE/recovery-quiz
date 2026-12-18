// Package dynamo is the DynamoDB session.Store. One item per session:
//
//	sessionId       S  partition key, random UUID
//	answers         L  of M {questionId S, value S}, in the order given
//	scoringVersion  S  e.g. "v1"
//	version         N  write counter for optimistic locking (US-12)
//	expiresAt       N  Unix seconds; the table's TTL attribute
//
// The current question and whether the quiz is finished are not stored:
// they are recomputed from answers on every read (see package session).
package dynamo

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"recoveryquiz/internal/quiz"
	"recoveryquiz/internal/session"
)

// Attribute names. They are stored forever, like question IDs: never rename
// one without migrating the table.
const (
	attrID             = "sessionId"
	attrAnswers        = "answers"
	attrQuestionID     = "questionId"
	attrValue          = "value"
	attrScoringVersion = "scoringVersion"
	attrVersion        = "version"
	attrExpiresAt      = "expiresAt"
)

// API is the part of *dynamodb.Client the store uses.
type API interface {
	PutItem(ctx context.Context, in *dynamodb.PutItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.PutItemOutput, error)
	GetItem(ctx context.Context, in *dynamodb.GetItemInput, optFns ...func(*dynamodb.Options)) (*dynamodb.GetItemOutput, error)
}

// Store is a session.Store in one DynamoDB table.
type Store struct {
	client API
	table  string
}

var _ session.Store = (*Store)(nil)

// New returns a Store over table.
func New(client API, table string) *Store {
	return &Store{client: client, table: table}
}

// Create implements session.Store with a conditional put, so an existing
// session is never overwritten.
func (s *Store) Create(ctx context.Context, sess session.Session) error {
	_, err := s.client.PutItem(ctx, &dynamodb.PutItemInput{
		TableName:           aws.String(s.table),
		Item:                toItem(sess),
		ConditionExpression: aws.String("attribute_not_exists(#id)"),
		ExpressionAttributeNames: map[string]string{
			"#id": attrID,
		},
	})
	var failed *types.ConditionalCheckFailedException
	if errors.As(err, &failed) {
		return session.ErrExists
	}
	if err != nil {
		return fmt.Errorf("dynamodb put: %w", err)
	}
	return nil
}

// Get implements session.Store. The read is strongly consistent, so a
// refresh right after an answer sees that answer.
func (s *Store) Get(ctx context.Context, id string) (session.Session, error) {
	out, err := s.client.GetItem(ctx, &dynamodb.GetItemInput{
		TableName:      aws.String(s.table),
		Key:            map[string]types.AttributeValue{attrID: &types.AttributeValueMemberS{Value: id}},
		ConsistentRead: aws.Bool(true),
	})
	if err != nil {
		return session.Session{}, fmt.Errorf("dynamodb get: %w", err)
	}
	if out.Item == nil {
		return session.Session{}, session.ErrNotFound
	}
	return fromItem(out.Item)
}

func toItem(s session.Session) map[string]types.AttributeValue {
	answers := make([]types.AttributeValue, len(s.Answers))
	for i, a := range s.Answers {
		answers[i] = &types.AttributeValueMemberM{Value: map[string]types.AttributeValue{
			attrQuestionID: &types.AttributeValueMemberS{Value: a.QuestionID},
			attrValue:      &types.AttributeValueMemberS{Value: a.Value},
		}}
	}
	return map[string]types.AttributeValue{
		attrID:             &types.AttributeValueMemberS{Value: s.ID},
		attrAnswers:        &types.AttributeValueMemberL{Value: answers},
		attrScoringVersion: &types.AttributeValueMemberS{Value: s.ScoringVersion},
		attrVersion:        &types.AttributeValueMemberN{Value: strconv.FormatInt(s.Version, 10)},
		attrExpiresAt:      &types.AttributeValueMemberN{Value: strconv.FormatInt(s.ExpiresAt.Unix(), 10)},
	}
}

// fromItem reads an item strictly: a missing or mistyped attribute is an
// error, never a zero value that could pass for real data.
func fromItem(item map[string]types.AttributeValue) (session.Session, error) {
	var s session.Session
	var err error
	if s.ID, err = str(item, attrID); err != nil {
		return session.Session{}, err
	}
	if s.ScoringVersion, err = str(item, attrScoringVersion); err != nil {
		return session.Session{}, err
	}
	if s.Version, err = num(item, attrVersion); err != nil {
		return session.Session{}, err
	}
	exp, err := num(item, attrExpiresAt)
	if err != nil {
		return session.Session{}, err
	}
	s.ExpiresAt = time.Unix(exp, 0)

	list, ok := item[attrAnswers].(*types.AttributeValueMemberL)
	if !ok {
		return session.Session{}, fmt.Errorf("item attribute %q: not a list", attrAnswers)
	}
	for i, v := range list.Value {
		m, ok := v.(*types.AttributeValueMemberM)
		if !ok {
			return session.Session{}, fmt.Errorf("item answer %d: not a map", i)
		}
		var a quiz.Answer
		if a.QuestionID, err = str(m.Value, attrQuestionID); err != nil {
			return session.Session{}, fmt.Errorf("item answer %d: %w", i, err)
		}
		if a.Value, err = str(m.Value, attrValue); err != nil {
			return session.Session{}, fmt.Errorf("item answer %d: %w", i, err)
		}
		s.Answers = append(s.Answers, a)
	}
	return s, nil
}

func str(item map[string]types.AttributeValue, name string) (string, error) {
	v, ok := item[name].(*types.AttributeValueMemberS)
	if !ok {
		return "", fmt.Errorf("item attribute %q: missing or not a string", name)
	}
	return v.Value, nil
}

func num(item map[string]types.AttributeValue, name string) (int64, error) {
	v, ok := item[name].(*types.AttributeValueMemberN)
	if !ok {
		return 0, fmt.Errorf("item attribute %q: missing or not a number", name)
	}
	n, err := strconv.ParseInt(v.Value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("item attribute %q: %w", name, err)
	}
	return n, nil
}
