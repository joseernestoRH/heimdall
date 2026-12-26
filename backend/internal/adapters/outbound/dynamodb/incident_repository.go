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
	// Only incident rows carry owner attributes, so the OPEN pointer and
	// TRACKER items never appear in the owner indexes (sparse GSIs).
	attrIncOwnerID     = "ownerId"
	attrIncOpenOwnerID = "openOwnerId"

	incidentOwnerIndex     = "ownerOpenedAt-index"
	incidentOpenOwnerIndex = "ownerOpen-index"

	// Open pointer item: SK fixed so GetOpen is a consistent GetItem.
	openPointerSK = "OPEN"
	// Evaluation checkpoint item, one per monitor.
	trackerSK = "TRACKER"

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

	alertDueIndex = "deliveryDue-index"
)

func trackerSKFor(loc string) string {
	if loc == "" || loc == "public" {
		return trackerSK
	}
	return trackerSK + "#" + loc
}

func openSKFor(loc string) string {
	if loc == "" || loc == "public" {
		return openPointerSK
	}
	return openPointerSK + "#" + loc
}

const (
	alertDueBucket = "due"

	timeLayoutInc = "2006-01-02T15:04:05.000000000Z"
)

// IncidentRepository persists incidents and alert outbox events in DynamoDB.
type IncidentRepository struct {
	client               *awsdynamodb.Client
	incidentsTable       string
	eventsTable          string
	monitorOwner         MonitorOwnerFunc // optional; used by owner-attribute backfill
	ownerReconcileDryRun bool
}

var _ ports.IncidentRepository = (*IncidentRepository)(nil)

type incidentItem struct {
	MonitorID   string  `dynamodbav:"monitorId"`
	IncidentSK  string  `dynamodbav:"incidentSk"`
	IncidentID  string  `dynamodbav:"incidentId"`
	LocationID  string  `dynamodbav:"locationId,omitempty"`
	OwnerID     string  `dynamodbav:"ownerId,omitempty"`
	OpenOwnerID string  `dynamodbav:"openOwnerId,omitempty"`
	OpenedAt    string  `dynamodbav:"openedAt"`
	ResolvedAt  *string `dynamodbav:"resolvedAt,omitempty"`
	State       string  `dynamodbav:"state"`
	Version     int     `dynamodbav:"version"`
}

type openPointerItem struct {
	MonitorID  string `dynamodbav:"monitorId"`
	IncidentSK string `dynamodbav:"incidentSk"`
	IncidentID string `dynamodbav:"incidentId"`
	OpenedAt   string `dynamodbav:"openedAt"`
	Version    int    `dynamodbav:"version"`
	State      string `dynamodbav:"state"`
}

