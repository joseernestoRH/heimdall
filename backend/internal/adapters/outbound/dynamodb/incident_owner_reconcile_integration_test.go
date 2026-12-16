package dynamodb_test

import (
	"bytes"
	"context"
	"encoding/json"
	"hash/crc32"
	"io"
	"maps"
	"net/http"
	"strconv"
	"strings"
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
	opts := client.Options()
	fixture := &incidentFixtureClient{HTTPClient: opts.HTTPClient}
	opts.HTTPClient = fixture
	client = awsdynamodb.New(opts)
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
	const monitors = "heimdall-monitors-reconcile"
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, monitors); err != nil {
		t.Fatal(err)
	}
	monitorRepo, err := ddbadapter.NewMonitorRepository(client, monitors)
	if err != nil {
		t.Fatal(err)
	}
	if err := monitorRepo.Create(ctx, sampleMonitor(t, monID, "owner-a", opened)); err != nil {
		t.Fatal(err)
	}
	repo.SetMonitorOwnerLookup(func(ctx context.Context, monitorID string) (string, error) {
		m, err := monitorRepo.GetByID(ctx, monitorID)
		return m.OwnerID, err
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

	dataset, err := ddbadapter.MigrationDataset(ctx, client, monitors, incTable)
	if err != nil {
		t.Fatal(err)
	}
	store, err := ddbadapter.NewMigrationStore(client, incTable)
	if err != nil {
		t.Fatal(err)
	}
	cp := ddbadapter.MigrationRecord{
		Dataset: dataset, Version: ddbadapter.IncidentMigrationVersion,
		Completed: true, Examined: 2, Updated: 1, Unattributable: 1,
	}
	check := func(dataset string, want bool) {
		t.Helper()
		got, err := ddbadapter.VerifiedIncidentMigration(ctx, client, incTable, dataset)
		if err != nil || got != want {
			t.Fatalf("verified=%v want=%v err=%v", got, want, err)
		}
	}
	check(dataset, false)
	if err := store.PutMarker(ctx, cp); err != nil {
		t.Fatal(err)
	}
	check(dataset, false) // A compatibility marker, even with the right dataset, cannot open the gate.
	attempt, err := repo.BeginIncidentMigration(ctx, dataset)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.VerifyAndMarkIncidentMigration(ctx, monitors, dataset, attempt, 1); err == nil {
		t.Fatal("missing checkpoint accepted")
	}
	if err := store.SaveCheckpoint(ctx, cp); err != nil {
		t.Fatal(err)
	}
	// Even with a finished checkpoint, the verifier must reject a skipped
	// legacy row, a foreign owner, or a bad sparse index attribute.
	for _, owner := range []string{"", "wrong-owner", "owner-a"} {
		row := maps.Clone(item)
		if owner != "" {
			row["ownerId"] = &types.AttributeValueMemberS{Value: owner}
		}
		if owner == "owner-a" {
			row["openOwnerId"] = &types.AttributeValueMemberS{Value: owner}
		}
		if _, err := client.PutItem(ctx, &awsdynamodb.PutItemInput{TableName: &incTable, Item: row}); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.VerifyAndMarkIncidentMigration(ctx, monitors, dataset, attempt, 1); err == nil {
			t.Fatal("invalid incident ownership accepted")
		}
		check(dataset, false)
	}
	item["state"] = &types.AttributeValueMemberS{Value: string(incident.StateOpen)}
	if _, err := client.PutItem(ctx, &awsdynamodb.PutItemInput{TableName: &incTable, Item: item}); err != nil {
		t.Fatal(err)
	}
	if page, err := repo.ReconcileMissingOwnerAttributes(ctx, "", 50); err != nil || page.Updated != 1 {
		t.Fatalf("open incident reconcile=%+v err=%v", page, err)
	}
	fixture.indexUpdating = true
	if _, err := repo.VerifyAndMarkIncidentMigration(ctx, monitors, dataset, attempt, 1); err == nil || !strings.Contains(err.Error(), "not ACTIVE") {
		t.Fatalf("expected inactive index failure, got %v", err)
	}
	check(dataset, false)
	fixture.indexUpdating = false
	counts, err := repo.VerifyAndMarkIncidentMigration(ctx, monitors, dataset, attempt, 1)
	if err != nil || counts.Owned != 1 || counts.Open != 1 || counts.Unattributable != 1 {
		t.Fatalf("verification counts=%+v err=%v", counts, err)
	}
	check(dataset, true)
	check("foreign", false)
	marker, err := client.GetItem(ctx, &awsdynamodb.GetItemInput{
		TableName: &incTable, ConsistentRead: aws.Bool(true),
		Key: map[string]types.AttributeValue{
			"monitorId":  &types.AttributeValueMemberS{Value: ddbadapter.MigrationPartitionValue},
			"incidentSk": &types.AttributeValueMemberS{Value: ddbadapter.MigrationMarkerSK},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	for attr, bad := range map[string]types.AttributeValue{
		"migrationVersion": &types.AttributeValueMemberS{Value: "old"},
		"conflicts":        &types.AttributeValueMemberN{Value: "1"},
		"completed":        &types.AttributeValueMemberBOOL{Value: false},
		"dryRun":           &types.AttributeValueMemberBOOL{Value: true},
		"cursor":           &types.AttributeValueMemberS{Value: "partial"},
		"verifiedOpen":     &types.AttributeValueMemberN{Value: "2"},
	} {
		broken := maps.Clone(marker.Item)
		broken[attr] = bad
		if _, err := client.PutItem(ctx, &awsdynamodb.PutItemInput{TableName: &incTable, Item: broken}); err != nil {
			t.Fatal(err)
		}
		check(dataset, false)
	}
	if _, err := repo.BeginIncidentMigration(ctx, dataset); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.VerifyAndMarkIncidentMigration(ctx, monitors, dataset, attempt, 1); err == nil {
		t.Fatal("superseded attempt replaced the current marker")
	}
	check(dataset, false)
}

// DynamoDB Local 2.5.2 omits TableId. Supply it and allow a simulated GSI
// transition; all scans, conditional writes and GSI reads still use Local.
type incidentFixtureClient struct {
	awsdynamodb.HTTPClient
	indexUpdating bool
}

func (c incidentFixtureClient) Do(req *http.Request) (*http.Response, error) {
	resp, err := c.HTTPClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.HasSuffix(req.Header.Get("X-Amz-Target"), ".DescribeTable") {
		return resp, err
	}
	defer resp.Body.Close()
	var out struct{ Table map[string]any }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	out.Table["TableId"] = "test-id-" + out.Table["TableName"].(string)
	if c.indexUpdating {
		out.Table["GlobalSecondaryIndexes"].([]any)[0].(map[string]any)["IndexStatus"] = "UPDATING"
	}
	body, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	resp.ContentLength = int64(len(body))
	resp.Header.Set("X-Amz-Crc32", strconv.FormatUint(uint64(crc32.ChecksumIEEE(body)), 10))
	return resp, nil
}
