package dynamodb

import (
	"context"
	"encoding/base64"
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

	// listQueryPageCap bounds how many DynamoDB items we read while skipping
	// logically expired rows so expired items cannot consume the full caller limit.
	listQueryPageCap  = 100
	listQueryMaxPages = 5
)

// CheckRepository persists check outcomes in DynamoDB.
//
// Primary sort key is derived from ScheduledAt + stable check ID so replaying the
// same scheduled attempt (even with a different CheckedAt) is idempotent.
// ListByMonitor orders by ScheduledAt descending; CheckedAt is informational only.
// History for deleted monitors is retained until TTL deletes the items.
type CheckRepository struct {
	client    *awsdynamodb.Client
	tableName string
	now       func() time.Time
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
	return &CheckRepository{client: client, tableName: tableName, now: time.Now}, nil
}

// Put inserts a check when checkSk is unused (idempotent on conflict).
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
			return nil // idempotent replay of same scheduled check
		}
		return fmt.Errorf("put check: %w", err)
	}
	return nil
}

// ListByMonitor returns non-expired checks newest-ScheduledAt-first.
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

	now := r.now().UTC()
	recs := make([]check.Record, 0, limit)
	var startKey map[string]types.AttributeValue
	for page := 0; page < listQueryMaxPages && len(recs) < limit; page++ {
		out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
			TableName:              aws.String(r.tableName),
			KeyConditionExpression: aws.String("#mid = :mid"),
			ExpressionAttributeNames: map[string]string{
				"#mid": attrCheckMonitorID,
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":mid": &types.AttributeValueMemberS{Value: monitorID},
			},
			ScanIndexForward:  aws.Bool(false),
			Limit:             aws.Int32(int32(listQueryPageCap)),
			ExclusiveStartKey: startKey,
		})
		if err != nil {
			return nil, fmt.Errorf("list checks: %w", err)
		}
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
			if len(recs) >= limit {
				break
			}
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}
	return recs, nil
}

// ListPage queries one monitor partition with checkSk BETWEEN the range bounds,
// newest first. Logically expired items are skipped and the page is refilled
// within a bounded number of reads. The cursor encodes the last consumed checkSk.
func (r *CheckRepository) ListPage(ctx context.Context, monitorID string, q ports.CheckQuery) (ports.CheckPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.CheckPage{}, err
	}
	monitorID = strings.TrimSpace(monitorID)
	if monitorID == "" {
		return ports.CheckPage{}, fmt.Errorf("monitorID must not be empty")
	}
	limit := q.Limit
	if limit <= 0 {
		limit = ports.DefaultCheckPageLimit
	}
	if limit > ports.MaxCheckPageLimit {
		limit = ports.MaxCheckPageLimit
	}
	lo, hi := checkRangeBounds(q.From, q.To)

	var startKey map[string]types.AttributeValue
	if q.Cursor != "" {
		sk, err := decodeCheckCursor(q.Cursor)
		if err != nil || sk < lo || sk > hi {
			return ports.CheckPage{}, ports.ErrInvalidCursor
		}
		startKey = map[string]types.AttributeValue{
			attrCheckMonitorID: &types.AttributeValueMemberS{Value: monitorID},
			attrCheckSK:        &types.AttributeValueMemberS{Value: sk},
		}
	}

	now := r.now().UTC()
	page := ports.CheckPage{Items: make([]check.Record, 0, limit)}
	resumeSK := ""
	more := false
	for read := 0; read < listQueryMaxPages; read++ {
		out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
			TableName:              aws.String(r.tableName),
			KeyConditionExpression: aws.String("#mid = :mid AND #sk BETWEEN :lo AND :hi"),
			ExpressionAttributeNames: map[string]string{
				"#mid": attrCheckMonitorID,
				"#sk":  attrCheckSK,
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":mid": &types.AttributeValueMemberS{Value: monitorID},
				":lo":  &types.AttributeValueMemberS{Value: lo},
				":hi":  &types.AttributeValueMemberS{Value: hi},
			},
			ScanIndexForward:  aws.Bool(false),
			Limit:             aws.Int32(int32(listQueryPageCap)),
			ExclusiveStartKey: startKey,
		})
		if err != nil {
			return ports.CheckPage{}, fmt.Errorf("list check page: %w", err)
		}
		stoppedEarly := false
		for i, raw := range out.Items {
			var item checkItem
			if err := attributevalue.UnmarshalMap(raw, &item); err != nil {
				return ports.CheckPage{}, fmt.Errorf("unmarshal check: %w", err)
			}
			rec, err := fromCheckItem(item)
			if err != nil {
				return ports.CheckPage{}, err
			}
			resumeSK = item.CheckSK
			if rec.ExpiresAt.IsZero() || rec.ExpiresAt.After(now) {
				page.Items = append(page.Items, rec)
			}
			if len(page.Items) == limit {
				stoppedEarly = i < len(out.Items)-1
				break
			}
		}
		more = stoppedEarly || len(out.LastEvaluatedKey) > 0
		if len(page.Items) == limit || len(out.LastEvaluatedKey) == 0 {
			break
		}
		startKey = out.LastEvaluatedKey
	}
	if more && resumeSK != "" {
		page.NextCursor = encodeCheckCursor(resumeSK)
	}
	return page, nil
}

// checkRangeBounds returns inclusive checkSk bounds for ScheduledAt in [from, to].
// "~" sorts after every character used in check IDs.
func checkRangeBounds(from, to time.Time) (string, string) {
	return from.UTC().Format(timeLayout), to.UTC().Format(timeLayout) + "#~"
}

func encodeCheckCursor(sk string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(sk))
}

func decodeCheckCursor(raw string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}
	sk := string(b)
	at, _, ok := strings.Cut(sk, "#")
	if !ok {
		return "", ports.ErrInvalidCursor
	}
	if _, err := time.Parse(timeLayout, at); err != nil {
		return "", ports.ErrInvalidCursor
	}
	return sk, nil
}

func toCheckItem(rec check.Record) checkItem {
	return checkItem{
		MonitorID:     rec.MonitorID,
		CheckSK:       checkSortKey(rec.ScheduledAt, rec.ID),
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

// checkSortKey uses ScheduledAt (not CheckedAt) so idempotent replays share one item.
func checkSortKey(scheduledAt time.Time, checkID string) string {
	return scheduledAt.UTC().Format(timeLayout) + "#" + checkID
}
