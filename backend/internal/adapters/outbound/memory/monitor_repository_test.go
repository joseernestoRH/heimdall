package memory

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func sampleMonitor(t *testing.T, id string) monitor.Monitor {
	t.Helper()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:        id,
		OwnerID:   "owner-1",
		Name:      "API",
		URL:       "https://example.com",
		Interval:  30 * time.Second,
		Timeout:   5 * time.Second,
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
		Version:   1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	return m
}

func TestMonitorRepositoryConcurrentCreate(t *testing.T) {
	repo := NewMonitorRepository()
	const n = 32
	var wg sync.WaitGroup
	wg.Add(n)
	errCh := make(chan error, n)

	for i := 0; i < n; i++ {
		go func(i int) {
			defer wg.Done()
			errCh <- repo.Create(context.Background(), sampleMonitor(t, fmt.Sprintf("mon-%d", i)))
		}(i)
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent Create: %v", err)
		}
	}

	for i := 0; i < n; i++ {
		if _, err := repo.GetByID(context.Background(), fmt.Sprintf("mon-%d", i)); err != nil {
			t.Fatalf("GetByID mon-%d: %v", i, err)
		}
	}
}

func TestReconcileMissingSchedules_PaginatedOver1000(t *testing.T) {
	repo := NewMonitorRepository()
	ctx := context.Background()
	now := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	const total = 1100
	for i := 0; i < total; i++ {
		m, err := monitor.NewMonitor(monitor.NewMonitorInput{
			ID: fmt.Sprintf("mig-%04d", i), OwnerID: "owner", Name: "n",
			URL: "https://example.com/", Interval: 30 * time.Second, Timeout: 2 * time.Second,
			Enabled: true, CreatedAt: now, UpdatedAt: now, Version: 1,
			// Pre-T006: enabled without schedule.
		})
		if err != nil {
			t.Fatal(err)
		}
		if !m.NextCheckAt.IsZero() {
			t.Fatal("fixture must lack nextCheckAt")
		}
		if err := repo.Create(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	// Mix in already-scheduled and disabled so Examined > Updated.
	scheduled, _ := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mig-scheduled", OwnerID: "owner", Name: "n", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: now.Add(time.Hour), CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	_ = repo.Create(ctx, scheduled)
	disabled, _ := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mig-disabled", OwnerID: "owner", Name: "n", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: false,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	_ = repo.Create(ctx, disabled)

	cursor := ""
	examined, updated := 0, 0
	pages := 0
	for {
		page, err := repo.ReconcileMissingSchedules(ctx, now, cursor, 100)
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		pages++
		examined += page.Examined
		updated += page.Updated
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if examined < total {
		t.Fatalf("examined=%d want >= %d across pages=%d", examined, total, pages)
	}
	if updated != total {
		t.Fatalf("updated=%d want %d", updated, total)
	}
	if pages < 11 {
		t.Fatalf("pages=%d want >= 11 for page size 100 over 1100+", pages)
	}
	for i := 0; i < total; i++ {
		got, err := repo.GetByID(ctx, fmt.Sprintf("mig-%04d", i))
		if err != nil {
			t.Fatal(err)
		}
		if !got.NextCheckAt.Equal(now) {
			t.Fatalf("%s NextCheckAt=%v want %v", got.ID, got.NextCheckAt, now)
		}
		if got.Version != 1 {
			t.Fatalf("migration must not bump version: %s version=%d", got.ID, got.Version)
		}
	}
	sched, _ := repo.GetByID(ctx, "mig-scheduled")
	if !sched.NextCheckAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("already-scheduled monitor was rewritten: %v", sched.NextCheckAt)
	}
	dis, _ := repo.GetByID(ctx, "mig-disabled")
	if !dis.NextCheckAt.IsZero() {
		t.Fatalf("disabled monitor gained schedule: %v", dis.NextCheckAt)
	}
}

func TestCreateUnderQuotaConcurrentBoundary(t *testing.T) {
	repo := NewMonitorRepository()
	const maxN = 5
	const workers = 40
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	var seq atomic.Int64
	var wg sync.WaitGroup
	var created, denied atomic.Int32
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := fmt.Sprintf("q-%d", seq.Add(1))
			m, err := monitor.NewMonitor(monitor.NewMonitorInput{
				ID: id, OwnerID: "owner-a", Name: "API", URL: "https://example.com/health",
				Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
				CreatedAt: now, UpdatedAt: now, Version: 1,
			})
			if err != nil {
				t.Errorf("NewMonitor: %v", err)
				return
			}
			err = repo.CreateUnderQuota(context.Background(), m, maxN)
			switch {
			case err == nil:
				created.Add(1)
			case errors.Is(err, ports.ErrQuotaExceeded):
				denied.Add(1)
			default:
				t.Errorf("create %s: %v", id, err)
			}
		}()
	}
	wg.Wait()
	if created.Load() != maxN {
		t.Fatalf("created=%d want %d", created.Load(), maxN)
	}
	if denied.Load() != workers-maxN {
		t.Fatalf("denied=%d want %d", denied.Load(), workers-maxN)
	}

	other, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "other-owner", OwnerID: "owner-b", Name: "API", URL: "https://example.com/health",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateUnderQuota(context.Background(), other, maxN); err != nil {
		t.Fatalf("other owner: %v", err)
	}
}

func TestCreateUnderQuotaDeleteFreesSlot(t *testing.T) {
	repo := NewMonitorRepository()
	ctx := context.Background()
	first := sampleMonitor(t, "slot-1")
	if err := repo.CreateUnderQuota(ctx, first, 1); err != nil {
		t.Fatal(err)
	}
	second := sampleMonitor(t, "slot-2")
	if err := repo.CreateUnderQuota(ctx, second, 1); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("at cap: %v", err)
	}
	if err := repo.Delete(ctx, first.ID, first.Version); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateUnderQuota(ctx, second, 1); err != nil {
		t.Fatalf("after delete: %v", err)
	}
}

func TestPrivateMonitorCreateUnderQuotaAndUpdate(t *testing.T) {
	repo := NewMonitorRepository()
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "priv-1", OwnerID: "owner-1", Name: "Private",
		Execution: monitor.ExecutionPrivateAgent, AgentID: "agent-1", Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	if err := repo.CreateUnderQuota(ctx, m, 1); err != nil {
		t.Fatalf("CreateUnderQuota: %v", err)
	}
	got, err := repo.GetByID(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.Execution != monitor.ExecutionPrivateAgent || got.URL != "" || got.Alias != "ready" {
		t.Fatalf("got=%#v", got)
	}
	updated := got
	updated.Alias = "ready_2"
	updated.UpdatedAt = now.Add(time.Minute)
	if err := repo.Update(ctx, updated); err != nil {
		t.Fatalf("Update: %v", err)
	}
	got, err = repo.GetByID(ctx, m.ID)
	if err != nil {
		t.Fatalf("GetByID after update: %v", err)
	}
	if got.Version != 2 || got.Alias != "ready_2" {
		t.Fatalf("updated=%#v", got)
	}
	next, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "priv-2", OwnerID: "owner-1", Name: "Private2",
		Execution: monitor.ExecutionPrivateAgent, AgentID: "agent-1", Alias: "other",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatalf("NewMonitor next: %v", err)
	}
	if err := repo.CreateUnderQuota(ctx, next, 1); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("second create err=%v want quota", err)
	}
}
