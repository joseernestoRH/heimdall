package dynamodb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/feature/dynamodb/attributevalue"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

const (
	attrIncMonitorID  = "monitorId"
	attrIncSK         = "incidentSk"
	attrIncID         = "incidentId"
	attrIncOpenedAt   = "openedAt"
	attrIncResolvedAt = "resolvedAt"
	attrIncState      = "state"
	attrIncVersion    = "version"

	// Open pointer item: SK fixed so GetOpen is a consistent GetItem.
	openPointerSK = "OPEN"

	attrEvID          = "eventId"
	attrEvMonitorID   = "monitorId"
	attrEvIncidentID  = "incidentId"
	attrEvType        = "type"
	attrEvState       = "state"
	attrEvAttempts    = "attempts"
	attrEvNextAttempt = "nextAttemptAt"
	attrEvPayload     = "payload"
	attrEvLastError   = "lastError"
	attrEvCreatedAt   = "createdAt"
	attrEvUpdatedAt   = "updatedAt"
	attrEvDueBucket   = "dueBucket"
	attrEvDueSK       = "dueSk"

	alertDueIndex  = "deliveryDue-index"
	alertDueBucket = "due"

	timeLayoutInc = "2006-01-02T15:04:05.000000000Z"
)

// IncidentRepository persists incidents and alert outbox events in DynamoDB.
type IncidentRepository struct {
	client         *awsdynamodb.Client
	incidentsTable string
	eventsTable    string
}

var _ ports.IncidentRepository = (*IncidentRepository)(nil)

type incidentItem struct {
	MonitorID  string  `dynamodbav:"monitorId"`
	IncidentSK string  `dynamodbav:"incidentSk"`
	IncidentID string  `dynamodbav:"incidentId"`
	OpenedAt   string  `dynamodbav:"openedAt"`
	ResolvedAt *string `dynamodbav:"resolvedAt,omitempty"`
	State      string  `dynamodbav:"state"`
	Version    int     `dynamodbav:"version"`
}

type openPointerItem struct {
	MonitorID  string `dynamodbav:"monitorId"`
	IncidentSK string `dynamodbav:"incidentSk"`
	IncidentID string `dynamodbav:"incidentId"`
	OpenedAt   string `dynamodbav:"openedAt"`
	Version    int    `dynamodbav:"version"`
	State      string `dynamodbav:"state"`
}

type eventItem struct {
	EventID     string `dynamodbav:"eventId"`
	MonitorID   string `dynamodbav:"monitorId"`
	IncidentID  string `dynamodbav:"incidentId"`
	Type        string `dynamodbav:"type"`
	State       string `dynamodbav:"state"`
	Attempts    int    `dynamodbav:"attempts"`
	NextAttempt string `dynamodbav:"nextAttemptAt"`
	Payload     string `dynamodbav:"payload"`
	LastError   string `dynamodbav:"lastError,omitempty"`
	CreatedAt   string `dynamodbav:"createdAt"`
	UpdatedAt   string `dynamodbav:"updatedAt"`
	DueBucket   string `dynamodbav:"dueBucket,omitempty"`
	DueSK       string `dynamodbav:"dueSk,omitempty"`
}

// NewIncidentRepository constructs the DynamoDB-backed repository.
func NewIncidentRepository(client *awsdynamodb.Client, incidentsTable, eventsTable string) (*IncidentRepository, error) {
	if client == nil {
		return nil, fmt.Errorf("dynamodb client is required")
	}
	incidentsTable = strings.TrimSpace(incidentsTable)
	eventsTable = strings.TrimSpace(eventsTable)
	if incidentsTable == "" || eventsTable == "" {
		return nil, fmt.Errorf("incidents and events table names are required")
	}
	return &IncidentRepository{client: client, incidentsTable: incidentsTable, eventsTable: eventsTable}, nil
}

