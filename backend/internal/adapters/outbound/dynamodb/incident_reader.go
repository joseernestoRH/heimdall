package dynamodb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// maxIncidentQueryRounds bounds the index queries used to fill one filtered
// (resolved) page; a short page is returned with a cursor when it is reached.
const maxIncidentQueryRounds = 4

var _ ports.IncidentReader = (*IncidentRepository)(nil)

type incidentCursor struct {
	Owner     string `json:"o"`
	Status    string `json:"s"`
	MonitorID string `json:"m"`
	SK        string `json:"k"`
}

// ListByOwner queries the owner index (open incidents use the sparse open
// index). Index reads are eventually consistent.
func (r *IncidentRepository) ListByOwner(ctx context.Context, ownerID string, q ports.IncidentListQuery) (ports.IncidentPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.IncidentPage{}, err
	}
	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" {
		return ports.IncidentPage{}, nil
	}
	status := q.Status
	if status != ports.IncidentStatusOpen && status != ports.IncidentStatusResolved {
		status = ports.IncidentStatusAll
	}
	limit := q.Limit
	if limit <= 0 {
		limit = ports.DefaultIncidentPageLimit
	}
	limit = min(limit, ports.MaxIncidentPageLimit)

	index, ownerAttr := incidentOwnerIndex, attrIncOwnerID
	if status == ports.IncidentStatusOpen {
		index, ownerAttr = incidentOpenOwnerIndex, attrIncOpenOwnerID
	}
	var start map[string]types.AttributeValue
	if q.Cursor != "" {
		c, err := decodeIncidentCursor(q.Cursor)
		if err != nil || c.Owner != ownerID || c.Status != string(status) {
			return ports.IncidentPage{}, ports.ErrInvalidCursor
		}
		start = map[string]types.AttributeValue{
			ownerAttr:        &types.AttributeValueMemberS{Value: ownerID},
			attrIncMonitorID: &types.AttributeValueMemberS{Value: c.MonitorID},
			attrIncSK:        &types.AttributeValueMemberS{Value: c.SK},
		}
	}

	out := make([]incident.Incident, 0, limit)
	for round := 0; round < maxIncidentQueryRounds && len(out) < limit; round++ {
		in := &awsdynamodb.QueryInput{
			TableName:                aws.String(r.incidentsTable),
			IndexName:                aws.String(index),
			KeyConditionExpression:   aws.String("#o = :o"),
			ExpressionAttributeNames: map[string]string{"#o": ownerAttr},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":o": &types.AttributeValueMemberS{Value: ownerID},
			},
			ScanIndexForward:  aws.Bool(false),
			Limit:             aws.Int32(int32(limit - len(out))),
			ExclusiveStartKey: start,
		}
		if status == ports.IncidentStatusResolved {
			in.FilterExpression = aws.String("#st = :resolved")
			in.ExpressionAttributeNames["#st"] = attrIncState
			in.ExpressionAttributeValues[":resolved"] = &types.AttributeValueMemberS{Value: string(incident.StateResolved)}
		}
		page, err := r.client.Query(ctx, in)
		if err != nil {
			return ports.IncidentPage{}, fmt.Errorf("list incidents by owner: %w", err)
		}
		for _, raw := range page.Items {
			inc, err := fromIncidentItemMap(raw)
			if err != nil {
				return ports.IncidentPage{}, err
			}
			out = append(out, inc)
		}
		start = page.LastEvaluatedKey
		if len(start) == 0 {
			break
		}
	}
	next := ""
	if len(start) > 0 {
		var mon, sk string
		if v, ok := start[attrIncMonitorID].(*types.AttributeValueMemberS); ok {
			mon = v.Value
		}
		if v, ok := start[attrIncSK].(*types.AttributeValueMemberS); ok {
			sk = v.Value
		}
		if mon == "" || sk == "" {
			return ports.IncidentPage{}, fmt.Errorf("list incidents by owner: unexpected last evaluated key")
		}
		next = encodeIncidentCursor(incidentCursor{Owner: ownerID, Status: string(status), MonitorID: mon, SK: sk})
	}
	return ports.IncidentPage{Items: out, NextCursor: next}, nil
}

// ddbMonitorIncidentPageSize is the DynamoDB Query Limit per round-trip. It is
// independent of the caller-facing item limit so a 1MB page boundary (non-empty
// LastEvaluatedKey with fewer than Limit items) is followed instead of being
// mistaken for completion.
const ddbMonitorIncidentPageSize = 100

// maxMonitorIncidentQueryRounds bounds Query pagination when DynamoDB returns
// short pages with a LastEvaluatedKey (1MB page size). Beyond this, the page is
// returned incomplete with a cursor on the last consumed key.
const maxMonitorIncidentQueryRounds = 8

