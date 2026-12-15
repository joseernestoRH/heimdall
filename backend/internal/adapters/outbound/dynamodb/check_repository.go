package dynamodb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

const (
	attrCheckMonitorID     = "monitorId"
	attrCheckSK            = "checkSk"
	attrCheckID            = "checkId"
	attrCheckScheduledAt   = "scheduledAt"
	attrCheckOutcome       = "outcome"
	attrCheckStatusCode    = "statusCode"
	attrCheckDurationMs    = "durationMs"
	attrCheckFailureReason = "failureReason"
	attrCheckCheckedAt     = "checkedAt"
	attrCheckExpiresAt     = "expiresAt"
)

// CheckRepository persists check outcomes in DynamoDB.
type CheckRepository struct {
	client    *awsdynamodb.Client
	tableName string
}

var _ ports.CheckRepository = (*CheckRepository)(nil)

type checkItem struct {
	MonitorID     string `dynamodbav:"monitorId"`
	CheckSK       string `dynamodbav:"checkSk"`
	CheckID       string `dynamodbav:"checkId"`
	ScheduledAt   string `dynamodbav:"scheduledAt"`
	Outcome       string `dynamodbav:"outcome"`
	StatusCode    *int   `dynamodbav:"statusCode,omitempty"`
	DurationMs    int64  `dynamodbav:"durationMs"`
	FailureReason string `dynamodbav:"failureReason,omitempty"`
	CheckedAt     string `dynamodbav:"checkedAt"`
	ExpiresAt     int64  `dynamodbav:"expiresAt"` // epoch seconds for DynamoDB TTL
}

// NewCheckRepository constructs a DynamoDB-backed check repository.
func NewCheckRepository(client *awsdynamodb.Client, tableName string) (*CheckRepository, error) {
	if client == nil {
		return nil, fmt.Errorf("dynamodb client is required")
	}
	tableName = strings.TrimSpace(tableName)
	if tableName == "" {
		return nil, fmt.Errorf("table name must not be empty")
	}
	return &CheckRepository{client: client, tableName: tableName}, nil
}

// Put inserts a check when checkId/checkSk is unused (idempotent on conflict).
func (r *CheckRepository) Put(ctx context.Context, rec check.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	item := toCheckItem(rec)
	av, err := attributevalue.MarshalMap(item)
	if err != nil {
		return fmt.Errorf("marshal check: %w", err)
	}
	_, err = r.client.PutItem(ctx, &awsdynamodb.PutItemInput{
		TableName:           aws.String(r.tableName),
		Item:                av,
		ConditionExpression: aws.String("attribute_not_exists(#sk)"),
		ExpressionAttributeNames: map[string]string{
			"#sk": attrCheckSK,
		},
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return nil // idempotent replay
		}
		return fmt.Errorf("put check: %w", err)
	}
	return nil
}

// ListByMonitor returns newest checks first (Query ScanIndexForward=false).
func (r *CheckRepository) ListByMonitor(ctx context.Context, monitorID string, limit int) ([]check.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	monitorID = strings.TrimSpace(monitorID)
	if monitorID == "" {
		return nil, fmt.Errorf("monitorID must not be empty")
	}
	if limit <= 0 {
		limit = 50
	}

	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.tableName),
		KeyConditionExpression: aws.String("#mid = :mid"),
		ExpressionAttributeNames: map[string]string{
			"#mid": attrCheckMonitorID,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":mid": &types.AttributeValueMemberS{Value: monitorID},
		},
		ScanIndexForward: aws.Bool(false),
		Limit:            aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, fmt.Errorf("list checks: %w", err)
	}

	now := time.Now().UTC()
	recs := make([]check.Record, 0, len(out.Items))
	for _, raw := range out.Items {
		var item checkItem
		if err := attributevalue.UnmarshalMap(raw, &item); err != nil {
			return nil, fmt.Errorf("unmarshal check: %w", err)
		}
		rec, err := fromCheckItem(item)
		if err != nil {
			return nil, err
		}
		if !rec.ExpiresAt.IsZero() && !rec.ExpiresAt.After(now) {
			continue
		}
		recs = append(recs, rec)
	}
	return recs, nil
}

func toCheckItem(rec check.Record) checkItem {
	return checkItem{
		MonitorID:     rec.MonitorID,
		CheckSK:       checkSortKey(rec.CheckedAt, rec.ID),
		CheckID:       rec.ID,
		ScheduledAt:   rec.ScheduledAt.UTC().Format(timeLayout),
		Outcome:       string(rec.Outcome),
		StatusCode:    rec.StatusCode,
		DurationMs:    rec.Duration.Milliseconds(),
		FailureReason: string(rec.FailureReason),
		CheckedAt:     rec.CheckedAt.UTC().Format(timeLayout),
		ExpiresAt:     rec.ExpiresAt.UTC().Unix(),
	}
}

func fromCheckItem(item checkItem) (check.Record, error) {
	checkedAt, err := time.Parse(timeLayout, item.CheckedAt)
	if err != nil {
		return check.Record{}, fmt.Errorf("parse checkedAt: %w", err)
	}
	scheduledAt, err := time.Parse(timeLayout, item.ScheduledAt)
	if err != nil {
		return check.Record{}, fmt.Errorf("parse scheduledAt: %w", err)
	}
	var expiresAt time.Time
	if item.ExpiresAt > 0 {
		expiresAt = time.Unix(item.ExpiresAt, 0).UTC()
	}
	return check.Record{
		ID:            item.CheckID,
		MonitorID:     item.MonitorID,
		ScheduledAt:   scheduledAt,
		Outcome:       check.Outcome(item.Outcome),
		StatusCode:    item.StatusCode,
		Duration:      time.Duration(item.DurationMs) * time.Millisecond,
		FailureReason: check.FailureReason(item.FailureReason),
		CheckedAt:     checkedAt,
		ExpiresAt:     expiresAt,
	}, nil
}

func checkSortKey(checkedAt time.Time, checkID string) string {
	return checkedAt.UTC().Format(timeLayout) + "#" + checkID
}
