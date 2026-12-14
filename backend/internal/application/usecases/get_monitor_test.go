package usecases

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func TestGetMonitor_CrossOwnerReturnsNotFound(t *testing.T) {
	repo := newFakeRepo()
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m1", OwnerID: "owner-a", Name: "API", URL: "https://example.com",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatalf("Create: %v", err)
	}

	uc := NewGetMonitor(repo)
	_, err = uc.Execute(context.Background(), GetMonitorInput{OwnerID: "owner-b", MonitorID: "m1"})
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("error=%v, want ErrNotFound", err)
	}
}