type trackerItem struct {
	MonitorID   string `dynamodbav:"monitorId"`
	IncidentSK  string `dynamodbav:"incidentSk"`
	LastCheckSK string `dynamodbav:"lastCheckSk,omitempty"`
	LastCheckAt string `dynamodbav:"lastCheckAt,omitempty"`
	Failures    int    `dynamodbav:"failures"`
	Successes   int    `dynamodbav:"successes"`
	Version     int    `dynamodbav:"version"`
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
	Destination string `dynamodbav:"destination,omitempty"`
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

// ApplyTransition writes the checkpoint, incident change and optional outbox
// event in one transaction.
func (r *IncidentRepository) ApplyTransition(ctx context.Context, t ports.IncidentTransition) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	scope := strings.TrimSpace(t.Tracker.MonitorID)
	realID, loc := incident.SplitLocationScope(scope)
	t.Incident.MonitorID = realID
	if t.Incident.LocationID == "" {
		t.Incident.LocationID = loc
	}
	trackerPut, err := r.trackerPut(t.Tracker, t.ExpectedTrackerVersion)
	if err != nil {
		return err
	}
	items := []types.TransactWriteItem{{Put: trackerPut}}
	switch t.Action {
	case incident.ActionNone:
	case incident.ActionOpen:
		incAV, err := attributevalue.MarshalMap(toIncidentItem(t.Incident))
		if err != nil {
			return err
		}
		ptrAV, err := attributevalue.MarshalMap(openPointerItem{
			MonitorID:  realID,
			IncidentSK: openSKFor(loc),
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
		ownerID := strings.TrimSpace(t.Incident.OwnerID)
		if ownerID == "" {
			return fmt.Errorf("resolve requires incident owner id")
		}
		// Always SET ownerId so pre-T009 rows (missing owner attributes) join
		// ownerOpenedAt-index on resolve; REMOVE openOwnerId for the open GSI.
		items = append(items,
			types.TransactWriteItem{Update: &types.Update{
				TableName: aws.String(r.incidentsTable),
				Key: map[string]types.AttributeValue{
					attrIncMonitorID: &types.AttributeValueMemberS{Value: realID},
					attrIncSK:        &types.AttributeValueMemberS{Value: incident.SortKey(t.Incident.OpenedAt, t.Incident.ID)},
				},
				UpdateExpression:    aws.String("SET #st = :resolved, #ra = :ra, #ver = :newVer, #owner = :owner REMOVE #oo"),
				ConditionExpression: aws.String("#st = :open AND #ver = :expVer"),
				ExpressionAttributeNames: map[string]string{
					"#st":    attrIncState,
					"#ra":    attrIncResolvedAt,
					"#ver":   attrIncVersion,
					"#oo":    attrIncOpenOwnerID,
					"#owner": attrIncOwnerID,
				},
				ExpressionAttributeValues: map[string]types.AttributeValue{
					":resolved": &types.AttributeValueMemberS{Value: string(incident.StateResolved)},
					":open":     &types.AttributeValueMemberS{Value: string(incident.StateOpen)},
					":ra":       &types.AttributeValueMemberS{Value: resolvedAt},
					":newVer":   &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", t.Incident.Version)},
					":expVer":   &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", t.Incident.Version-1)},
					":owner":    &types.AttributeValueMemberS{Value: ownerID},
				},
			}},
			types.TransactWriteItem{Delete: &types.Delete{
				TableName: aws.String(r.incidentsTable),
				Key: map[string]types.AttributeValue{
					attrIncMonitorID: &types.AttributeValueMemberS{Value: realID},
					attrIncSK:        &types.AttributeValueMemberS{Value: openSKFor(loc)},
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
		return fmt.Errorf("unknown incident action %q", t.Action)
	}

	if t.Action != incident.ActionNone && t.Enqueue {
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

	_, err = r.client.TransactWriteItems(ctx, &awsdynamodb.TransactWriteItemsInput{
		TransactItems: items,
	})
	return classifyTransactionError(err)
}

func (r *IncidentRepository) trackerPut(tr incident.Tracker, expectedVersion int) (*types.Put, error) {
	scope := strings.TrimSpace(tr.MonitorID)
	if scope == "" {
		return nil, fmt.Errorf("tracker monitor id must not be empty")
	}
	realID, loc := incident.SplitLocationScope(scope)
	item := trackerItem{
		MonitorID:   realID,
		IncidentSK:  trackerSKFor(loc),
		LastCheckSK: tr.LastCheckSK,
		Failures:    tr.Failures,
		Successes:   tr.Successes,
		Version:     expectedVersion + 1,
	}
	if !tr.LastCheckAt.IsZero() {
		item.LastCheckAt = tr.LastCheckAt.UTC().Format(timeLayoutInc)
	}
	av, err := attributevalue.MarshalMap(item)
	if err != nil {
		return nil, err
	}
	put := &types.Put{
		TableName: aws.String(r.incidentsTable),
		Item:      av,
	}
	if expectedVersion == 0 {
		put.ConditionExpression = aws.String("attribute_not_exists(#sk)")
		put.ExpressionAttributeNames = map[string]string{"#sk": attrIncSK}
	} else {
		put.ConditionExpression = aws.String("#ver = :exp")
		put.ExpressionAttributeNames = map[string]string{"#ver": attrIncVersion}
		put.ExpressionAttributeValues = map[string]types.AttributeValue{
			":exp": &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", expectedVersion)},
		}
	}
	return put, nil
}

// classifyTransactionError maps a cancellation to ErrConflict only when every
// failing item failed its condition. Contention (TransactionConflict),
// throttling, capacity and validation reasons are infrastructure errors and
// are returned wrapped so callers retry instead of silently dropping work.
func classifyTransactionError(err error) error {
	if err == nil {
		return nil
	}
	var tx *types.TransactionCanceledException
	if errors.As(err, &tx) {
		conditional := false
		for _, reason := range tx.CancellationReasons {
			code := aws.ToString(reason.Code)
			switch code {
			case "", "None":
			case "ConditionalCheckFailed":
				conditional = true
			default:
				return fmt.Errorf("apply incident transition: canceled (%s): %w", code, err)
			}
		}
		if conditional {
			return ports.ErrConflict
		}
	}
	return fmt.Errorf("apply incident transition: %w", err)
}

// GetTracker reads the checkpoint with a strongly consistent GetItem.
func (r *IncidentRepository) GetTracker(ctx context.Context, monitorID string) (incident.Tracker, error) {
	if err := ctx.Err(); err != nil {
		return incident.Tracker{}, err
	}
	monitorID = strings.TrimSpace(monitorID)
	realID, loc := incident.SplitLocationScope(monitorID)
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.incidentsTable),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			attrIncMonitorID: &types.AttributeValueMemberS{Value: realID},
			attrIncSK:        &types.AttributeValueMemberS{Value: trackerSKFor(loc)},
		},
	})
	if err != nil {
		return incident.Tracker{}, fmt.Errorf("get incident tracker: %w", err)
	}
	if len(out.Item) == 0 {
		return incident.NewTracker(monitorID), nil
	}
	var item trackerItem
	if err := attributevalue.UnmarshalMap(out.Item, &item); err != nil {
		return incident.Tracker{}, err
	}
	tr := incident.Tracker{
		MonitorID:   monitorID,
		LastCheckSK: item.LastCheckSK,
		Failures:    item.Failures,
		Successes:   item.Successes,
		Version:     item.Version,
	}
	if item.LastCheckAt != "" {
		at, err := time.Parse(timeLayoutInc, item.LastCheckAt)
		if err != nil {
			return incident.Tracker{}, fmt.Errorf("parse tracker lastCheckAt: %w", err)
		}
		tr.LastCheckAt = at
	}
	return tr, nil
}

// GetOpenByMonitor reads the OPEN pointer then the incident row.
func (r *IncidentRepository) GetOpenByMonitor(ctx context.Context, monitorID string) (incident.Incident, error) {
	if err := ctx.Err(); err != nil {
		return incident.Incident{}, err
	}
	monitorID = strings.TrimSpace(monitorID)
	realID, loc := incident.SplitLocationScope(monitorID)
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.incidentsTable),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			attrIncMonitorID: &types.AttributeValueMemberS{Value: realID},
			attrIncSK:        &types.AttributeValueMemberS{Value: openSKFor(loc)},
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
			attrIncMonitorID: &types.AttributeValueMemberS{Value: realID},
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

// eventCondition guards delivery updates against stale (GSI-sourced) callers.
const eventCondition = "#st = :pending AND #att = :expAtt"

// MarkDelivered clears the due GSI attributes and sets delivered.
func (r *IncidentRepository) MarkDelivered(ctx context.Context, eventID string, expectedAttempts int, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.eventsTable),
		Key: map[string]types.AttributeValue{
			attrEvID: &types.AttributeValueMemberS{Value: eventID},
		},
		UpdateExpression:    aws.String("SET #st = :delivered, #ua = :ua REMOVE #lb, #dueB, #dueSK"),
		ConditionExpression: aws.String(eventCondition),
		ExpressionAttributeNames: map[string]string{
			"#st":    attrEvState,
			"#att":   attrEvAttempts,
			"#ua":    attrEvUpdatedAt,
			"#lb":    attrEvLastError,
			"#dueB":  attrEvDueBucket,
			"#dueSK": attrEvDueSK,
		},
		ExpressionAttributeValues: map[string]types.AttributeValue{
			":delivered": &types.AttributeValueMemberS{Value: string(incident.DeliveryDelivered)},
			":pending":   &types.AttributeValueMemberS{Value: string(incident.DeliveryPending)},
			":expAtt":    &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", expectedAttempts)},
			":ua":        &types.AttributeValueMemberS{Value: at.UTC().Format(timeLayoutInc)},
		},
	})
	return mapConditional(err)
}

