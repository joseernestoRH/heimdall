package dynamodb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// MonitorRepository persists monitors in DynamoDB.
type MonitorRepository struct {
	client    *awsdynamodb.Client
	tableName string
}

var _ ports.MonitorRepository = (*MonitorRepository)(nil)

type listCursor struct {
	OwnerCreatedSK string `json:"ownerCreatedSk"`
}

// NewMonitorRepository constructs a DynamoDB-backed monitor repository.
func NewMonitorRepository(client *awsdynamodb.Client, tableName string) (*MonitorRepository, error) {
	if client == nil {
		return nil, fmt.Errorf("dynamodb client is required")
	}
	tableName = strings.TrimSpace(tableName)
	if tableName == "" {
		return nil, fmt.Errorf("table name must not be empty")
	}
	return &MonitorRepository{client: client, tableName: tableName}, nil
}

// Create inserts a monitor when the ID does not already exist.
func (r *MonitorRepository) Create(ctx context.Context, m monitor.Monitor) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	item, err := marshalItem(m)
	if err != nil {
		return fmt.Errorf("marshal monitor: %w", err)
	}

	_, err = r.client.PutItem(ctx, &awsdynamodb.PutItemInput{
		TableName:           aws.String(r.tableName),
		Item:                item,
		ConditionExpression: aws.String("attribute_not_exists(#id)"),
		ExpressionAttributeNames: map[string]string{
			"#id": attrMonitorID,
		},
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return ports.ErrConflict
		}
		return fmt.Errorf("put monitor: %w", err)
	}
	return nil
}

// GetByID loads a monitor by primary key using a strongly consistent read.
func (r *MonitorRepository) GetByID(ctx context.Context, id string) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return monitor.Monitor{}, ports.ErrNotFound
	}

	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.tableName),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			attrMonitorID: &types.AttributeValueMemberS{Value: id},
		},
	})
	if err != nil {
		return monitor.Monitor{}, fmt.Errorf("get monitor: %w", err)
	}
	if out.Item == nil || len(out.Item) == 0 {
		return monitor.Monitor{}, ports.ErrNotFound
	}

	m, err := unmarshalItem(out.Item)
	if err != nil {
		return monitor.Monitor{}, fmt.Errorf("unmarshal monitor: %w", err)
	}
	return m, nil
}

