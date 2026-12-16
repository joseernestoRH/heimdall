package dynamodb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func TestUpdateErrorClassification(t *testing.T) {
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

	const tableName = "heimdall-monitors-update-errors"
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, tableName); err != nil {
		t.Fatalf("EnsureMonitorsTable: %v", err)
	}

	repo, err := ddbadapter.NewMonitorRepository(client, tableName)
	if err != nil {
		t.Fatalf("NewMonitorRepository: %v", err)
	}

	t.Run("missing_monitor_not_found", func(t *testing.T) {
		m := sampleMonitor(t, "missing-update", "owner-a", time.Date(2026, 12, 13, 14, 0, 0, 0, time.UTC))
		if err := repo.Update(ctx, m); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("Update error = %v, want not found", err)
		}
	})

	t.Run("stale_version_conflict", func(t *testing.T) {
		base := sampleMonitor(t, "stale-update", "owner-a", time.Date(2026, 12, 13, 14, 1, 0, 0, time.UTC))
		if err := repo.Create(ctx, base); err != nil {
			t.Fatalf("Create: %v", err)
		}
		ok := base
		ok.Name = "ok"
		ok.UpdatedAt = base.UpdatedAt.Add(time.Minute)
		if err := repo.Update(ctx, ok); err != nil {
			t.Fatalf("first Update: %v", err)
		}
		stale := base
		stale.Name = "stale"
		if err := repo.Update(ctx, stale); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("stale Update error = %v, want conflict", err)
		}
	})

	t.Run("immutable_owner_conflict", func(t *testing.T) {
		base := sampleMonitor(t, "immutable-owner", "owner-a", time.Date(2026, 12, 13, 14, 2, 0, 0, time.UTC))
		if err := repo.Create(ctx, base); err != nil {
			t.Fatalf("Create: %v", err)
		}
		tampered := base
		tampered.OwnerID = "owner-b"
		tampered.Name = "should-not-apply"
		tampered.UpdatedAt = base.UpdatedAt.Add(time.Minute)
		if err := repo.Update(ctx, tampered); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("tampered Update error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, base.ID)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.OwnerID != "owner-a" || got.Name != "API" || got.Version != 1 {
			t.Fatalf("preserved state = owner=%q name=%q version=%d", got.OwnerID, got.Name, got.Version)
		}
	})

	t.Run("immutable_created_at_conflict", func(t *testing.T) {
		created := time.Date(2026, 12, 13, 14, 3, 0, 0, time.UTC)
		base := sampleMonitor(t, "immutable-created", "owner-a", created)
		if err := repo.Create(ctx, base); err != nil {
			t.Fatalf("Create: %v", err)
		}
		tampered := base
		tampered.CreatedAt = created.Add(3 * time.Hour)
		tampered.Name = "should-not-apply"
		tampered.UpdatedAt = created.Add(time.Minute)
		if err := repo.Update(ctx, tampered); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("createdAt tamper Update error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, base.ID)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if !got.CreatedAt.Equal(created) || got.Name != "API" || got.Version != 1 {
			t.Fatalf("preserved state = createdAt=%v name=%q version=%d", got.CreatedAt, got.Name, got.Version)
		}
	})
}

func TestInfrastructureErrorsCreateAndUpdate(t *testing.T) {
	ctx := context.Background()
	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region:          "us-east-1",
		Endpoint:        "http://127.0.0.1:1",
		AccessKeyID:     "local",
		SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	repo, err := ddbadapter.NewMonitorRepository(client, "heimdall-monitors")
	if err != nil {
		t.Fatalf("NewMonitorRepository: %v", err)
	}

	createErr := repo.Create(ctx, sampleMonitor(t, "down-create", "owner-a", time.Date(2026, 12, 13, 14, 4, 0, 0, time.UTC)))
	assertInfraError(t, createErr, "Create")

	updateErr := repo.Update(ctx, sampleMonitor(t, "down-update", "owner-a", time.Date(2026, 12, 13, 14, 5, 0, 0, time.UTC)))
	assertInfraError(t, updateErr, "Update")
}

func TestPrivateMonitorCreateGetUpdate(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	const tableName = "heimdall-monitors-private-crud"
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, tableName); err != nil {
		t.Fatalf("EnsureMonitorsTable: %v", err)
	}
	repo, err := ddbadapter.NewMonitorRepository(client, tableName)
	if err != nil {
		t.Fatalf("NewMonitorRepository: %v", err)
	}

	createdAt := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)
	base, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "priv-1", OwnerID: "owner-a", Name: "Private",
		Execution: monitor.ExecutionPrivateAgent, AgentID: "agent-1", Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: createdAt, CreatedAt: createdAt, UpdatedAt: createdAt, Version: 1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	if err := repo.Create(ctx, base); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.GetByID(ctx, base.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Execution != monitor.ExecutionPrivateAgent || got.URL != "" || got.AgentID != "agent-1" || got.Alias != "ready" {
		t.Fatalf("got=%#v", got)
	}

	updated := got
	updated.Alias = "ready_2"
	updated.Name = "Private 2"
	updated.UpdatedAt = createdAt.Add(time.Minute)
	if err := repo.Update(ctx, updated); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err = repo.GetByID(ctx, base.ID)
	if err != nil {
		t.Fatalf("GetByID after update: %v", err)
	}
	if got.Version != 2 || got.Alias != "ready_2" || got.Name != "Private 2" || got.Execution != monitor.ExecutionPrivateAgent {
		t.Fatalf("updated=%#v", got)
	}
	if err := repo.Delete(ctx, base.ID, 2); err != nil {
		t.Fatalf("Delete: %v", err)
	}
}
