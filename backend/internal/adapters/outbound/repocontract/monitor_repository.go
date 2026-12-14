package repocontract

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// RunMonitorRepository exercises behavioral contracts shared by monitor repository
// adapters. Infrastructure failure scenarios stay in adapter-specific tests.
func RunMonitorRepository(t *testing.T, repo ports.MonitorRepository) {
	t.Helper()
	ctx := context.Background()

	t.Run("create_get_roundtrip", func(t *testing.T) {
		id := uniqueID(t, "create-get")
		want := mustMonitor(t, id, "owner-a", time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC))
		if err := repo.Create(ctx, want); err != nil {
			t.Fatalf("Create: %v", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		assertMonitorsEqual(t, got, want)
	})

	t.Run("get_not_found", func(t *testing.T) {
		_, err := repo.GetByID(ctx, uniqueID(t, "missing"))
		if !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("GetByID error = %v, want not found", err)
		}
	})

	t.Run("duplicate_create_conflict", func(t *testing.T) {
		id := uniqueID(t, "dup")
		m := mustMonitor(t, id, "owner-a", time.Date(2026, 12, 13, 10, 1, 0, 0, time.UTC))
		if err := repo.Create(ctx, m); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if err := repo.Create(ctx, m); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("duplicate Create error = %v, want conflict", err)
		}
	})

	t.Run("optimistic_lock", func(t *testing.T) {
		id := uniqueID(t, "lock")
		base := mustMonitor(t, id, "owner-a", time.Date(2026, 12, 13, 10, 2, 0, 0, time.UTC))
		if err := repo.Create(ctx, base); err != nil {
			t.Fatalf("Create: %v", err)
		}
		first := base
		first.Name = "first-write"
		first.UpdatedAt = base.UpdatedAt.Add(time.Minute)
		if err := repo.Update(ctx, first); err != nil {
			t.Fatalf("first Update: %v", err)
		}
		stale := base
		stale.Name = "stale"
		stale.UpdatedAt = base.UpdatedAt.Add(2 * time.Minute)
		if err := repo.Update(ctx, stale); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("stale Update error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.Name != "first-write" || got.Version != 2 {
			t.Fatalf("after conflict got name=%q version=%d", got.Name, got.Version)
		}
	})

	t.Run("update_not_found", func(t *testing.T) {
		m := mustMonitor(t, uniqueID(t, "update-missing"), "owner-a", time.Date(2026, 12, 13, 10, 3, 0, 0, time.UTC))
		if err := repo.Update(ctx, m); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("Update error = %v, want not found", err)
		}
	})

	t.Run("immutable_owner_and_created_at", func(t *testing.T) {
		id := uniqueID(t, "immutable")
		created := time.Date(2026, 12, 13, 10, 4, 0, 0, time.UTC)
		base := mustMonitor(t, id, "owner-a", created)
		if err := repo.Create(ctx, base); err != nil {
			t.Fatalf("Create: %v", err)
		}
		tampered := base
		tampered.OwnerID = "owner-b"
		tampered.UpdatedAt = created.Add(time.Minute)
		if err := repo.Update(ctx, tampered); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("owner tamper Update error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.OwnerID != "owner-a" {
			t.Fatalf("OwnerID = %q, want owner-a", got.OwnerID)
		}
	})

	t.Run("list_by_owner_pagination", func(t *testing.T) {
		owner := uniqueID(t, "owner")
		other := uniqueID(t, "other")
		base := time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC)
		for i := 0; i < 5; i++ {
			m := mustMonitor(t, fmt.Sprintf("%s-%d", uniqueID(t, "list"), i), owner, base.Add(time.Duration(i)*time.Second))
			if err := repo.Create(ctx, m); err != nil {
				t.Fatalf("Create list %d: %v", i, err)
			}
		}
		foreign := mustMonitor(t, uniqueID(t, "foreign"), other, base)
		if err := repo.Create(ctx, foreign); err != nil {
			t.Fatalf("Create foreign: %v", err)
		}

		page1, err := repo.ListByOwner(ctx, owner, 2, "")
		if err != nil {
			t.Fatalf("ListByOwner page1: %v", err)
		}
		if len(page1.Items) != 2 || page1.NextCursor == "" {
			t.Fatalf("page1 items=%d cursor=%q", len(page1.Items), page1.NextCursor)
		}
		page2, err := repo.ListByOwner(ctx, owner, 2, page1.NextCursor)
		if err != nil {
			t.Fatalf("ListByOwner page2: %v", err)
		}
		if len(page2.Items) != 2 {
			t.Fatalf("page2 items=%d", len(page2.Items))
		}
		page3, err := repo.ListByOwner(ctx, owner, 2, page2.NextCursor)
		if err != nil {
			t.Fatalf("ListByOwner page3: %v", err)
		}
		if len(page3.Items) != 1 || page3.NextCursor != "" {
			t.Fatalf("page3 = %#v", page3)
		}
		for _, page := range []ports.MonitorListPage{page1, page2, page3} {
			for _, item := range page.Items {
				if item.OwnerID != owner {
					t.Fatalf("cross-owner item %s owner=%s", item.ID, item.OwnerID)
				}
			}
		}
	})

	t.Run("canceled_context", func(t *testing.T) {
		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		m := mustMonitor(t, uniqueID(t, "cancel"), "owner-a", time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC))
		if err := repo.Create(canceled, m); !errors.Is(err, context.Canceled) {
			t.Fatalf("Create error = %v, want canceled", err)
		}
	})
}

func uniqueID(t *testing.T, suffix string) string {
	t.Helper()
	safe := strings.ReplaceAll(t.Name(), "/", "-")
	return fmt.Sprintf("%s-%s", safe, suffix)
}

func mustMonitor(t *testing.T, id, owner string, created time.Time) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:        id,
		OwnerID:   owner,
		Name:      "API",
		URL:       "https://example.com/health",
		Interval:  30 * time.Second,
		Timeout:   5 * time.Second,
		Enabled:   true,
		CreatedAt: created,
		UpdatedAt: created,
		Version:   1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	return m
}

func assertMonitorsEqual(t *testing.T, got, want monitor.Monitor) {
	t.Helper()
	if got.ID != want.ID ||
		got.OwnerID != want.OwnerID ||
		got.Name != want.Name ||
		got.URL != want.URL ||
		got.Interval != want.Interval ||
		got.Timeout != want.Timeout ||
		got.Enabled != want.Enabled ||
		got.Version != want.Version ||
		!got.CreatedAt.Equal(want.CreatedAt) ||
		!got.UpdatedAt.Equal(want.UpdatedAt) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}