// Update replaces monitor attributes when m.Version matches the stored version.
func (r *MonitorRepository) Update(ctx context.Context, m monitor.Monitor) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	newVersion := m.Version + 1
	created := m.CreatedAt.UTC().Format(timeLayout)

	names := map[string]string{
		"#id":              attrMonitorID,
		"#ownerId":         attrOwnerID,
		"#name":            attrName,
		"#url":             attrURL,
		"#intervalSeconds": attrIntervalSeconds,
		"#timeoutSeconds":  attrTimeoutSeconds,
		"#enabled":         attrEnabled,
		"#version":         attrVersion,
		"#createdAt":       attrCreatedAt,
		"#updatedAt":       attrUpdatedAt,
		"#nextCheckAt":     attrNextCheckAt,
		"#dueBucket":       attrDueBucket,
		"#dueSk":           attrDueSK,
	}
	values := map[string]types.AttributeValue{
		":expected":        versionAttr(m.Version),
		":ownerId":         &types.AttributeValueMemberS{Value: m.OwnerID},
		":createdAt":       &types.AttributeValueMemberS{Value: created},
		":name":            &types.AttributeValueMemberS{Value: m.Name},
		":url":             &types.AttributeValueMemberS{Value: m.URL},
		":intervalSeconds": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", int64(m.Interval/time.Second))},
		":timeoutSeconds":  &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", int64(m.Timeout/time.Second))},
		":enabled":         &types.AttributeValueMemberBOOL{Value: m.Enabled},
		":newVersion":      versionAttr(newVersion),
		":updatedAt":       &types.AttributeValueMemberS{Value: m.UpdatedAt.UTC().Format(timeLayout)},
	}

	updateExpr := "SET #name = :name, #url = :url, " +
		"#intervalSeconds = :intervalSeconds, #timeoutSeconds = :timeoutSeconds, " +
		"#enabled = :enabled, #version = :newVersion, #updatedAt = :updatedAt"
	if m.Enabled && !m.NextCheckAt.IsZero() {
		// Preserve an existing schedule (scheduler claim) so stale CRUD cannot rewind it.
		next := m.NextCheckAt.UTC().Format(timeLayout)
		values[":nextCheckAt"] = &types.AttributeValueMemberS{Value: next}
		values[":dueBucket"] = &types.AttributeValueMemberS{Value: dueBucketValue}
		values[":dueSk"] = &types.AttributeValueMemberS{Value: dueSortKey(m.NextCheckAt, m.ID)}
		updateExpr += ", #nextCheckAt = if_not_exists(#nextCheckAt, :nextCheckAt)" +
			", #dueBucket = if_not_exists(#dueBucket, :dueBucket)" +
			", #dueSk = if_not_exists(#dueSk, :dueSk)"
	} else {
		updateExpr += " REMOVE #nextCheckAt, #dueBucket, #dueSk"
	}

	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			attrMonitorID: &types.AttributeValueMemberS{Value: m.ID},
		},
		ConditionExpression: aws.String(
			"attribute_exists(#id) AND #version = :expected AND #ownerId = :ownerId AND #createdAt = :createdAt",
		),
		UpdateExpression:                    aws.String(updateExpr),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		ExpressionAttributeNames:            names,
		ExpressionAttributeValues:           values,
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			if len(cond.Item) == 0 {
				return ports.ErrNotFound
			}
			return ports.ErrConflict
		}
		return fmt.Errorf("update monitor: %w", err)
	}
	return nil
}

// Delete removes a monitor when expectedVersion matches the stored version.
func (r *MonitorRepository) Delete(ctx context.Context, id string, expectedVersion int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ports.ErrNotFound
	}

	_, err := r.client.DeleteItem(ctx, &awsdynamodb.DeleteItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			attrMonitorID: &types.AttributeValueMemberS{Value: id},
		},
		ConditionExpression:                 aws.String("attribute_exists(#id) AND #version = :expected"),
		ReturnValuesOnConditionCheckFailure: types.ReturnValuesOnConditionCheckFailureAllOld,
		ExpressionAttributeNames: map[string]string{
			"#id":      attrMonitorID,
			"#version": attrVersion,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":expected": versionAttr(expectedVersion),
		},
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			if len(cond.Item) == 0 {
				return ports.ErrNotFound
			}
			return ports.ErrConflict
		}
		return fmt.Errorf("delete monitor: %w", err)
	}
	return nil
}