// MarkAttempt updates attempts / nextAttempt or dead-letters.
func (r *IncidentRepository) MarkAttempt(ctx context.Context, eventID string, expectedAttempts int, a ports.DeliveryAttempt) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	names := map[string]string{
		"#st":  attrEvState,
		"#att": attrEvAttempts,
		"#ua":  attrEvUpdatedAt,
		"#le":  attrEvLastError,
	}
	values := map[string]types.AttributeValue{
		":pending": &types.AttributeValueMemberS{Value: string(incident.DeliveryPending)},
		":expAtt":  &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", expectedAttempts)},
		":att":     &types.AttributeValueMemberN{Value: fmt.Sprintf("%d", a.Attempts)},
		":ua":      &types.AttributeValueMemberS{Value: a.At.UTC().Format(timeLayoutInc)},
		":le":      &types.AttributeValueMemberS{Value: a.LastError},
	}
	var update string
	if a.DeadLetter {
		names["#dueB"] = attrEvDueBucket
		names["#dueSK"] = attrEvDueSK
		values[":dl"] = &types.AttributeValueMemberS{Value: string(incident.DeliveryDeadLettered)}
		update = "SET #st = :dl, #att = :att, #ua = :ua, #le = :le REMOVE #dueB, #dueSK"
	} else {
		next := a.NextAttempt.UTC().Format(timeLayoutInc)
		names["#na"] = attrEvNextAttempt
		names["#dueSK"] = attrEvDueSK
		values[":na"] = &types.AttributeValueMemberS{Value: next}
		values[":dueSK"] = &types.AttributeValueMemberS{Value: next + "#" + eventID}
		update = "SET #att = :att, #na = :na, #dueSK = :dueSK, #ua = :ua, #le = :le"
	}
	_, err := r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
		TableName: aws.String(r.eventsTable),
		Key: map[string]types.AttributeValue{
			attrEvID: &types.AttributeValueMemberS{Value: eventID},
		},
		UpdateExpression:          aws.String(update),
		ConditionExpression:       aws.String(eventCondition),
		ExpressionAttributeNames:  names,
		ExpressionAttributeValues: values,
	})
	return mapConditional(err)
}