// ListByMonitor is a strongly consistent, newest-first range query over the
// monitor's incident rows (timestamp sort keys sort below OPEN/TRACKER).
// Completeness respects LastEvaluatedKey: a DynamoDB page boundary with fewer
// than the requested items does not imply the window is exhausted. When the
// page is truncated, NextCursor encodes the last consumed sort key.
func (r *IncidentRepository) ListByMonitor(ctx context.Context, monitorID string, from, to time.Time, limit int) (ports.MonitorIncidentPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.MonitorIncidentPage{}, err
	}
	if limit <= 0 {
		limit = ports.DefaultIncidentPageLimit
	}
	limit = min(limit, ports.MaxIncidentPageLimit)
	monitorID = strings.TrimSpace(monitorID)
	// '$' sorts after '#', so every openedAt#id with openedAt <= to is included.
	hi := to.UTC().Format(timeLayoutInc) + "$"

	out := make([]incident.Incident, 0, limit)
	var start map[string]types.AttributeValue
	for round := 0; round < maxMonitorIncidentQueryRounds; round++ {
		if err := ctx.Err(); err != nil {
			return ports.MonitorIncidentPage{}, err
		}
		page, err := r.client.Query(ctx, &awsdynamodb.QueryInput{
			TableName:              aws.String(r.incidentsTable),
			ConsistentRead:         aws.Bool(true),
			KeyConditionExpression: aws.String("#m = :m AND #sk BETWEEN :lo AND :hi"),
			ExpressionAttributeNames: map[string]string{
				"#m":  attrIncMonitorID,
				"#sk": attrIncSK,
			},
			ExpressionAttributeValues: map[string]types.AttributeValue{
				":m":  &types.AttributeValueMemberS{Value: monitorID},
				":lo": &types.AttributeValueMemberS{Value: "0"},
				":hi": &types.AttributeValueMemberS{Value: hi},
			},
			ScanIndexForward:  aws.Bool(false),
			Limit:             aws.Int32(int32(ddbMonitorIncidentPageSize)),
			ExclusiveStartKey: start,
		})
		if err != nil {
			return ports.MonitorIncidentPage{}, fmt.Errorf("list incidents by monitor: %w", err)
		}
		items, err := decodeIncidentItems(page.Items)
		if err != nil {
			return ports.MonitorIncidentPage{}, err
		}
		hasMore := len(page.LastEvaluatedKey) > 0
		built := assembleMonitorIncidentPage(monitorID, from, to, limit, out, items, hasMore)
		out = built.Items
		if built.WindowExhausted {
			return ports.MonitorIncidentPage{Items: out, Complete: true}, nil
		}
		if built.FilledLimit {
			return ports.MonitorIncidentPage{Items: out, Complete: false, NextCursor: built.NextCursor}, nil
		}
		if !hasMore {
			return ports.MonitorIncidentPage{Items: out, Complete: true}, nil
		}
		// DynamoDB page boundary with room left under the caller limit: continue.
		start = page.LastEvaluatedKey
	}
	// Round budget exhausted while LastEvaluatedKey remained set — incomplete
	// with a resumable cursor on the last consumed key (or empty-items truncation).
	return ports.MonitorIncidentPage{
		Items:      out,
		Complete:   false,
		NextCursor: cursorForLast(monitorID, from, to, out),
	}, nil
}

type monitorIncidentCursor struct {
	MonitorID string `json:"m"`
	From      string `json:"f"`
	To        string `json:"t"`
	SK        string `json:"k"`
}

func encodeMonitorIncidentCursor(c monitorIncidentCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeMonitorIncidentCursor(raw string) (monitorIncidentCursor, error) {
	var c monitorIncidentCursor
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(decoded, &c); err != nil {
		return c, err
	}
	if c.MonitorID == "" || c.SK == "" {
		return c, ports.ErrInvalidCursor
	}
	return c, nil
}

// GetIncident reads one incident row with a strongly consistent GetItem.
func (r *IncidentRepository) GetIncident(ctx context.Context, monitorID string, openedAt time.Time) (incident.Incident, error) {
	if err := ctx.Err(); err != nil {
		return incident.Incident{}, err
	}
	monitorID = strings.TrimSpace(monitorID)
	out, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.incidentsTable),
		ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			attrIncMonitorID: &types.AttributeValueMemberS{Value: monitorID},
			attrIncSK:        &types.AttributeValueMemberS{Value: incident.SortKey(openedAt, incident.StableIncidentID(monitorID, openedAt))},
		},
	})
	if err != nil {
		return incident.Incident{}, fmt.Errorf("get incident: %w", err)
	}
	if len(out.Item) == 0 {
		return incident.Incident{}, ports.ErrNotFound
	}
	return fromIncidentItemMap(out.Item)
}

func encodeIncidentCursor(c incidentCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeIncidentCursor(raw string) (incidentCursor, error) {
	var c incidentCursor
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(decoded, &c); err != nil {
		return c, err
	}
	if c.SK == "" || c.MonitorID == "" {
		return c, ports.ErrInvalidCursor
	}
	return c, nil
}
