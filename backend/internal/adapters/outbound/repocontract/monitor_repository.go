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

// Options customizes contract execution for adapter consistency models.
type Options struct {
	// WaitForOwnerCount optionally waits until ListByOwner reports at least
	// wantCount items (for eventually consistent GSIs). Memory adapters leave nil.
	WaitForOwnerCount func(t *testing.T, ctx context.Context, repo ports.MonitorRepository, ownerID string, wantCount int)
}

// RunMonitorRepository exercises behavioral contracts shared by monitor repository
// adapters. Infrastructure failure scenarios stay in adapter-specific tests.
func RunMonitorRepository(t *testing.T, repo ports.MonitorRepository) {
	t.Helper()
	RunMonitorRepositoryWithOptions(t, repo, Options{})
}

// RunMonitorRepositoryWithOptions is RunMonitorRepository with adapter options.
func RunMonitorRepositoryWithOptions(t *testing.T, repo ports.MonitorRepository, opts Options) {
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

	t.Run("list_monitor_ids_sweep_includes_paused", func(t *testing.T) {
		created := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
		active := mustMonitor(t, uniqueID(t, "active"), "owner-sweep", created)
		paused := mustMonitor(t, uniqueID(t, "paused"), "owner-sweep", created)
		paused.Enabled = false
		paused.NextCheckAt = time.Time{}
		for _, m := range []monitor.Monitor{active, paused} {
			if err := repo.Create(ctx, m); err != nil {
				t.Fatalf("Create %s: %v", m.ID, err)
			}
		}
		seen := map[string]int{}
		cursor := ""
		for pages := 0; ; pages++ {
			if pages > 10_000 {
				t.Fatal("sweep did not terminate")
			}
			page, err := repo.ListMonitorIDs(ctx, cursor, 2)
			if err != nil {
				t.Fatalf("ListMonitorIDs: %v", err)
			}
			if len(page.IDs) > 2 {
				t.Fatalf("page size %d exceeds limit", len(page.IDs))
			}
			for _, id := range page.IDs {
				seen[id]++
			}
			if page.NextCursor == "" {
				break
			}
			if page.NextCursor == cursor {
				t.Fatal("cursor did not progress")
			}
			cursor = page.NextCursor
		}
		for _, id := range []string{active.ID, paused.ID} {
			if seen[id] != 1 {
				t.Fatalf("id %s seen %d times, want once", id, seen[id])
			}
		}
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

	t.Run("list_due_and_claim", func(t *testing.T) {
		dueAt := time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC)
		id := uniqueID(t, "due")
		m := mustMonitor(t, id, "owner-due", dueAt)
		if err := repo.Create(ctx, m); err != nil {
			t.Fatalf("Create: %v", err)
		}
		waitOwner := opts.WaitForOwnerCount
		if waitOwner != nil {
			// Give sparse due GSI a moment when eventually consistent.
			deadline := time.Now().Add(5 * time.Second)
			for {
				due, err := repo.ListDue(ctx, dueAt, 10)
				if err != nil {
					t.Fatalf("ListDue: %v", err)
				}
				found := false
				for _, d := range due {
					if d.ID == id {
						found = true
						break
					}
				}
				if found {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("ListDue did not observe monitor")
				}
				time.Sleep(50 * time.Millisecond)
			}
		} else {
			due, err := repo.ListDue(ctx, dueAt, 10)
			if err != nil {
				t.Fatalf("ListDue: %v", err)
			}
			found := false
			for _, d := range due {
				if d.ID == id {
					found = true
					break
				}
			}
			if !found {
				t.Fatal("ListDue missing monitor")
			}
		}
		next := dueAt.Add(30 * time.Second)
		claimed, err := repo.ClaimDue(ctx, id, dueAt, next, m.Version)
		if err != nil {
			t.Fatalf("ClaimDue: %v", err)
		}
		if claimed.URL != m.URL {
			t.Fatalf("claimed URL=%q want %q", claimed.URL, m.URL)
		}
		if claimed.Version != m.Version {
			t.Fatalf("claim must not bump version: got %d want %d", claimed.Version, m.Version)
		}
		gotAfterClaim, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID after claim: %v", err)
		}
		if gotAfterClaim.Version != m.Version {
			t.Fatalf("stored version after claim=%d want %d", gotAfterClaim.Version, m.Version)
		}
		if _, err := repo.ClaimDue(ctx, id, dueAt, next, m.Version); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("second ClaimDue error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if !got.NextCheckAt.Equal(next) {
			t.Fatalf("NextCheckAt=%v want %v", got.NextCheckAt, next)
		}
	})

	t.Run("claim_rejects_stale_configuration_version", func(t *testing.T) {
		dueAt := time.Date(2026, 12, 13, 11, 30, 0, 0, time.UTC)
		id := uniqueID(t, "stale-cfg")
		m := mustMonitor(t, id, "owner-stale", dueAt)
		if err := repo.Create(ctx, m); err != nil {
			t.Fatalf("Create: %v", err)
		}
		updated := m
		updated.URL = "https://example.com/after-update"
		updated.Interval = 60 * time.Second
		updated.Timeout = 3 * time.Second
		updated.UpdatedAt = dueAt.Add(time.Minute)
		if err := repo.Update(ctx, updated); err != nil {
			t.Fatalf("Update: %v", err)
		}
		// Simulate stale ListDue projection still carrying pre-update version + fields.
		next := dueAt.Add(30 * time.Second)
		if _, err := repo.ClaimDue(ctx, id, dueAt, next, m.Version); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("ClaimDue stale version error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.Version != 2 {
			t.Fatalf("version=%d want 2", got.Version)
		}
		if !got.NextCheckAt.Equal(dueAt) {
			t.Fatalf("NextCheckAt advanced despite stale claim: %v", got.NextCheckAt)
		}
		claimed, err := repo.ClaimDue(ctx, id, dueAt, next, got.Version)
		if err != nil {
			t.Fatalf("ClaimDue current version: %v", err)
		}
		if claimed.URL != "https://example.com/after-update" {
			t.Fatalf("ALL_OLD URL=%q", claimed.URL)
		}
		if claimed.Interval != 60*time.Second || claimed.Timeout != 3*time.Second {
			t.Fatalf("ALL_OLD interval=%v timeout=%v", claimed.Interval, claimed.Timeout)
		}
		if claimed.Version != 2 {
			t.Fatalf("claim must not bump version: %d", claimed.Version)
		}
	})

	t.Run("delete_success", func(t *testing.T) {
		id := uniqueID(t, "delete-ok")
		m := mustMonitor(t, id, "owner-a", time.Date(2026, 12, 13, 10, 3, 30, 0, time.UTC))
		if err := repo.Create(ctx, m); err != nil {
			t.Fatalf("Create: %v", err)
		}
		if err := repo.Delete(ctx, id, m.Version); err != nil {
			t.Fatalf("Delete: %v", err)
		}
		if _, err := repo.GetByID(ctx, id); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("GetByID after Delete error = %v, want not found", err)
		}
	})

	t.Run("delete_stale_version", func(t *testing.T) {
		id := uniqueID(t, "delete-stale")
		m := mustMonitor(t, id, "owner-a", time.Date(2026, 12, 13, 10, 3, 45, 0, time.UTC))
		if err := repo.Create(ctx, m); err != nil {
			t.Fatalf("Create: %v", err)
		}
		updated := m
		updated.Name = "after-update"
		updated.UpdatedAt = m.UpdatedAt.Add(time.Minute)
		if err := repo.Update(ctx, updated); err != nil {
			t.Fatalf("Update: %v", err)
		}
		if err := repo.Delete(ctx, id, m.Version); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("stale Delete error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.Version != 2 || got.Name != "after-update" {
			t.Fatalf("after stale delete got name=%q version=%d", got.Name, got.Version)
		}
	})

	t.Run("delete_not_found", func(t *testing.T) {
		if err := repo.Delete(ctx, uniqueID(t, "delete-missing"), 1); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("Delete error = %v, want not found", err)
		}
	})

	t.Run("immutable_owner_id", func(t *testing.T) {
		id := uniqueID(t, "immutable-owner")
		created := time.Date(2026, 12, 13, 10, 4, 0, 0, time.UTC)
		base := mustMonitor(t, id, "owner-a", created)
		if err := repo.Create(ctx, base); err != nil {
			t.Fatalf("Create: %v", err)
		}
		tampered := base
		tampered.OwnerID = "owner-b"
		tampered.Name = "renamed"
		tampered.UpdatedAt = created.Add(time.Minute)
		if err := repo.Update(ctx, tampered); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("owner tamper Update error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.OwnerID != "owner-a" || got.Name != "API" || got.Version != 1 {
			t.Fatalf("after owner tamper got owner=%q name=%q version=%d", got.OwnerID, got.Name, got.Version)
		}
	})

	t.Run("immutable_created_at", func(t *testing.T) {
		id := uniqueID(t, "immutable-created")
		created := time.Date(2026, 12, 13, 10, 5, 0, 0, time.UTC)
		base := mustMonitor(t, id, "owner-a", created)
		if err := repo.Create(ctx, base); err != nil {
			t.Fatalf("Create: %v", err)
		}
		tampered := base
		tampered.CreatedAt = created.Add(2 * time.Hour)
		tampered.Name = "renamed"
		tampered.UpdatedAt = created.Add(time.Minute)
		if err := repo.Update(ctx, tampered); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("createdAt tamper Update error = %v, want conflict", err)
		}
		got, err := repo.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if !got.CreatedAt.Equal(created) || got.Name != "API" || got.Version != 1 {
			t.Fatalf("after createdAt tamper got createdAt=%v name=%q version=%d", got.CreatedAt, got.Name, got.Version)
		}
	})

	t.Run("list_by_owner_pagination", func(t *testing.T) {
		runListPaginationContract(t, ctx, repo, opts)
	})

	t.Run("list_invalid_cursor", func(t *testing.T) {
		owner := uniqueID(t, "bad-cursor-owner")
		_, err := repo.ListByOwner(ctx, owner, 2, "%%%not-a-cursor%%%")
		if err == nil {
			t.Fatal("ListByOwner invalid cursor: want error")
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

func runListPaginationContract(t *testing.T, ctx context.Context, repo ports.MonitorRepository, opts Options) {
	t.Helper()

	owner := uniqueID(t, "owner")
	other := uniqueID(t, "other")
	sameInstant := time.Date(2026, 12, 13, 11, 0, 0, 0, time.UTC)

	// Mix equal timestamps and increasing timestamps for deterministic order.
	wantIDs := []string{
		uniqueID(t, "a"),
		uniqueID(t, "b"),
		uniqueID(t, "c"),
		uniqueID(t, "d"),
	}
	// Lexicographic ID order at the same timestamp matters for ties.
	sameTS := []string{wantIDs[1], wantIDs[0], wantIDs[2]} // create out of order
	for _, id := range sameTS {
		if err := repo.Create(ctx, mustMonitor(t, id, owner, sameInstant)); err != nil {
			t.Fatalf("Create %s: %v", id, err)
		}
	}
	later := mustMonitor(t, wantIDs[3], owner, sameInstant.Add(time.Second))
	if err := repo.Create(ctx, later); err != nil {
		t.Fatalf("Create later: %v", err)
	}
	foreign := mustMonitor(t, uniqueID(t, "foreign"), other, sameInstant)
	if err := repo.Create(ctx, foreign); err != nil {
		t.Fatalf("Create foreign: %v", err)
	}

	waitForOwnerCount(t, ctx, repo, opts, owner, 4)

	// Same createdAt sorts by monitor ID ascending, then later timestamp.
	sortedSame := append([]string{}, wantIDs[0], wantIDs[1], wantIDs[2])
	sortStrings(sortedSame)
	orderedWant := append(append([]string{}, sortedSame...), wantIDs[3])

	page1, err := repo.ListByOwner(ctx, owner, 2, "")
	if err != nil {
		t.Fatalf("ListByOwner page1: %v", err)
	}
	if len(page1.Items) != 2 || page1.NextCursor == "" {
		t.Fatalf("page1 items=%d cursor=%q", len(page1.Items), page1.NextCursor)
	}
	if page1.Items[0].ID != orderedWant[0] || page1.Items[1].ID != orderedWant[1] {
		t.Fatalf("page1 order = %s,%s want %s,%s", page1.Items[0].ID, page1.Items[1].ID, orderedWant[0], orderedWant[1])
	}

	page2, err := repo.ListByOwner(ctx, owner, 2, page1.NextCursor)
	if err != nil {
		t.Fatalf("ListByOwner page2: %v", err)
	}
	if len(page2.Items) != 2 {
		t.Fatalf("page2 items=%d (exact page-size multiple should finish on this page or next empty cursor)", len(page2.Items))
	}
	if page2.Items[0].ID != orderedWant[2] || page2.Items[1].ID != orderedWant[3] {
		t.Fatalf("page2 order = %s,%s want %s,%s", page2.Items[0].ID, page2.Items[1].ID, orderedWant[2], orderedWant[3])
	}

	seen := map[string]struct{}{}
	var collected []string
	for _, page := range []ports.MonitorListPage{page1, page2} {
		for _, item := range page.Items {
			if item.OwnerID != owner {
				t.Fatalf("cross-owner item %s owner=%s", item.ID, item.OwnerID)
			}
			if _, ok := seen[item.ID]; ok {
				t.Fatalf("duplicate item across pages: %s", item.ID)
			}
			seen[item.ID] = struct{}{}
			collected = append(collected, item.ID)
		}
	}
	if len(collected) != 4 {
		t.Fatalf("collected %d items, want 4: %v", len(collected), collected)
	}
	for i, id := range orderedWant {
		if collected[i] != id {
			t.Fatalf("collected[%d]=%s want %s (full=%v)", i, collected[i], id, collected)
		}
	}

	// Exact page-size multiple: next page after full second page should be empty.
	if page2.NextCursor != "" {
		page3, err := repo.ListByOwner(ctx, owner, 2, page2.NextCursor)
		if err != nil {
			t.Fatalf("ListByOwner page3: %v", err)
		}
		if len(page3.Items) != 0 || page3.NextCursor != "" {
			t.Fatalf("page3 after exact multiple = %#v, want empty", page3)
		}
	}
}

func waitForOwnerCount(t *testing.T, ctx context.Context, repo ports.MonitorRepository, opts Options, ownerID string, wantCount int) {
	t.Helper()
	if opts.WaitForOwnerCount != nil {
		opts.WaitForOwnerCount(t, ctx, repo, ownerID, wantCount)
		return
	}
	page, err := repo.ListByOwner(ctx, ownerID, ports.MaxMonitorListLimit, "")
	if err != nil {
		t.Fatalf("ListByOwner wait: %v", err)
	}
	if len(page.Items) < wantCount {
		t.Fatalf("ListByOwner count=%d, want >= %d", len(page.Items), wantCount)
	}
}

// WaitForOwnerCountPoll is a bounded GSI consistency helper for DynamoDB Local.
func WaitForOwnerCountPoll(timeout time.Duration) func(t *testing.T, ctx context.Context, repo ports.MonitorRepository, ownerID string, wantCount int) {
	return func(t *testing.T, ctx context.Context, repo ports.MonitorRepository, ownerID string, wantCount int) {
		t.Helper()
		deadline := time.Now().Add(timeout)
		var last int
		for {
			page, err := repo.ListByOwner(ctx, ownerID, ports.MaxMonitorListLimit, "")
			if err != nil {
				t.Fatalf("ListByOwner poll: %v", err)
			}
			last = len(page.Items)
			if last >= wantCount {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for owner %s list count>=%d (last=%d)", ownerID, wantCount, last)
			}
			select {
			case <-ctx.Done():
				t.Fatalf("context done waiting for list: %v", ctx.Err())
			case <-time.After(25 * time.Millisecond):
			}
		}
	}
}

func sortStrings(values []string) {
	for i := 0; i < len(values); i++ {
		for j := i + 1; j < len(values); j++ {
			if values[j] < values[i] {
				values[i], values[j] = values[j], values[i]
			}
		}
	}
}

func uniqueID(t *testing.T, suffix string) string {
	t.Helper()
	safe := strings.ReplaceAll(t.Name(), "/", "-")
	return fmt.Sprintf("%s-%s", safe, suffix)
}

func mustMonitor(t *testing.T, id, owner string, created time.Time) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:          id,
		OwnerID:     owner,
		Name:        "API",
		URL:         "https://example.com/health",
		Interval:    30 * time.Second,
		Timeout:     5 * time.Second,
		Enabled:     true,
		NextCheckAt: created,
		CreatedAt:   created,
		UpdatedAt:   created,
		Version:     1,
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
		got.ExecutionMode() != want.ExecutionMode() ||
		got.AgentID != want.AgentID ||
		got.Alias != want.Alias ||
		got.URL != want.URL ||
		got.Interval != want.Interval ||
		got.Timeout != want.Timeout ||
		got.Enabled != want.Enabled ||
		got.Version != want.Version ||
		!got.CreatedAt.Equal(want.CreatedAt) ||
		!got.UpdatedAt.Equal(want.UpdatedAt) ||
		!got.NextCheckAt.Equal(want.NextCheckAt) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}
