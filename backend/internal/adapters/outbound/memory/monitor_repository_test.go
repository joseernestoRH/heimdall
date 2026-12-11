package memory

import (
	"context"
	"errors"
	"fmt"
	"sync"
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

func TestMonitorRepositoryCreateAndGet(t *testing.T) {
	repo := NewMonitorRepository()
	want := sampleMonitor(t, "mon-1")

	if err := repo.Create(context.Background(), want); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.GetByID(context.Background(), "mon-1")
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got != want {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestMonitorRepositoryConflictAndMissing(t *testing.T) {
	repo := NewMonitorRepository()
	m := sampleMonitor(t, "mon-1")
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := repo.Create(context.Background(), m); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate Create error = %v, want conflict", err)
	}
	if _, err := repo.GetByID(context.Background(), "missing"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("missing GetByID error = %v, want not found", err)
	}
}

func TestMonitorRepositoryCanceledContext(t *testing.T) {
	repo := NewMonitorRepository()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := repo.Create(ctx, sampleMonitor(t, "mon-1")); !errors.Is(err, context.Canceled) {
		t.Fatalf("Create error = %v, want canceled", err)
	}
	if _, err := repo.GetByID(ctx, "mon-1"); !errors.Is(err, context.Canceled) {
		t.Fatalf("GetByID error = %v, want canceled", err)
	}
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