// GetEvent loads one outbox event with a strongly consistent read, so callers
// can verify state and schedule that the eventually consistent due index may
// report stale.
func (r *IncidentRepository) GetEvent(ctx context.Context, eventID string) (incident.Event, error) {
	if err := ctx.Err(); err != nil {
		return incident.Event{}, err
	}
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.eventsTable),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			attrEvID: &types.AttributeValueMemberS{Value: eventID},
		},
	})
	if err != nil {
		return incident.Event{}, fmt.Errorf("get alert event: %w", err)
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
	return fmt.Errorf("update alert event: %w", err)
}

func toIncidentItem(inc incident.Incident) incidentItem {
	item := incidentItem{
		MonitorID:  inc.MonitorID,
		IncidentSK: incident.SortKey(inc.OpenedAt, inc.ID),
		IncidentID: inc.ID,
		LocationID: inc.LocationID,
		OwnerID:    inc.OwnerID,
		OpenedAt:   inc.OpenedAt.UTC().Format(timeLayoutInc),
		State:      string(inc.State),
		Version:    inc.Version,
	}
	if inc.State == incident.StateOpen {
		item.OpenOwnerID = inc.OwnerID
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
		Destination: ev.Destination,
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
		ID:         item.IncidentID,
		OwnerID:    item.OwnerID,
		MonitorID:  item.MonitorID,
		LocationID: item.LocationID,
		OpenedAt:   openedAt,
		State:      incident.State(item.State),
		Version:    item.Version,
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
		Destination: item.Destination,
		CreatedAt:   created,
		UpdatedAt:   updated,
	}, nil
}
