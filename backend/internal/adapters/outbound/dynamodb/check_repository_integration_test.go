package dynamodb_test

import (
	"context"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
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

// Exercises the summary use case against DynamoDB Local: the newest eligible
// check sits behind >100 canceled checks and >500 logically expired items,
// so the adapter returns an empty page with a continuation cursor first.
func TestCheckRepositoryIntegration_StatusSearchAcrossCanceledAndEmptyPages(t *testing.T) {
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
	table := "heimdall-checks-status-it"
	if err := ddbadapter.EnsureChecksTable(ctx, client, table); err != nil {
		t.Fatalf("EnsureChecksTable: %v", err)
	}
	checks, err := ddbadapter.NewCheckRepository(client, table)
	if err != nil {
		t.Fatalf("NewCheckRepository: %v", err)
	}

	now := time.Now().UTC().Truncate(time.Second)
	monitors := memory.NewMonitorRepository()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mon-status", OwnerID: "owner-a", Name: "status", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		CreatedAt: now.Add(-48 * time.Hour), UpdatedAt: now.Add(-48 * time.Hour), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}

	put := func(at time.Time, res check.Result, retention time.Duration) {
		t.Helper()
		r, err := check.NewRecord(m.ID, at, res, retention)
		if err != nil {
			t.Fatal(err)
		}
		if err := checks.Put(ctx, r); err != nil {
			t.Fatalf("Put: %v", err)
		}
	}
	eligibleAt := now.Add(-5 * time.Hour)
	put(eligibleAt, check.Unhealthy(check.ReasonTimeout, nil, time.Millisecond, now), 24*time.Hour)
	at := eligibleAt
	for i := 0; i < 150; i++ {
		at = at.Add(time.Second)
		put(at, check.Unhealthy(check.ReasonCanceled, nil, 0, now), 24*time.Hour)
	}
	// Newest items: already logically expired (CheckedAt long ago, short TTL).
	for i := 0; i < 600; i++ {
		at = at.Add(time.Second)
		put(at, check.Healthy(200, time.Millisecond, now.Add(-72*time.Hour)), time.Hour)
	}

	first, err := checks.ListPage(ctx, m.ID, ports.CheckQuery{From: now.Add(-24 * time.Hour), To: now, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 0 || first.NextCursor == "" || first.Scanned == 0 {
		t.Fatalf("first page items=%d cursor=%q scanned=%d; want empty page with cursor", len(first.Items), first.NextCursor, first.Scanned)
	}

	uc := usecases.NewGetMonitorSummary(monitors, checks, nil, 24*time.Hour)
	got, err := uc.Execute(ctx, usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: m.ID, Window: 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != check.StatusUnhealthy || got.StatusResolution != usecases.StatusResolved {
		t.Fatalf("status=%q resolution=%q", got.Status, got.StatusResolution)
	}
	if got.LatestCheck == nil || !got.LatestCheck.ScheduledAt.Equal(eligibleAt) {
		t.Fatalf("latest=%+v", got.LatestCheck)
	}
	if !got.Coverage.Complete || got.Summary.Eligible != 1 || got.Summary.Excluded != 150 {
		t.Fatalf("coverage=%+v summary=%+v", got.Coverage, got.Summary)
	}

	tight := usecases.NewGetMonitorSummaryWithLimits(monitors, checks, nil, 24*time.Hour, usecases.HistoryLimits{StatusMaxPages: 1, SummaryMaxPages: 1})
	got, err = tight.Execute(ctx, usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: m.ID, Window: 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != check.StatusUnknown || got.Coverage.TruncatedReason != usecases.TruncatedPageLimit {
		t.Fatalf("status=%q coverage=%+v want unknown + page_limit", got.Status, got.Coverage)
	}
}