// ListByOwner queries the owner GSI with opaque cursor pagination.
func (r *MonitorRepository) ListByOwner(ctx context.Context, ownerID string, limit int, cursor string) (ports.MonitorListPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.MonitorListPage{}, err
	}

	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" {
		return ports.MonitorListPage{}, fmt.Errorf("ownerID must not be empty")
	}
	limit = normalizeLimit(limit)

	input := &awsdynamodb.QueryInput{
		TableName:              aws.String(r.tableName),
		IndexName:              aws.String(ownerCreatedAtIndex),
		KeyConditionExpression: aws.String("#ownerId = :ownerId"),
		ExpressionAttributeNames: map[string]string{
			"#ownerId": attrOwnerID,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":ownerId": &types.AttributeValueMemberS{Value: ownerID},
		},
		Limit: aws.Int32(int32(limit)),
	}

	if cursor != "" {
		decoded, err := decodeListCursor(cursor)
		if err != nil {
			return ports.MonitorListPage{}, err
		}
		input.ExclusiveStartKey = map[string]types.AttributeValue{
			attrMonitorID:      &types.AttributeValueMemberS{Value: monitorIDFromOwnerSK(decoded.OwnerCreatedSK)},
			attrOwnerID:        &types.AttributeValueMemberS{Value: ownerID},
			attrOwnerCreatedSK: &types.AttributeValueMemberS{Value: decoded.OwnerCreatedSK},
		}
	}

	out, err := r.client.Query(ctx, input)
	if err != nil {
		return ports.MonitorListPage{}, fmt.Errorf("list monitors by owner: %w", err)
	}

	page := ports.MonitorListPage{Items: make([]monitor.Monitor, 0, len(out.Items))}
	for _, raw := range out.Items {
		m, err := unmarshalItem(raw)
		if err != nil {
			return ports.MonitorListPage{}, fmt.Errorf("unmarshal listed monitor: %w", err)
		}
		page.Items = append(page.Items, m)
	}

	if len(out.LastEvaluatedKey) > 0 {
		skAttr, ok := out.LastEvaluatedKey[attrOwnerCreatedSK].(*types.AttributeValueMemberS)
		if !ok || skAttr.Value == "" {
			return ports.MonitorListPage{}, fmt.Errorf("list monitors by owner: missing ownerCreatedSk in LastEvaluatedKey")
		}
		page.NextCursor = encodeListCursor(listCursor{OwnerCreatedSK: skAttr.Value})
	}

	return page, nil
}

// ListDue queries the sparse due GSI for enabled monitors with nextCheckAt <= asOf.
func (r *MonitorRepository) ListDue(ctx context.Context, asOf time.Time, limit int) ([]monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = ports.DefaultMonitorListLimit
	}
	asOf = asOf.UTC()
	// Upper bound SK prefix for all due times at or before asOf (monitorId suffix sorts after time).
	upper := asOf.Format(timeLayout) + "#~"

	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.tableName),
		IndexName:              aws.String(dueNextCheckAtIndex),
		KeyConditionExpression: aws.String("#dueBucket = :bucket AND #dueSk <= :upper"),
		ExpressionAttributeNames: map[string]string{
			"#dueBucket": attrDueBucket,
			"#dueSk":     attrDueSK,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":bucket": &types.AttributeValueMemberS{Value: dueBucketValue},
			":upper":  &types.AttributeValueMemberS{Value: upper},
		},
		Limit: aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, fmt.Errorf("list due monitors: %w", err)
	}

	items := make([]monitor.Monitor, 0, len(out.Items))
	for _, raw := range out.Items {
		m, err := unmarshalItem(raw)
		if err != nil {
			return nil, fmt.Errorf("unmarshal due monitor: %w", err)
		}
		items = append(items, m)
	}
	return items, nil
}

// ClaimDue conditionally advances nextCheckAt when enabled, due, and version match.
// Configuration Version is not incremented. Returns ALL_OLD for authoritative probing.
func (r *MonitorRepository) ClaimDue(ctx context.Context, id string, expectedDue, nextDue time.Time, expectedVersion int) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return monitor.Monitor{}, ports.ErrNotFound
	}
	expected := expectedDue.UTC().Format(timeLayout)
	next := nextDue.UTC().Format(timeLayout)
	dueSK := dueSortKey(nextDue, id)

	out, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.tableName),
		Key: map[string]types.AttributeValue{
			attrMonitorID: &types.AttributeValueMemberS{Value: id},
		},
		ConditionExpression: aws.String(
			"attribute_exists(#id) AND #enabled = :true AND #nextCheckAt = :expected AND #version = :expectedVersion",
		),
		UpdateExpression: aws.String(
			"SET #nextCheckAt = :next, #dueBucket = :bucket, #dueSk = :dueSk, #updatedAt = :updatedAt",
		),
		ReturnValues: types.ReturnValueAllOld,
		ExpressionAttributeNames: map[string]string{
			"#id":          attrMonitorID,
			"#enabled":     attrEnabled,
			"#nextCheckAt": attrNextCheckAt,
			"#dueBucket":   attrDueBucket,
			"#dueSk":       attrDueSK,
			"#updatedAt":   attrUpdatedAt,
			"#version":     attrVersion,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":true":            &types.AttributeValueMemberBOOL{Value: true},
			":expected":        &types.AttributeValueMemberS{Value: expected},
			":expectedVersion": versionAttr(expectedVersion),
			":next":            &types.AttributeValueMemberS{Value: next},
			":bucket":          &types.AttributeValueMemberS{Value: dueBucketValue},
			":dueSk":           &types.AttributeValueMemberS{Value: dueSK},
			":updatedAt":       &types.AttributeValueMemberS{Value: time.Now().UTC().Format(timeLayout)},
		},
	})
	if err != nil {
		var cond *types.ConditionalCheckFailedException
		if errors.As(err, &cond) {
			return monitor.Monitor{}, ports.ErrConflict
		}
		return monitor.Monitor{}, fmt.Errorf("claim due: %w", err)
	}
	if len(out.Attributes) == 0 {
		return monitor.Monitor{}, ports.ErrNotFound
	}
	claimed, err := unmarshalItem(out.Attributes)
	if err != nil {
		return monitor.Monitor{}, fmt.Errorf("unmarshal claimed monitor: %w", err)
	}
	return claimed, nil
}

