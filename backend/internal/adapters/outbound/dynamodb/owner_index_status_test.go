package dynamodb

import (
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"
)

func TestEvaluateOwnerIndexes(t *testing.T) {
	active := &types.TableDescription{
		TableStatus: types.TableStatusActive,
		ItemCount:   aws.Int64(40),
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndexDescription{
			{IndexName: aws.String(incidentOwnerIndex), IndexStatus: types.IndexStatusActive, ItemCount: aws.Int64(12)},
			{IndexName: aws.String(incidentOpenOwnerIndex), IndexStatus: types.IndexStatusActive, ItemCount: aws.Int64(3)},
		},
	}
	report, err := evaluateOwnerIndexes("heimdall-incidents", active)
	if err != nil {
		t.Fatal(err)
	}
	if report.ItemCount != 40 || report.Count(incidentOwnerIndex) != 12 || report.Count(incidentOpenOwnerIndex) != 3 {
		t.Fatalf("report %+v", report)
	}

	creating := &types.TableDescription{
		TableStatus: types.TableStatusActive,
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndexDescription{
			{IndexName: aws.String(incidentOwnerIndex), IndexStatus: types.IndexStatusActive},
			{IndexName: aws.String(incidentOpenOwnerIndex), IndexStatus: types.IndexStatusCreating},
		},
	}
	if _, err := evaluateOwnerIndexes("heimdall-incidents", creating); err == nil {
		t.Fatal("expected creating index to fail the gate")
	}

	missing := &types.TableDescription{
		TableStatus: types.TableStatusActive,
		GlobalSecondaryIndexes: []types.GlobalSecondaryIndexDescription{
			{IndexName: aws.String(incidentOwnerIndex), IndexStatus: types.IndexStatusActive},
		},
	}
	if _, err := evaluateOwnerIndexes("heimdall-incidents", missing); err == nil {
		t.Fatal("expected absent index to fail the gate")
	}

	updating := &types.TableDescription{TableStatus: types.TableStatusUpdating}
	if _, err := evaluateOwnerIndexes("heimdall-incidents", updating); err == nil {
		t.Fatal("expected non-ACTIVE table to fail the gate")
	}
}

func TestSkipOwnerReconcileItem(t *testing.T) {
	if !skipOwnerReconcileItem("mon", "") || !skipOwnerReconcileItem("mon", openPointerSK) || !skipOwnerReconcileItem("mon", trackerSK) {
		t.Fatal("pointer and tracker rows must be skipped")
	}
	if !skipOwnerReconcileItem(MigrationPartitionValue, MigrationCheckpointSK) {
		t.Fatal("checkpoint item must be skipped")
	}
	if !skipOwnerReconcileItem(MigrationPartitionValue, MigrationMarkerSK) {
		t.Fatal("marker item must be skipped")
	}
	if !skipOwnerReconcileItem("MIGRATION#other", "2020#id") {
		t.Fatal("migration partition must be skipped")
	}
	if skipOwnerReconcileItem("mon-1", "2020-01-01T00:00:00.000000000Z#inc") {
		t.Fatal("history rows must be reconciled")
	}
}
