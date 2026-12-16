package dynamodb

import (
	"context"
	"errors"
	"strings"

	"github.com/aws/aws-sdk-go-v2/aws"
	ddb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	q "github.com/joseernestoRH/heimdall/backend/internal/migration/monitorquota"
)

var ErrQuotaIntegrity = errors.New("monitor quota unavailable; verify migration and owner accounting")

func reservedMonitorID(id string) bool {
	return isQuotaMonitorID(id) || strings.HasPrefix(id, registryPrefix) || id == quotaControl
}

// The legacy path exists only for fixtures/contracts before a quota control
// record exists. Once maintenance starts it can never bypass accounting.
func (r *MonitorRepository) writerGuard(legacy bool, epoch string) types.TransactWriteItem {
	check := &types.ConditionCheck{TableName: &r.tableName, Key: monitorKey(quotaControl),
		ConditionExpression: aws.String("attribute_not_exists(monitorId)")}
	if !legacy {
		condition := "#phase = :done AND #version = :v"
		check.ExpressionAttributeNames = map[string]string{"#phase": "Phase", "#version": "Version"}
		check.ExpressionAttributeValues = quotaItem{":done": strAV(q.Complete), ":v": strAV(q.Version)}
		if epoch != "" {
			condition += " AND #run = :epoch"
			check.ExpressionAttributeNames["#run"] = "Run"
			check.ExpressionAttributeValues[":epoch"] = strAV(epoch)
		} else if r.incidentGate == nil {
			condition = "attribute_not_exists(monitorId) OR (" + condition + ")"
		}
		check.ConditionExpression = &condition
	}
	return types.TransactWriteItem{ConditionCheck: check}
}

// Close the interval between readiness polls when either job starts. The
// readiness check separately validates physical identities and proof totals.
func (r *MonitorRepository) withIncidentGuard(writes ...types.TransactWriteItem) []types.TransactWriteItem {
	if r.incidentGate == nil {
		return writes
	}
	return append(writes, types.TransactWriteItem{ConditionCheck: &types.ConditionCheck{
		TableName: r.incidentGate, Key: migrationKey(MigrationMarkerSK),
		ConditionExpression:      aws.String("#status = :verified AND migrationVersion = :v AND completed = :yes AND dryRun = :no"),
		ExpressionAttributeNames: map[string]string{"#status": "status"},
		ExpressionAttributeValues: quotaItem{":verified": strAV(migrationStatusVerified), ":v": strAV(IncidentMigrationVersion),
			":yes": &types.AttributeValueMemberBOOL{Value: true}, ":no": &types.AttributeValueMemberBOOL{Value: false}},
	}})
}

func (r *MonitorRepository) guardedWrite(ctx context.Context, w types.TransactWriteItem, legacy bool) error {
	if legacy && r.incidentGate != nil {
		return ErrQuotaIntegrity
	}
	_, err := r.client.TransactWriteItems(ctx, &ddb.TransactWriteItemsInput{
		TransactItems: r.withIncidentGuard(w, r.writerGuard(legacy, "")),
	})
	var tx *types.TransactionCanceledException
	if errors.As(err, &tx) {
		if cancellationCode(tx.CancellationReasons, 1) == "ConditionalCheckFailed" || cancellationCode(tx.CancellationReasons, 2) == "ConditionalCheckFailed" {
			return ErrQuotaIntegrity
		}
		if cancellationCode(tx.CancellationReasons, 0) == "ConditionalCheckFailed" {
			if w.Put == nil && len(tx.CancellationReasons[0].Item) == 0 {
				return ports.ErrNotFound
			}
			return ports.ErrConflict
		}
	}
	return err
}

