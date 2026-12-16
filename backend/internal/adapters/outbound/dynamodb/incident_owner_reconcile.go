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
// Loop with NextCursor until empty. Called locally and by the migration job.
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
		ConsistentRead:    aws.Bool(true),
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
		if !validHistoryKey(inc, skVal) {
			return page, errors.New("invalid incident history row")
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
		if strings.TrimSpace(ownerID) == "" || ownerID != strings.TrimSpace(ownerID) {
			return page, errors.New("invalid monitor owner")
		}
		names := map[string]string{"#owner": attrIncOwnerID, "#state": attrIncState, "#oo": attrIncOpenOwnerID}
		vals := map[string]types.AttributeValue{
			":owner": &types.AttributeValueMemberS{Value: ownerID},
			":state": &types.AttributeValueMemberS{Value: string(inc.State)},
		}
		expr := "SET #owner = :owner"
		if inc.State == incident.StateOpen {
			expr += ", #oo = :owner"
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
			ConditionExpression:       aws.String("attribute_exists(#sk) AND #state = :state AND attribute_not_exists(#owner) AND attribute_not_exists(#oo)"),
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
		return cur.OwnerID == updateIn.ExpressionAttributeValues[":owner"].(*types.AttributeValueMemberS).Value, nil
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

func validHistoryKey(inc incident.Incident, sk string) bool {
	return inc.MonitorID != "" && strings.TrimSpace(inc.MonitorID) == inc.MonitorID &&
		inc.ID != "" && incident.SortKey(inc.OpenedAt, inc.ID) == sk &&
		(inc.State == incident.StateOpen || inc.State == incident.StateResolved)
}

// IncidentOwnerCounts are exact counts observed during a maintenance window,
// unlike the approximate and delayed counts returned by DescribeTable.
type IncidentOwnerCounts struct {
	Owned, Open, Unattributable int
}

// VerifyAndMarkIncidentMigration only publishes after independently walking
// the entire dataset, including the prefix preceding any resume cursor.
func (r *IncidentRepository) VerifyAndMarkIncidentMigration(ctx context.Context, monitors, dataset, attempt string, limit int) (IncidentOwnerCounts, error) {
	var counts IncidentOwnerCounts
	if dataset == "" || attempt == "" || r.ownerReconcileDryRun || r.monitorOwner == nil {
		return counts, errors.New("incident verification requires a write attempt and monitor lookup")
	}
	store := MigrationStore{client: r.client, table: r.incidentsTable}
	cp, found, err := store.LoadCheckpoint(ctx)
	if err != nil {
		return counts, err
	}
	if !found || !cp.completeFor(dataset) {
		return counts, errors.New("incident migration scan is incomplete or belongs to another dataset")
	}
	limit = min(max(limit, 1), 200)
	scan := &awsdynamodb.ScanInput{
		TableName: aws.String(r.incidentsTable), ConsistentRead: aws.Bool(true), Limit: aws.Int32(int32(limit)),
	}
	for {
		out, err := r.client.Scan(ctx, scan)
		if err != nil {
			return counts, fmt.Errorf("verify incident owners: %w", err)
		}
		for _, row := range out.Items {
			if err := r.verifyOwnerRow(ctx, row, &counts); err != nil {
				return counts, err
			}
		}
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		scan.ExclusiveStartKey = out.LastEvaluatedKey
	}
	if counts.Unattributable != cp.Unattributable || counts.Owned < cp.Updated || counts.Owned > cp.Examined-cp.Unattributable {
		return counts, errors.New("incident owner counts disagree with completed scan")
	}
	for _, index := range []struct {
		name string
		want int
	}{{incidentOwnerIndex, counts.Owned}, {incidentOpenOwnerIndex, counts.Open}} {
		if err := r.verifyIndexCount(ctx, index.name, index.want, limit); err != nil {
			return counts, err
		}
	}
	if err := r.verifyOwnerIndexes(ctx); err != nil {
		return counts, err
	}
	current, err := MigrationDataset(ctx, r.client, monitors, r.incidentsTable)
	if err != nil {
		return counts, err
	}
	if current != dataset {
		return counts, errors.New("incident migration dataset changed during verification")
	}
	cp.attempt, cp.owners, cp.open = attempt, counts.Owned, counts.Open
	cp.UpdatedAt = time.Now().UTC()
	return counts, store.put(ctx, MigrationMarkerSK, "marker", migrationStatusVerified, cp)
}

// An empty installation can have matching zero counts even with unusable
// GSIs. Check the actual keys and projection as well as the status.
func (r *IncidentRepository) verifyOwnerIndexes(ctx context.Context) error {
	out, err := r.client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{TableName: &r.incidentsTable})
	if err != nil {
		return fmt.Errorf("verify incident indexes: %w", err)
	}
	if _, err := evaluateOwnerIndexes(r.incidentsTable, out.Table); err != nil {
		return err
	}
	hashes := map[string]string{incidentOwnerIndex: attrIncOwnerID, incidentOpenOwnerIndex: attrIncOpenOwnerID}
	for _, gsi := range out.Table.GlobalSecondaryIndexes {
		name := aws.ToString(gsi.IndexName)
		hash, ok := hashes[name]
		if !ok {
			continue
		}
		keys := make(map[types.KeyType]string)
		for _, k := range gsi.KeySchema {
			keys[k.KeyType] = aws.ToString(k.AttributeName)
		}
		if aws.ToBool(gsi.Backfilling) || gsi.Projection == nil || gsi.Projection.ProjectionType != types.ProjectionTypeAll ||
			keys[types.KeyTypeHash] != hash || keys[types.KeyTypeRange] != attrIncSK {
			return fmt.Errorf("incident index %s has incomplete backfill or incompatible schema", name)
		}
	}
	return nil
}

func (r *IncidentRepository) verifyOwnerRow(ctx context.Context, row map[string]types.AttributeValue, counts *IncidentOwnerCounts) error {
	mon, _ := row[attrIncMonitorID].(*types.AttributeValueMemberS)
	sk, _ := row[attrIncSK].(*types.AttributeValueMemberS)
	if mon == nil || sk == nil || mon.Value == "" || sk.Value == "" {
		return errors.New("invalid incident key during verification")
	}
	if skipOwnerReconcileItem(mon.Value, sk.Value) {
		if row[attrIncOwnerID] != nil || row[attrIncOpenOwnerID] != nil {
			return errors.New("non-history item carries incident owner attributes")
		}
		return nil
	}
	inc, err := fromIncidentItemMap(row)
	if err != nil || !validHistoryKey(inc, sk.Value) {
		return errors.New("invalid incident history during verification")
	}
	owner, err := r.lookupMonitorOwner(ctx, mon.Value)
	switch {
	case errors.Is(err, ports.ErrNotFound):
		// Preserve historical ownership if stamped before monitor deletion.
		// Only a genuinely absent monitor can explain an unowned legacy row.
		if row[attrIncOwnerID] == nil && row[attrIncOpenOwnerID] == nil {
			counts.Unattributable++
			return nil
		}
	case err != nil:
		return fmt.Errorf("verify monitor owner: %w", err)
	case inc.OwnerID != owner:
		return errors.New("incident owner does not match monitor")
	}
	if inc.OwnerID == "" || strings.TrimSpace(inc.OwnerID) != inc.OwnerID {
		return errors.New("invalid incident owner")
	}
	if inc.State == incident.StateOpen {
		open, ok := row[attrIncOpenOwnerID].(*types.AttributeValueMemberS)
		if !ok || open.Value != inc.OwnerID {
			return errors.New("open incident has incorrect sparse owner")
		}
		counts.Open++
	} else if row[attrIncOpenOwnerID] != nil {
		return errors.New("resolved incident has sparse owner")
	}
	counts.Owned++
	return nil
}

func (r *IncidentRepository) verifyIndexCount(ctx context.Context, index string, want, limit int) error {
	// DynamoDB GSIs do not support strong reads. Lag blocks publication;
	// the operator can repeat the idempotent job once propagation settles.
	scan := &awsdynamodb.ScanInput{
		TableName: aws.String(r.incidentsTable), IndexName: aws.String(index),
		Select: types.SelectCount, Limit: aws.Int32(int32(limit)),
	}
	got := 0
	for {
		out, err := r.client.Scan(ctx, scan)
		if err != nil {
			return fmt.Errorf("verify %s: %w", index, err)
		}
		got += int(out.Count)
		if len(out.LastEvaluatedKey) == 0 {
			break
		}
		scan.ExclusiveStartKey = out.LastEvaluatedKey
	}
	if got != want {
		return fmt.Errorf("incident GSI %s count=%d want=%d", index, got, want)
	}
	return nil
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
