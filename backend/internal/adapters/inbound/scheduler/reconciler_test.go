package scheduler_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/scheduler"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func TestIncidentReconciler_StartupPassThenPeriodic(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: now}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()

	// Three monitors (one paused) with batch 1: the startup pass must sweep all
	// of them without waiting for a periodic tick.
	for i, id := range []string{"m-a", "m-b", "m-paused"} {
		m, err := monitor.NewMonitor(monitor.NewMonitorInput{
			ID: id, OwnerID: "owner", Name: id, URL: "https://example.com/",
			Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: i < 2,
			CreatedAt: now.Add(-time.Hour), UpdatedAt: now.Add(-time.Hour), Version: 1,
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := monitors.Create(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}
	putFailure := func(id string, at time.Time) {
		r, err := check.NewRecord(id, at, check.Unhealthy(check.ReasonTimeout, nil, 0, at), 30*24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if err := checks.Put(context.Background(), r); err != nil {
			t.Fatal(err)
		}
	}
	putFailure("m-paused", now.Add(-2*time.Minute))
	putFailure("m-paused", now.Add(-time.Minute))

	eval := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{OpenAfter: 2, ResolveAfter: 2})
	ticker := &manualTicker{ch: make(chan time.Time), stopped: make(chan struct{})}
	rec := scheduler.NewIncidentReconciler(usecases.NewReconcileIncidents(monitors, eval, 1), scheduler.ReconcilerOptions{
		Interval:  time.Minute,
		NewTicker: func(time.Duration) scheduler.Ticker { return ticker },
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- rec.Run(ctx) }()

	waitOpen := func(id string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			if _, err := incidents.GetOpenByMonitor(context.Background(), id); err == nil {
				return
			} else if !errors.Is(err, ports.ErrNotFound) {
				t.Fatal(err)
			}
			if time.Now().After(deadline) {
				t.Fatalf("incident for %s not opened", id)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	waitOpen("m-paused")

	// Checks persisted after startup are picked up by a periodic tick.
	putFailure("m-a", now.Add(-2*time.Minute))
	putFailure("m-a", now.Add(-time.Minute))
	for i := 0; i < 3; i++ {
		ticker.Tick()
	}
	waitOpen("m-a")

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err=%v", err)
	}
}
