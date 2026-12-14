package dynamodb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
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
		tampered.UpdatedAt = base.UpdatedAt.Add(time.Minute)
		if err := repo.Update(ctx, tampered); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("tampered Update error = %v, want conflict", err)
		}
	})
}

func TestCreateInfrastructureError(t *testing.T) {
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
	err = repo.Create(ctx, sampleMonitor(t, "down", "owner-a", time.Date(2026, 12, 13, 14, 3, 0, 0, time.UTC)))
	if err == nil {
		t.Fatal("Create: want infrastructure error")
	}
	if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("Create unexpected sentinel: %v", err)
	}
}
