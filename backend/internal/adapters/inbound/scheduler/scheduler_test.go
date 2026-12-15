package scheduler_test

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/scheduler"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

type fakeProbe struct {
	calls     atomic.Int32
	inFlight  atomic.Int32
	maxFlight atomic.Int32
	block     chan struct{}
	delay     time.Duration
}

func (p *fakeProbe) Check(ctx context.Context, req ports.ProbeRequest) (check.Result, error) {
	p.calls.Add(1)
	cur := p.inFlight.Add(1)
	for {
		prev := p.maxFlight.Load()
		if cur <= prev || p.maxFlight.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer p.inFlight.Add(-1)

	if p.block != nil {
		select {
		case <-p.block:
		case <-ctx.Done():
			return check.Unhealthy(check.ReasonCanceled, nil, 0, time.Now().UTC()), nil
		}
	}
	if p.delay > 0 {
		select {
		case <-time.After(p.delay):
		case <-ctx.Done():
			return check.Unhealthy(check.ReasonTimeout, nil, p.delay, time.Now().UTC()), nil
		}
	}
	return check.Healthy(200, time.Millisecond, time.Now().UTC()), nil
}

func mustMonitor(t *testing.T, id string, next time.Time, interval time.Duration) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:          id,
		OwnerID:     "owner",
		Name:        id,
		URL:         "https://example.com/health",
		Interval:    interval,
		Timeout:     2 * time.Second,
		Enabled:     true,
		NextCheckAt: next,
		CreatedAt:   next,
		UpdatedAt:   next,
		Version:     1,
	})
	if err != nil {
		t.Fatalf("monitor: %v", err)
	}
	return m
}

func TestScheduler_DispatchesDueOncePerInterval(t *testing.T) {
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	probe := &fakeProbe{}

	m := mustMonitor(t, "m1", start, 30*time.Second)
	if err := monitors.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}

	runner := usecases.NewRunDueCheck(monitors, checks, probe, 7*24*time.Hour)
	sched := scheduler.New(monitors, runner, clk, scheduler.Options{
		Tick:    20 * time.Millisecond,
		Workers: 2,
		Logger:  slog.Default(),
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = sched.Run(ctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for probe.calls.Load() < 1 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting for first probe")
		}
		time.Sleep(10 * time.Millisecond)
	}

	stored, err := monitors.GetByID(context.Background(), "m1")
	if err != nil {
		t.Fatal(err)
	}
	if !stored.NextCheckAt.Equal(start.Add(30 * time.Second)) {
		// catch-up uses now+interval at claim time; clock may equal start
		if stored.NextCheckAt.Before(start.Add(29 * time.Second)) {
			t.Fatalf("nextCheckAt=%v", stored.NextCheckAt)
		}
	}

	// Still within same interval relative to advanced next — no second call until due again.
	time.Sleep(80 * time.Millisecond)
	if probe.calls.Load() != 1 {
		t.Fatalf("calls=%d want 1 under normal conditions", probe.calls.Load())
	}

	clk.Advance(30 * time.Second)
	deadline = time.Now().Add(2 * time.Second)
	for probe.calls.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting for second probe")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()

	recs, err := checks.ListByMonitor(context.Background(), "m1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) < 2 {
		t.Fatalf("persisted checks=%d want >=2", len(recs))
	}
}

func TestScheduler_RespectsWorkerLimit(t *testing.T) {
	start := time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	block := make(chan struct{})
	probe := &fakeProbe{block: block, delay: 0}

	for i := 0; i < 6; i++ {
		m := mustMonitor(t, fmt.Sprintf("m%d", i), start, time.Minute)
		if err := monitors.Create(context.Background(), m); err != nil {
			t.Fatal(err)
		}
	}

	runner := usecases.NewRunDueCheck(monitors, checks, probe, 7*24*time.Hour)
	sched := scheduler.New(monitors, runner, clk, scheduler.Options{
		Tick:    10 * time.Millisecond,
		Workers: 2,
		Logger:  slog.Default(),
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = sched.Run(ctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for probe.inFlight.Load() < 2 {
		if time.Now().After(deadline) {
			t.Fatalf("inFlight=%d", probe.inFlight.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if probe.maxFlight.Load() > 2 {
		t.Fatalf("maxFlight=%d want <=2", probe.maxFlight.Load())
	}
	close(block)
	cancel()
}

func TestScheduler_SkipsDisabled(t *testing.T) {
	start := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	probe := &fakeProbe{}

	m := mustMonitor(t, "paused", start, 30*time.Second)
	m.Enabled = false
	m.NextCheckAt = time.Time{}
	if err := monitors.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}

	runner := usecases.NewRunDueCheck(monitors, checks, probe, 7*24*time.Hour)
	sched := scheduler.New(monitors, runner, clk, scheduler.Options{
		Tick:    15 * time.Millisecond,
		Workers: 2,
		Logger:  slog.Default(),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	_ = sched.Run(ctx)
	if probe.calls.Load() != 0 {
		t.Fatalf("calls=%d want 0", probe.calls.Load())
	}
}
