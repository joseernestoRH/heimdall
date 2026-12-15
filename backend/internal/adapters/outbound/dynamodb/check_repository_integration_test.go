package dynamodb_test

import (
	"context"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

func TestCheckRepositoryIntegration_PutListIdempotent(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          "us-east-1",
		Endpoint:        endpoint,
		AccessKeyID:     "local",
		SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	table := "heimdall-checks-it"
	if err := ddbadapter.EnsureChecksTable(ctx, client, table); err != nil {
		t.Fatalf("EnsureChecksTable: %v", err)
	}
	repo, err := ddbadapter.NewCheckRepository(client, table)
	if err != nil {
		t.Fatalf("NewCheckRepository: %v", err)
	}

	now := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	rec, err := check.NewRecord("mon-1", now, check.Healthy(200, time.Millisecond, now), 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, rec); err != nil {
		t.Fatalf("Put: %v", err)
	}
	// Same scheduledAt / check ID, different CheckedAt → still one record.
	rec2, err := check.NewRecord("mon-1", now, check.Healthy(200, time.Millisecond, now.Add(time.Second)), 7*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, rec2); err != nil {
		t.Fatalf("idempotent Put: %v", err)
	}
	listed, err := repo.ListByMonitor(ctx, "mon-1", 10)
	if err != nil {
		t.Fatalf("ListByMonitor: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != rec.ID {
		t.Fatalf("listed=%#v", listed)
	}
}

func TestCheckRepositoryIntegration_PagingContract(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          "us-east-1",
		Endpoint:        endpoint,
		AccessKeyID:     "local",
		SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	table := "heimdall-checks-paging-it"
	if err := ddbadapter.EnsureChecksTable(ctx, client, table); err != nil {
		t.Fatalf("EnsureChecksTable: %v", err)
	}
	repo, err := ddbadapter.NewCheckRepository(client, table)
	if err != nil {
		t.Fatalf("NewCheckRepository: %v", err)
	}
	base := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	repocontract.RunCheckRepositoryPaging(t, repo, base)
}