// ApplyTransition writes the incident change and optional outbox event atomically.
func (r *IncidentRepository) ApplyTransition(ctx context.Context, t ports.IncidentTransition) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var items []types.TransactWriteItem
	switch t.Action {
	case incident.ActionOpen:
		incAV, err := attributevalue.MarshalMap(toIncidentItem(t.Incident))
		if err != nil {
			return err
		}
		ptrAV, err := attributevalue.MarshalMap(openPointerItem{
			MonitorID:  t.Incident.MonitorID,
			IncidentSK: openPointerSK,
			IncidentID: t.Incident.ID,
			OpenedAt:   t.Incident.OpenedAt.UTC().Format(timeLayoutInc),
			Version:    t.Incident.Version,
			State:      string(incident.StateOpen),
		})
		if err != nil {
			return err
		}
		items = append(items,
			types.TransactWriteItem{Put: &types.Put{
				TableName:                aws.String(r.incidentsTable),
				Item:                     incAV,
				ConditionExpression:      aws.String("attribute_not_exists(#sk)"),
				ExpressionAttributeNames: map[string]string{"#sk": attrIncSK},
			}},
			types.TransactWriteItem{Put: &types.Put{
				TableName:                aws.String(r.incidentsTable),
				Item:                     ptrAV,
				ConditionExpression:      aws.String("attribute_not_exists(#sk)"),
				ExpressionAttributeNames: map[string]string{"#sk": attrIncSK},
			}},
		)
	case incident.ActionResolve:
		resolvedAt := ""
		if t.Incident.ResolvedAt != nil {
			resolvedAt = t.Incident.ResolvedAt.UTC().Format(timeLayoutInc)
		}
		items = append(items,
			types.TransactWriteItem{Update: &types.Update{
				TableName: aws.String(r.incidentsTable),
				Key: map[string]types.AttributeValue{
					attrIncMonitorID: &types.AttributeValueMemberS{Value: t.Incident.MonitorID},
					attrIncSK:        &types.AttributeValueMemberS{Value: incident.SortKey(t.Incident.OpenedAt, t.Incident.ID)},
				},
				UpdateExpression:    aws.String("SET #st = :resolved, #ra = :ra, #ver = :newVer"),
				ConditionExpression: aws.String("#st = :open AND #ver = :expVer"),
				ExpressionAttributeNames: map[string]string{
					"#st":  attrIncState,
					"#ra":  attrIncResolvedAt,
					"#ver": attrIncVersion,
				},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":resolved": &types.AttributeValueMemberS{Value: string(incident.StateResolved)},
					":open":     &types.AttributeValueMemberS{Value: string(incident.StateOpen)},
					":ra":       &types.AttributeValueMemberS{Value: resolvedAt},
					":newVer":   &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", t.Incident.Version)},
					":expVer":   &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", t.Incident.Version-1)},
				},
			}},
			types.TransactWriteItem{Delete: &types.Delete{
				TableName: aws.String(r.incidentsTable),
				Key: map[string]types.AttributeValue{
					attrIncMonitorID: &types.AttributeValueMemberS{Value: t.Incident.MonitorID},
					attrIncSK:        &types.AttributeValueMemberS{Value: openPointerSK},
				},
				ConditionExpression: aws.String("#id = :id"),
				ExpressionAttributeNames: map[string]string{
					"#id": attrIncID,
				},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":id": &types.AttributeValueMemberS{Value: t.Incident.ID},
				},
			}},
		)
	default:
		return nil
	}

	if t.Enqueue {
		evAV, err := attributevalue.MarshalMap(toEventItem(t.Event))
		if err != nil {
			return err
		}
		items = append(items, types.TransactWriteItem{Put: &types.Put{
			TableName:                aws.String(r.eventsTable),
			Item:                     evAV,
			ConditionExpression:      aws.String("attribute_not_exists(#id)"),
			ExpressionAttributeNames: map[string]string{"#id": attrEvID},
		}})
	}

	_, err := r.client.TransactWriteItems(ctx, &awsdynamodb.TransactWriteItemsInput{
		TransactItems: items,
	})
	if err != nil {
		var tx *types.TransactionCanceledException
		if errors.As(err, &tx) {
			return ports.ErrConflict
		}
		return fmt.Errorf("apply incident transition: %w", err)
	}
	return nil
}

// GetOpenByMonitor reads the OPEN pointer then the incident row.
func (r *IncidentRepository) GetOpenByMonitor(ctx context.Context, monitorID string) (incident.Incident, error) {
	if err := ctx.Err(); err != nil {
		return incident.Incident{}, err
	}
	monitorID = strings.TrimSpace(monitorID)
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.incidentsTable),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			attrIncMonitorID: &types.AttributeValueMemberS{Value: monitorID},
			attrIncSK:        &types.AttributeValueMemberS{Value: openPointerSK},
		},
	})
	if err != nil {
		return incident.Incident{}, fmt.Errorf("get open pointer: %w", err)
	}
	if len(out.Item) == 0 {
		return incident.Incident{}, ports.ErrNotFound
	}
	var ptr openPointerItem
	if err := attributevalue.UnmarshalMap(out.Item, &ptr); err != nil {
		return incident.Incident{}, err
	}
	openedAt, err := time.Parse(timeLayoutInc, ptr.OpenedAt)
	if err != nil {
		return incident.Incident{}, fmt.Errorf("parse openedAt: %w", err)
	}
	incOut, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.incidentsTable),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			attrIncMonitorID: &types.AttributeValueMemberS{Value: monitorID},
			attrIncSK:        &types.AttributeValueMemberS{Value: incident.SortKey(openedAt, ptr.IncidentID)},
		},
	})
	if err != nil {
		return incident.Incident{}, fmt.Errorf("get open incident: %w", err)
	}
	if len(incOut.Item) == 0 {
		return incident.Incident{}, ports.ErrNotFound
	}
	return fromIncidentItemMap(incOut.Item)
}