// ReconcileMissingSchedules backfills one Scan page of enabled monitors missing nextCheckAt.
// Pass NextCursor from the previous page until it is empty. Startup/migration only.
func (r *MonitorRepository) ReconcileMissingSchedules(ctx context.Context, now time.Time, cursor string, limit int) (ports.ScheduleReconcilePage, error) {
	if err := ctx.Err(); err != nil {
		return ports.ScheduleReconcilePage{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	now = now.UTC()
	next := now.Format(timeLayout)

	var startKey map[string]types.AttributeValue
	if cursor != "" {
		id, err := decodeReconcileCursor(cursor)
		if err != nil {
			return ports.ScheduleReconcilePage{}, err
		}
		startKey = map[string]types.AttributeValue{
			attrMonitorID: &types.AttributeValueMemberS{Value: id},
		}
	}

	out, err := r.client.Scan(ctx, &awsdynamodb.ScanInput{
		TableName: aws.String(r.tableName),
		// Evaluate all items in the page; filter in application so Examined reflects scan work.
		ExclusiveStartKey: startKey,
		Limit:             aws.Int32(int32(limit)),
	})
	if err != nil {
		return ports.ScheduleReconcilePage{}, fmt.Errorf("reconcile scan: %w", err)
	}

	page := ports.ScheduleReconcilePage{Examined: len(out.Items)}
	for _, raw := range out.Items {
		m, err := unmarshalItem(raw)
		if err != nil {
			return page, fmt.Errorf("reconcile decode: %w", err)
		}
		if !m.Enabled || !m.NextCheckAt.IsZero() {
			continue
		}
		dueSK := dueSortKey(now, m.ID)
		_, err = r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
			TableName: aws.String(r.tableName),
			Key: map[string]types.AttributeValue{
				attrMonitorID: &types.AttributeValueMemberS{Value: m.ID},
			},
			ConditionExpression: aws.String(
				"attribute_exists(#id) AND #enabled = :true AND attribute_not_exists(#nextCheckAt)",
			),
			UpdateExpression: aws.String(
				"SET #nextCheckAt = :next, #dueBucket = :bucket, #dueSk = :dueSk",
			),
			ExpressionAttributeNames: map[string]string{
				"#id":          attrMonitorID,
				"#enabled":     attrEnabled,
				"#nextCheckAt": attrNextCheckAt,
				"#dueBucket":   attrDueBucket,
				"#dueSk":       attrDueSK,
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":true":   &types.AttributeValueMemberBOOL{Value: true},
				":next":   &types.AttributeValueMemberS{Value: next},
				":bucket": &types.AttributeValueMemberS{Value: dueBucketValue},
				":dueSk":  &types.AttributeValueMemberS{Value: dueSK},
			},
		})
		if err != nil {
			var cond *types.ConditionalCheckFailedException
			if errors.As(err, &cond) {
				page.Conflicts++
				continue
			}
			return page, fmt.Errorf("reconcile update %s: %w", m.ID, err)
		}
		page.Updated++
	}
	if len(out.LastEvaluatedKey) > 0 {
		idAttr, ok := out.LastEvaluatedKey[attrMonitorID].(*types.AttributeValueMemberS)
		if !ok || strings.TrimSpace(idAttr.Value) == "" {
			return page, fmt.Errorf("reconcile scan: missing monitorId in LastEvaluatedKey")
		}
		page.NextCursor = encodeReconcileCursor(idAttr.Value)
	}
	return page, nil
}

