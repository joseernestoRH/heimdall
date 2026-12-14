package memory

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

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