// ListDueEvents queries the sparse deliveryDue GSI.
func (r *IncidentRepository) ListDueEvents(ctx context.Context, asOf time.Time, limit int) ([]incident.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	hi := asOf.UTC().Format(timeLayoutInc)
	out, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
		TableName:              aws.String(r.eventsTable),
		IndexName:              aws.String(alertDueIndex),
		KeyConditionExpression: aws.String("#b = :b AND #sk <= :hi"),
		ExpressionAttributeNames: map[string]string{
			"#b":  attrEvDueBucket,
			"#sk": attrEvDueSK,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":b":  &types.AttributeValueMemberS{Value: alertDueBucket},
			":hi": &types.AttributeValueMemberS{Value: hi},
		},
		Limit: aws.Int32(int32(limit)),
	})
	if err != nil {
		return nil, fmt.Errorf("list due events: %w", err)
	}
	events := make([]incident.Event, 0, len(out.Items))
	for _, raw := range out.Items {
		ev, err := fromEventItemMap(raw)
		if err != nil {
			return nil, err
		}
		events = append(events, ev)
	}
	return events, nil
}

// MarkDelivered clears the due GSI attributes and sets delivered.
func (r *IncidentRepository) MarkDelivered(ctx context.Context, eventID string, at time.Time) error {
	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.eventsTable),
		Key: map[string]types.AttributeValue{
			attrEvID: &types.AttributeValueMemberS{Value: eventID},
		},
		UpdateExpression:    aws.String("SET #st = :delivered, #ua = :ua REMOVE #lb, #dueB, #dueSK"),
		ConditionExpression: aws.String("#st = :pending"),
		ExpressionAttributeNames: map[string]string{
			"#st":    attrEvState,
			"#ua":    attrEvUpdatedAt,
			"#lb":    attrEvLastError,
			"#dueB":  attrEvDueBucket,
			"#dueSK": attrEvDueSK,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":delivered": &types.AttributeValueMemberS{Value: string(incident.DeliveryDelivered)},
			":pending":   &types.AttributeValueMemberS{Value: string(incident.DeliveryPending)},
			":ua":        &types.AttributeValueMemberS{Value: at.UTC().Format(timeLayoutInc)},
		},
	})
	return mapConditional(err)
}

// MarkAttempt updates attempts / nextAttempt or dead-letters.
func (r *IncidentRepository) MarkAttempt(ctx context.Context, eventID string, attempts int, nextAttempt time.Time, lastError string, deadLetter bool, at time.Time) error {
	names := map[string]string{
		"#st":  attrEvState,
		"#att": attrEvAttempts,
		"#ua":  attrEvUpdatedAt,
		"#le":  attrEvLastError,
	}
	values := map[string]types.AttributeValue{
		":pending": &types.AttributeValueMemberS{Value: string(incident.DeliveryPending)},
		":att":     &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", attempts)},
		":ua":      &types.AttributeValueMemberS{Value: at.UTC().Format(timeLayoutInc)},
		":le":      &types.AttributeValueMemberS{Value: lastError},
	}
	var update string
	if deadLetter {
		names["#dueB"] = attrEvDueBucket
		names["#dueSK"] = attrEvDueSK
		values[":dl"] = &types.AttributeValueMemberS{Value: string(incident.DeliveryDeadLettered)}
		update = "SET #st = :dl, #att = :att, #ua = :ua, #le = :le REMOVE #dueB, #dueSK"
	} else {
		names["#na"] = attrEvNextAttempt
		names["#dueSK"] = attrEvDueSK
		values[":na"] = &types.AttributeValueMemberS{Value: nextAttempt.UTC().Format(timeLayoutInc)}
		values[":dueSK"] = &types.AttributeValueMemberS{Value: nextAttempt.UTC().Format(timeLayoutInc) + "#" + eventID}
		update = "SET #att = :att, #na = :na, #dueSK = :dueSK, #ua = :ua, #le = :le"
	}
	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.eventsTable),
		Key: map[string]types.AttributeValue{
			attrEvID: &types.AttributeValueMemberS{Value: eventID},
		},
		UpdateExpression:          aws.String(update),
		ConditionExpression:       aws.String("#st = :pending"),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
	})
	return mapConditional(err)
}

