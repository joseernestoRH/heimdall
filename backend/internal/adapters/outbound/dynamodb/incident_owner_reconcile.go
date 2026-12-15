package dynamodb

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

var _ ports.IncidentOwnerReconciler = (*IncidentRepository)(nil)

type ownerReconcileCursor struct {
	MonitorID string `json:"m"`
	SK        string `json:"k"`
}

// ReconcileMissingOwnerAttributes backfills ownerId (and openOwnerId while
// open) on pre-T009 incident history rows. Owner is taken from the monitor
// row when it still exists; deleted/unattributable monitors are counted and
// skipped. Idempotent: rows that already have ownerId are left alone.
// Loop with NextCursor until empty. Local/startup migration only.
func (r *IncidentRepository) ReconcileMissingOwnerAttributes(ctx context.Context, cursor string, limit int) (ports.IncidentOwnerReconcilePage, error) {
	if err := ctx.Err(); err != nil {
		return ports.IncidentOwnerReconcilePage{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	limit = min(limit, 200)

	var startKey map[string]types.AttributeValue
	if cursor != "" {
		c, err := decodeOwnerReconcileCursor(cursor)
		if err != nil {
			return ports.IncidentOwnerReconcilePage{}, ports.ErrInvalidCursor
		}
		startKey = map[string]types.AttributeValue{
			attrIncMonitorID: &types.AttributeValueMemberS{Value: c.MonitorID},
			attrIncSK:        &types.AttributeValueMemberS{Value: c.SK},
		}
	}

	out, err := r.client.Scan(ctx, &awsdynamodb.ScanInput{
		TableName:         aws.String(r.incidentsTable),
		ExclusiveStartKey: startKey,
		Limit:             aws.Int32(int32(limit)),
	})
	if err != nil {
		return ports.IncidentOwnerReconcilePage{}, fmt.Errorf("reconcile incident owners scan: %w", err)
	}

	page := ports.IncidentOwnerReconcilePage{Examined: len(out.Items)}
	for _, raw := range out.Items {
		sk, _ := raw[attrIncSK].(*types.AttributeValueMemberS)
		if sk == nil || sk.Value == openPointerSK || sk.Value == trackerSK {
			continue
		}
		inc, err := fromIncidentItemMap(raw)
		if err != nil {
			return page, err
		}
		if strings.TrimSpace(inc.OwnerID) != "" {
			continue
		}
		ownerID, err := r.lookupMonitorOwner(ctx, inc.MonitorID)
		if errors.Is(err, ports.ErrNotFound) {
			page.SkippedUnattributable++
			continue
		}
		if err != nil {
			return page, err
		}
		names := map[string]string{"#owner": attrIncOwnerID}
		vals := map[string]types.AttributeValue{
			":owner": &types.AttributeValueMemberS{Value: ownerID},
		}
		expr := "SET #owner = :owner"
		if inc.State == incident.StateOpen {
			names["#oo"] = attrIncOpenOwnerID
			vals[":oo"] = &types.AttributeValueMemberS{Value: ownerID}
			expr += ", #oo = :oo"
		}
		_, err = r.client.UpdateItem(ctx, &awsdynamodb.UpdateItemInput{
			TableName: aws.String(r.incidentsTable),
			Key: map[string]types.AttributeValue{
				attrIncMonitorID: &types.AttributeValueMemberS{Value: inc.MonitorID},
				attrIncSK:        &types.AttributeValueMemberS{Value: incident.SortKey(inc.OpenedAt, inc.ID)},
			},
			ConditionExpression:       aws.String("attribute_exists(#sk) AND attribute_not_exists(#owner)"),
			UpdateExpression:          aws.String(expr),
			ExpressionAttributeNames:  mergeNames(names, map[string]string{"#sk": attrIncSK}),
			ExpressionAttributeValues: vals,
		})
		if err != nil {
			var cond *types.ConditionalCheckFailedException
			if errors.As(err, &cond) {
				page.Conflicts++
				continue
			}
			return page, fmt.Errorf("reconcile incident owner %s: %w", inc.ID, err)
		}
		page.Updated++
	}
	if len(out.LastEvaluatedKey) > 0 {
		var mon, sk string
		if v, ok := out.LastEvaluatedKey[attrIncMonitorID].(*types.AttributeValueMemberS); ok {
			mon = v.Value
		}
		if v, ok := out.LastEvaluatedKey[attrIncSK].(*types.AttributeValueMemberS); ok {
			sk = v.Value
		}
		if mon == "" || sk == "" {
			return page, fmt.Errorf("reconcile incident owners: unexpected last evaluated key")
		}
		page.NextCursor = encodeOwnerReconcileCursor(ownerReconcileCursor{MonitorID: mon, SK: sk})
	}
	return page, nil
}

func (r *IncidentRepository) lookupMonitorOwner(ctx context.Context, monitorID string) (string, error) {
	// Incidents table does not join monitors; callers that wire reconcile
	// must set MonitorOwnerLookup. When unset, rows are unattributable.
	if r.monitorOwner == nil {
		return "", ports.ErrNotFound
	}
	return r.monitorOwner(ctx, monitorID)
}

// MonitorOwnerFunc resolves a monitor's owner for incident backfill.
type MonitorOwnerFunc func(ctx context.Context, monitorID string) (ownerID string, err error)

// SetMonitorOwnerLookup wires the monitor owner resolver used by
// ReconcileMissingOwnerAttributes. Optional until migration runs.
func (r *IncidentRepository) SetMonitorOwnerLookup(fn MonitorOwnerFunc) {
	r.monitorOwner = fn
}

func encodeOwnerReconcileCursor(c ownerReconcileCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeOwnerReconcileCursor(raw string) (ownerReconcileCursor, error) {
	var c ownerReconcileCursor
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

func mergeNames(a, b map[string]string) map[string]string {
	out := make(map[string]string, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}
