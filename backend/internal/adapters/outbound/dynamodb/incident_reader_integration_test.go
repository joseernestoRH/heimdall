package dynamodb_test

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsdynamodb "github.com/aws/aws-sdk-go-v2/service/dynamodb"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb/types"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
)

// A pre-T009 incidents table (no owner GSIs) is upgraded in place by
// EnsureIncidentsTable, after which owner-scoped reads work.
func TestIncidentReaderIntegration_UpgradesPreT009Table(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	incTable, evTable := "heimdall-incidents-legacy", "heimdall-alert-events-legacy"
	if _, err := client.CreateTable(ctx, &awsdynamodb.CreateTableInput{
		TableName: aws.String(incTable),
		AttributeDefinitions: []types.AttributeDefinition{
			{AttributeName: aws.String("monitorId"), AttributeType: types.ScalarAttributeTypeS},
			{AttributeName: aws.String("incidentSk"), AttributeType: types.ScalarAttributeTypeS},
		},
		KeySchema: []types.KeySchemaElement{
			{AttributeName: aws.String("monitorId"), KeyType: types.KeyTypeHash},
			{AttributeName: aws.String("incidentSk"), KeyType: types.KeyTypeRange},
		},
		BillingMode: types.BillingModePayPerRequest,
	}); err != nil {
		t.Fatalf("create legacy table: %v", err)
	}
	if err := ddbadapter.EnsureIncidentsTable(ctx, client, incTable); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	desc, err := client.DescribeTable(ctx, &awsdynamodb.DescribeTableInput{TableName: aws.String(incTable)})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, gsi := range desc.Table.GlobalSecondaryIndexes {
		names[aws.ToString(gsi.IndexName)] = true
	}
	if !names["ownerOpenedAt-index"] || !names["ownerOpen-index"] {
		t.Fatalf("indexes after upgrade: %v", names)
	}
	// Idempotent on an upgraded table.
	if err := ddbadapter.EnsureIncidentsTable(ctx, client, incTable); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	if err := ddbadapter.EnsureAlertEventsTable(ctx, client, evTable); err != nil {
		t.Fatal(err)
	}
	repo, err := ddbadapter.NewIncidentRepository(client, incTable, evTable)
	if err != nil {
		t.Fatal(err)
	}
	repocontract.RunIncidentReader(t, repo, time.Now())
}