// ListMonitorIDs returns one Scan page projecting only the monitor ID. Each
// call reads at most limit items, so a sweep is bounded per call and resumable.
func (r *MonitorRepository) ListMonitorIDs(ctx context.Context, cursor string, limit int) (ports.MonitorIDPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.MonitorIDPage{}, err
	}
	if limit <= 0 || limit > ports.MaxMonitorIDPageLimit {
		limit = min(max(limit, 50), ports.MaxMonitorIDPageLimit)
	}
	var startKey map[string]types.AttributeValue
	if cursor != "" {
		id, err := decodeReconcileCursor(cursor)
		if err != nil {
			return ports.MonitorIDPage{}, err
		}
		startKey = map[string]types.AttributeValue{
			attrMonitorID: &types.AttributeValueMemberS{Value: id},
		}
	}
	out, err := r.client.Scan(ctx, &awsdynamodb.ScanInput{
		TableName:                aws.String(r.tableName),
		ProjectionExpression:     aws.String("#id"),
		ExpressionAttributeNames: map[string]string{"#id": attrMonitorID},
		ExclusiveStartKey:        startKey,
		Limit:                    aws.Int32(int32(limit)),
	})
	if err != nil {
		return ports.MonitorIDPage{}, fmt.Errorf("list monitor ids: %w", err)
	}
	page := ports.MonitorIDPage{IDs: make([]string, 0, len(out.Items))}
	for _, raw := range out.Items {
		v, ok := raw[attrMonitorID].(*types.AttributeValueMemberS)
		if !ok || v.Value == "" {
			return ports.MonitorIDPage{}, fmt.Errorf("list monitor ids: item without %s", attrMonitorID)
		}
		page.IDs = append(page.IDs, v.Value)
	}
	if last, ok := out.LastEvaluatedKey[attrMonitorID].(*types.AttributeValueMemberS); ok && last.Value != "" {
		page.NextCursor = encodeReconcileCursor(last.Value)
	}
	return page, nil
}

func encodeReconcileCursor(monitorID string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(monitorID))
}

func decodeReconcileCursor(raw string) (string, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", fmt.Errorf("invalid reconcile cursor: %w", err)
	}
	id := strings.TrimSpace(string(decoded))
	if id == "" {
		return "", fmt.Errorf("invalid reconcile cursor: empty")
	}
	return id, nil
}

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return ports.DefaultMonitorListLimit
	}
	if limit > ports.MaxMonitorListLimit {
		return ports.MaxMonitorListLimit
	}
	return limit
}

func encodeListCursor(c listCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeListCursor(raw string) (listCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return listCursor{}, fmt.Errorf("invalid list cursor: %w", err)
	}
	var c listCursor
	if err := json.Unmarshal(decoded, &c); err != nil {
		return listCursor{}, fmt.Errorf("invalid list cursor: %w", err)
	}
	if c.OwnerCreatedSK == "" {
		return listCursor{}, fmt.Errorf("invalid list cursor: missing ownerCreatedSk")
	}
	return c, nil
}

func monitorIDFromOwnerSK(sk string) string {
	if i := strings.LastIndex(sk, "#"); i >= 0 && i+1 < len(sk) {
		return sk[i+1:]
	}
	return sk
}