// GetEvent loads one outbox event.
func (r *IncidentRepository) GetEvent(ctx context.Context, eventID string) (incident.Event, error) {
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: aws.String(r.eventsTable),
		Key: map[string]types.AttributeValue{
			attrEvID: &types.AttributeValueMemberS{Value: eventID},
		},
	})
	if err != nil {
		return incident.Event{}, err
	}
	if len(out.Item) == 0 {
		return incident.Event{}, ports.ErrNotFound
	}
	return fromEventItemMap(out.Item)
}

func mapConditional(err error) error {
	if err == nil {
		return nil
	}
	var cond *types.ConditionalCheckFailedException
	if errors.As(err, &cond) {
		return ports.ErrConflict
	}
	return err
}

func toIncidentItem(inc incident.Incident) incidentItem {
	item := incidentItem{
		MonitorID:  inc.MonitorID,
		IncidentSK: incident.SortKey(inc.OpenedAt, inc.ID),
		IncidentID: inc.ID,
		OpenedAt:   inc.OpenedAt.UTC().Format(timeLayoutInc),
		State:      string(inc.State),
		Version:    inc.Version,
	}
	if inc.ResolvedAt != nil {
		s := inc.ResolvedAt.UTC().Format(timeLayoutInc)
		item.ResolvedAt = &s
	}
	return item
}

func toEventItem(ev incident.Event) eventItem {
	payload, _ := json.Marshal(ev.Payload)
	item := eventItem{
		EventID:     ev.ID,
		MonitorID:   ev.MonitorID,
		IncidentID:  ev.IncidentID,
		Type:        string(ev.Type),
		State:       string(ev.State),
		Attempts:    ev.Attempts,
		NextAttempt: ev.NextAttempt.UTC().Format(timeLayoutInc),
		Payload:     string(payload),
		LastError:   ev.LastError,
		CreatedAt:   ev.CreatedAt.UTC().Format(timeLayoutInc),
		UpdatedAt:   ev.UpdatedAt.UTC().Format(timeLayoutInc),
	}
	if ev.State == incident.DeliveryPending {
		item.DueBucket = alertDueBucket
		item.DueSK = ev.NextAttempt.UTC().Format(timeLayoutInc) + "#" + ev.ID
	}
	return item
}

func fromIncidentItemMap(m map[string]types.AttributeValue) (incident.Incident, error) {
	var item incidentItem
	if err := attributevalue.UnmarshalMap(m, &item); err != nil {
		return incident.Incident{}, err
	}
	openedAt, err := time.Parse(timeLayoutInc, item.OpenedAt)
	if err != nil {
		return incident.Incident{}, err
	}
	inc := incident.Incident{
		ID:        item.IncidentID,
		MonitorID: item.MonitorID,
		OpenedAt:  openedAt,
		State:     incident.State(item.State),
		Version:   item.Version,
	}
	if item.ResolvedAt != nil && *item.ResolvedAt != "" {
		ra, err := time.Parse(timeLayoutInc, *item.ResolvedAt)
		if err != nil {
			return incident.Incident{}, err
		}
		inc.ResolvedAt = &ra
	}
	return inc, nil
}

func fromEventItemMap(m map[string]types.AttributeValue) (incident.Event, error) {
	var item eventItem
	if err := attributevalue.UnmarshalMap(m, &item); err != nil {
		return incident.Event{}, err
	}
	next, err := time.Parse(timeLayoutInc, item.NextAttempt)
	if err != nil {
		return incident.Event{}, err
	}
	created, err := time.Parse(timeLayoutInc, item.CreatedAt)
	if err != nil {
		return incident.Event{}, err
	}
	updated, err := time.Parse(timeLayoutInc, item.UpdatedAt)
	if err != nil {
		return incident.Event{}, err
	}
	var payload incident.Payload
	if item.Payload != "" {
		_ = json.Unmarshal([]byte(item.Payload), &payload)
	}
	return incident.Event{
		ID:          item.EventID,
		MonitorID:   item.MonitorID,
		IncidentID:  item.IncidentID,
		Type:        incident.EventType(item.Type),
		State:       incident.DeliveryState(item.State),
		Attempts:    item.Attempts,
		NextAttempt: next,
		Payload:     payload,
		LastError:   item.LastError,
		CreatedAt:   created,
		UpdatedAt:   updated,
	}, nil
}
