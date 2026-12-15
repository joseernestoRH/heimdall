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
		mon := ""
		if v, ok := raw[attrIncMonitorID].(*types.AttributeValueMemberS); ok {
			mon = v.Value
		}
		skVal := ""
		if sk != nil {
			skVal = sk.Value
		}
		if skipOwnerReconcileItem(mon, skVal) {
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
		key := map[string]types.AttributeValue{
			attrIncMonitorID: &types.AttributeValueMemberS{Value: inc.MonitorID},
			attrIncSK:        &types.AttributeValueMemberS{Value: incident.SortKey(inc.OpenedAt, inc.ID)},
		}
		if r.ownerReconcileDryRun {
			page.Updated++ // would-update count under dry-run
			continue
		}
		updateIn := &awsdynamodb.UpdateItemInput{
			TableName:                 aws.String(r.incidentsTable),
			Key:                       key,
			ConditionExpression:       aws.String("attribute_exists(#sk) AND attribute_not_exists(#owner)"),
			UpdateExpression:          aws.String(expr),
			ExpressionAttributeNames:  mergeNames(names, map[string]string{"#sk": attrIncSK}),
			ExpressionAttributeValues: vals,
		}
		_, err = r.client.UpdateItem(ctx, updateIn)
		if err != nil {
			var cond *types.ConditionalCheckFailedException
			if !errors.As(err, &cond) {
				return page, fmt.Errorf("reconcile incident owner %s: %w", inc.ID, err)
			}
			// Race or concurrent backfill: re-read, then retry once if still missing.
			resolved, retryErr := r.resolveOwnerReconcileConflict(ctx, key, updateIn)
			if retryErr != nil {
				return page, fmt.Errorf("reconcile incident owner %s: %w", inc.ID, retryErr)
			}
			if resolved {
				page.Updated++
				continue
			}
			page.Conflicts++
			continue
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

// resolveOwnerReconcileConflict re-reads after ConditionalCheckFailed. If the
// row already has ownerId the race is resolved; otherwise one UpdateItem retry
// is attempted. Returns resolved=false when the conflict remains unresolved.
func (r *IncidentRepository) resolveOwnerReconcileConflict(
	ctx context.Context,
	key map[string]types.AttributeValue,
	updateIn *awsdynamodb.UpdateItemInput,
) (resolved bool, err error) {
	got, err := r.client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName:      aws.String(r.incidentsTable),
		ConsistentRead: aws.Bool(true),
		Key:            key,
	})
	if err != nil {
		return false, err
	}
	if len(got.Item) == 0 {
		// Row gone — nothing left to backfill.
		return true, nil
	}
	cur, err := fromIncidentItemMap(got.Item)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(cur.OwnerID) != "" {
		return true, nil
	}
	_, err = r.client.UpdateItem(ctx, updateIn)
	if err == nil {
		return true, nil
	}
	var cond *types.ConditionalCheckFailedException
	if errors.As(err, &cond) {
		// Still missing or deleted under the condition — unresolved.
		return false, nil
	}
	return false, err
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

// SetDryRun makes ReconcileMissingOwnerAttributes non-mutating (scan + count only).
func (r *IncidentRepository) SetDryRun(dry bool) {
	r.ownerReconcileDryRun = dry
}

// skipOwnerReconcileItem ignores pointer, tracker, and migration checkpoint
// or marker items so a checkpoint stored in the incidents table is not
// parsed as an incident history row.
func skipOwnerReconcileItem(monitorID, sk string) bool {
	if sk == "" || sk == openPointerSK || sk == trackerSK || sk == MigrationCheckpointSK || sk == MigrationMarkerSK {
		return true
	}
	return monitorID == MigrationPartitionValue || strings.HasPrefix(monitorID, "MIGRATION#")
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
