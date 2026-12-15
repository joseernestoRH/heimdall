package dynamodb_test

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// Pre-T009 history rows (no ownerId) become visible on the owner index after
// a bounded idempotent reconcile that stamps the monitor's owner.
func TestIncidentOwnerReconcileIntegration_BackfillsPreT009Rows(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	incTable, evTable := "heimdall-incidents-reconcile", "heimdall-alert-events-reconcile"
	if err := ddbadapter.EnsureIncidentsTable(ctx, client, incTable); err != nil {
		t.Fatal(err)
	}
	if err := ddbadapter.EnsureAlertEventsTable(ctx, client, evTable); err != nil {
		t.Fatal(err)
	}

	const layout = "2006-01-02T15:04:05.000000000Z"
	now := time.Now().UTC().Truncate(time.Millisecond)
	monID := "mon-legacy"
	opened := now.Add(-time.Hour)
	incID := incident.StableIncidentID(monID, opened)
	sk := incident.SortKey(opened, incID)

	// Legacy row: history item without owner attributes (pre-T009 shape).
	item := map[string]types.AttributeValue{
		"monitorId":  &types.AttributeValueMemberS{Value: monID},
		"incidentSk": &types.AttributeValueMemberS{Value: sk},
		"incidentId": &types.AttributeValueMemberS{Value: incID},
		"openedAt":   &types.AttributeValueMemberS{Value: opened.UTC().Format(layout)},
		"state":      &types.AttributeValueMemberS{Value: string(incident.StateResolved)},
		"version":    &types.AttributeValueMemberN{Value: "2"},
	}
	if _, err := client.PutItem(ctx, &awsdynamodb.PutItemInput{TableName: aws.String(incTable), Item: item}); err != nil {
		t.Fatalf("put legacy: %v", err)
	}

	// Orphan row whose monitor was deleted — must be counted, not fail the pass.
	orphanOpened := now.Add(-2 * time.Hour)
	orphanID := incident.StableIncidentID("gone", orphanOpened)
	orphanSK := incident.SortKey(orphanOpened, orphanID)
	orphan := map[string]types.AttributeValue{
		"monitorId":  &types.AttributeValueMemberS{Value: "gone"},
		"incidentSk": &types.AttributeValueMemberS{Value: orphanSK},
		"incidentId": &types.AttributeValueMemberS{Value: orphanID},
		"openedAt":   &types.AttributeValueMemberS{Value: orphanOpened.UTC().Format(layout)},
		"state":      &types.AttributeValueMemberS{Value: string(incident.StateResolved)},
		"version":    &types.AttributeValueMemberN{Value: "1"},
	}
	if _, err := client.PutItem(ctx, &awsdynamodb.PutItemInput{TableName: aws.String(incTable), Item: orphan}); err != nil {
		t.Fatalf("put orphan: %v", err)
	}

	repo, err := ddbadapter.NewIncidentRepository(client, incTable, evTable)
	if err != nil {
		t.Fatal(err)
	}
	repo.SetMonitorOwnerLookup(func(_ context.Context, monitorID string) (string, error) {
		if monitorID == monID {
			return "owner-a", nil
		}
		return "", ports.ErrNotFound
	})

	before, err := repo.ListByOwner(ctx, "owner-a", ports.IncidentListQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(before.Items) != 0 {
		t.Fatalf("pre-reconcile list=%d", len(before.Items))
	}

	var updated, skipped int
	cursor := ""
	for {
		page, err := repo.ReconcileMissingOwnerAttributes(ctx, cursor, 50)
		if err != nil {
			t.Fatal(err)
		}
		updated += page.Updated
		skipped += page.SkippedUnattributable
		if page.NextCursor == "" {
			break
		}
		if page.NextCursor == cursor {
			t.Fatalf("repeated cursor %q", cursor)
		}
		cursor = page.NextCursor
	}
	if updated < 1 || skipped < 1 {
		t.Fatalf("updated=%d skipped=%d", updated, skipped)
	}
	// Idempotent second pass.
	page2, err := repo.ReconcileMissingOwnerAttributes(ctx, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if page2.Updated != 0 {
		t.Fatalf("second pass updated=%d", page2.Updated)
	}

	after, err := repo.ListByOwner(ctx, "owner-a", ports.IncidentListQuery{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Items) != 1 || after.Items[0].ID != incID || after.Items[0].OwnerID != "owner-a" {
		t.Fatalf("post-reconcile=%+v", after.Items)
	}
}