// InitializeQuotaOwner is an explicit provisioning operation, never part of
// CreateUnderQuota. Both records must be absent in a verified generation.
// The registry survives deletion of the last monitor (or loss of a counter).
func (r *MonitorRepository) InitializeQuotaOwner(ctx context.Context, dataset, owner string) error {
	c, err := r.checkpoint(ctx)
	if err != nil {
		return err
	}
	if !validQuotaOwner(owner) || !c.Verified(dataset) {
		return ErrQuotaIntegrity
	}
	// An operator could have lost both owner records. Only onboarding scans
	// the base table, under the CLI deadline. No new monitor can commit until
	// the two absent rows are provisioned atomically in this same generation.
	scan := &ddb.ScanInput{TableName: &r.tableName, ConsistentRead: aws.Bool(true), Limit: aws.Int32(100),
		FilterExpression: aws.String("ownerId = :owner"), ExpressionAttributeValues: quotaItem{":owner": strAV(owner)},
		Select: types.SelectCount}
	for {
		page, err := r.client.Scan(ctx, scan)
		if err != nil {
			return err
		}
		if page.Count != 0 {
			return ErrQuotaIntegrity
		}
		if len(page.LastEvaluatedKey) == 0 {
			break
		}
		scan.ExclusiveStartKey = page.LastEvaluatedKey
	}
	writes := []types.TransactWriteItem{r.writerGuard(false, c.Run)}
	for _, key := range []string{registryPrefix + owner, quotaMonitorID(owner)} {
		w := r.ownerPut(key, c.Run, 0)
		w.Put.ConditionExpression = aws.String("attribute_not_exists(monitorId)")
		w.Put.ExpressionAttributeNames = nil
		writes = append(writes, w)
	}
	_, err = r.client.TransactWriteItems(ctx, &ddb.TransactWriteItemsInput{TransactItems: writes})
	return err
}

// Both records must agree on the exact prior value and generation. A stale
// positive counter below the cap is just as invalid as a missing counter.
func (r *MonitorRepository) changeQuota(ctx context.Context, owner string, max int, row types.TransactWriteItem) error {
	for range 5 {
		registry, err := r.readQuotaItem(ctx, registryPrefix+owner)
		if err != nil {
			return err
		}
		epoch := quotaString(registry, "epoch")
		n, err := quotaNumber(registry, attrQuotaCount)
		if err != nil || epoch == "" {
			return ErrQuotaIntegrity
		}
		next := n - 1
		if row.Put != nil {
			if n >= max {
				return ports.ErrQuotaExceeded
			}
			next = n + 1
		} else if n == 0 {
			return ErrQuotaIntegrity
		}
		update := func(key string) types.TransactWriteItem {
			return types.TransactWriteItem{Update: &types.Update{
				TableName: &r.tableName, Key: monitorKey(key),
				ConditionExpression:       aws.String("#count = :old AND epoch = :epoch"),
				UpdateExpression:          aws.String("SET #count = :next"),
				ExpressionAttributeNames:  map[string]string{"#count": attrQuotaCount},
				ExpressionAttributeValues: quotaItem{":old": versionAttr(n), ":next": versionAttr(next), ":epoch": strAV(epoch)},
			}}
		}
		_, err = r.client.TransactWriteItems(ctx, &ddb.TransactWriteItemsInput{
			TransactItems: r.withIncidentGuard(update(quotaMonitorID(owner)), row, update(registryPrefix+owner), r.writerGuard(false, epoch)),
		})
		err = classifyQuotaError(err, row.Delete != nil)
		if !errors.Is(err, errQuotaRace) {
			return err
		}
	}
	return ports.ErrConflict
}

var errQuotaRace = errors.New("concurrent quota mutation")

func classifyQuotaError(err error, deleting bool) error {
	var tx *types.TransactionCanceledException
	if !errors.As(err, &tx) {
		return err
	}
	reasons := tx.CancellationReasons
	switch {
	case cancellationCode(reasons, 3) == "ConditionalCheckFailed" || cancellationCode(reasons, 4) == "ConditionalCheckFailed":
		return ErrQuotaIntegrity
	case cancellationCode(reasons, 2) == "ConditionalCheckFailed" || cancellationCode(reasons, 0) == "TransactionConflict" || cancellationCode(reasons, 2) == "TransactionConflict":
		return errQuotaRace
	case cancellationCode(reasons, 0) == "ConditionalCheckFailed":
		return ErrQuotaIntegrity
	case cancellationCode(reasons, 1) == "ConditionalCheckFailed":
		if deleting && len(reasons[1].Item) == 0 {
			return ports.ErrNotFound
		}
		return ports.ErrConflict
	default:
		return err
	}
}
