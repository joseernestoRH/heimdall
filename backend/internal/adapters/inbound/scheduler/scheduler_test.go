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

type manualTicker struct {
	ch      chan time.Time
	stopped chan struct{}
}

func (t *manualTicker) C() <-chan time.Time { return t.ch }
func (t *manualTicker) Stop() {
	select {
	case <-t.stopped:
	default:
		close(t.stopped)
	}
}

func (t *manualTicker) Tick() {
	select {
	case t.ch <- time.Now():
	case <-t.stopped:
	}
}

type fakeProbe struct {
	calls     atomic.Int32
	inFlight  atomic.Int32
	maxFlight atomic.Int32
	block     chan struct{}
	started   chan struct{}
	urlSeen   atomic.Value
}

func (p *fakeProbe) Check(ctx context.Context, req ports.ProbeRequest) (check.Result, error) {
	p.calls.Add(1)
	p.urlSeen.Store(req.URL)
	if p.started != nil {
		select {
		case <-p.started:
		default:
			close(p.started)
		}
	}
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
	return check.Healthy(200, time.Millisecond, time.Now().UTC()), nil
}

func mustMonitor(t *testing.T, id string, next time.Time, interval time.Duration) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: "owner", Name: id, URL: "https://example.com/health",
		Interval: interval, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: next, CreatedAt: next, UpdatedAt: next, Version: 1,
	})
	if err != nil {
		t.Fatalf("monitor: %v", err)
	}
	return m
}

func startSched(t *testing.T, monitors ports.MonitorRepository, checks ports.CheckRepository, probe ports.ProbeClient, clk ports.Clock, workers int, tickCh *manualTicker) context.CancelFunc {
	t.Helper()
	runner := usecases.NewRunDueCheck(checks, probe, clk, 7*24*time.Hour, 5*time.Second)
	sched := scheduler.New(monitors, runner, clk, scheduler.Options{
		Tick:    time.Hour,
		Workers: workers,
		Logger:  slog.Default(),
		NewTicker: func(d time.Duration) scheduler.Ticker {
			_ = d
			return tickCh
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() { _ = sched.Run(ctx) }()
	return cancel
}

func waitCalls(t *testing.T, probe *fakeProbe, n int32) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for probe.calls.Load() < n {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %d calls (have %d)", n, probe.calls.Load())
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestScheduler_DispatchesDueOncePerInterval(t *testing.T) {
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	probe := &fakeProbe{}
	_ = monitors.Create(context.Background(), mustMonitor(t, "m1", start, 30*time.Second))

	tick := &manualTicker{ch: make(chan time.Time, 8), stopped: make(chan struct{})}
	cancel := startSched(t, monitors, checks, probe, clk, 2, tick)
	defer cancel()

	tick.Tick()
	waitCalls(t, probe, 1)
	tick.Tick()
	time.Sleep(40 * time.Millisecond)
	if probe.calls.Load() != 1 {
		t.Fatalf("calls=%d want 1", probe.calls.Load())
	}
	clk.Advance(30 * time.Second)
	tick.Tick()
	waitCalls(t, probe, 2)
}

func TestScheduler_SaturatedWorkersDoNotClaim(t *testing.T) {
	start := time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	block := make(chan struct{})
	probe := &fakeProbe{block: block}

	for i := 0; i < 4; i++ {
		_ = monitors.Create(context.Background(), mustMonitor(t, fmt.Sprintf("m%d", i), start, time.Minute))
	}
	tick := &manualTicker{ch: make(chan time.Time, 8), stopped: make(chan struct{})}
	cancel := startSched(t, monitors, checks, probe, clk, 1, tick)
	defer cancel()

	tick.Tick()
	waitCalls(t, probe, 1)
	due, err := monitors.ListDue(context.Background(), start, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(due) < 2 {
		t.Fatalf("due=%d want unclaimed monitors still due", len(due))
	}
	close(block)
}

func TestScheduler_NoOverlapSameMonitor(t *testing.T) {
	start := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	block := make(chan struct{})
	started := make(chan struct{})
	probe := &fakeProbe{block: block, started: started}
	_ = monitors.Create(context.Background(), mustMonitor(t, "slow", start, 30*time.Second))

	tick := &manualTicker{ch: make(chan time.Time, 16), stopped: make(chan struct{})}
	cancel := startSched(t, monitors, checks, probe, clk, 4, tick)
	defer cancel()

	tick.Tick()
	<-started
	clk.Advance(time.Minute)
	tick.Tick()
	tick.Tick()
	time.Sleep(50 * time.Millisecond)
	if probe.maxFlight.Load() > 1 {
		t.Fatalf("maxFlight=%d want 1", probe.maxFlight.Load())
	}
	close(block)
}

func TestScheduler_UsesClaimedURLNotStaleProjection(t *testing.T) {
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	probe := &fakeProbe{}

	m := mustMonitor(t, "url", start, time.Minute)
	_ = monitors.Create(context.Background(), m)
	m.URL = "https://example.com/new"
	m.Version = 1
	if err := monitors.Update(context.Background(), m); err != nil {
		t.Fatal(err)
	}

	tick := &manualTicker{ch: make(chan time.Time, 4), stopped: make(chan struct{})}
	cancel := startSched(t, monitors, checks, probe, clk, 2, tick)
	defer cancel()
	tick.Tick()
	waitCalls(t, probe, 1)
	got, _ := probe.urlSeen.Load().(string)
	if got != "https://example.com/new" {
		t.Fatalf("probed URL=%q", got)
	}
}

func TestScheduler_PauseBeforeClaim(t *testing.T) {
	start := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	probe := &fakeProbe{}
	m := mustMonitor(t, "pause", start, time.Minute)
	_ = monitors.Create(context.Background(), m)
	m.Enabled = false
	m.NextCheckAt = time.Time{}
	m.Version = 1
	_ = monitors.Update(context.Background(), m)

	tick := &manualTicker{ch: make(chan time.Time, 4), stopped: make(chan struct{})}
	cancel := startSched(t, monitors, checks, probe, clk, 2, tick)
	defer cancel()
	tick.Tick()
	time.Sleep(40 * time.Millisecond)
	if probe.calls.Load() != 0 {
		t.Fatalf("calls=%d", probe.calls.Load())
	}
}

func TestScheduler_CatchUpAtMostOne(t *testing.T) {
	start := time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start.Add(5 * time.Minute)}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	probe := &fakeProbe{}
	_ = monitors.Create(context.Background(), mustMonitor(t, "late", start, time.Minute))

	tick := &manualTicker{ch: make(chan time.Time, 4), stopped: make(chan struct{})}
	cancel := startSched(t, monitors, checks, probe, clk, 2, tick)
	defer cancel()
	tick.Tick()
	waitCalls(t, probe, 1)
	stored, _ := monitors.GetByID(context.Background(), "late")
	if stored.NextCheckAt.Before(clk.Now()) {
		t.Fatalf("nextCheckAt=%v should be in the future", stored.NextCheckAt)
	}
	time.Sleep(30 * time.Millisecond)
	if probe.calls.Load() != 1 {
		t.Fatalf("catch-up must not fill gaps: calls=%d", probe.calls.Load())
	}
}

// staleListDueRepo simulates a lagged GSI projection that still carries the
// previous version/URL/interval/timeout after the base item was updated.
type staleListDueRepo struct {
	ports.MonitorRepository
	stale map[string]monitor.Monitor
}

func (r *staleListDueRepo) ListDue(ctx context.Context, asOf time.Time, limit int) ([]monitor.Monitor, error) {
	due, err := r.MonitorRepository.ListDue(ctx, asOf, limit)
	if err != nil {
		return nil, err
	}
	out := make([]monitor.Monitor, len(due))
	for i, m := range due {
		if stale, ok := r.stale[m.ID]; ok {
			out[i] = stale
			continue
		}
		out[i] = m
	}
	return out, nil
}

func TestScheduler_StaleConfigurationVersionSkipsProbe(t *testing.T) {
	start := time.Date(2026, 12, 14, 19, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	inner := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	probe := &fakeProbe{}

	m := mustMonitor(t, "stale-cfg", start, time.Minute)
	_ = inner.Create(context.Background(), m)
	updated := m
	updated.URL = "https://example.com/changed"
	updated.Interval = 2 * time.Minute
	updated.Timeout = 5 * time.Second
	if err := inner.Update(context.Background(), updated); err != nil {
		t.Fatal(err)
	}

	monitors := &staleListDueRepo{
		MonitorRepository: inner,
		stale: map[string]monitor.Monitor{
			// Lagged projection still shows pre-update configuration + version.
			"stale-cfg": m,
		},
	}

	tick := &manualTicker{ch: make(chan time.Time, 4), stopped: make(chan struct{})}
	cancel := startSched(t, monitors, checks, probe, clk, 2, tick)
	defer cancel()
	tick.Tick()
	time.Sleep(50 * time.Millisecond)
	if probe.calls.Load() != 0 {
		t.Fatalf("stale GSI projection must not probe: calls=%d", probe.calls.Load())
	}
	got, _ := inner.GetByID(context.Background(), "stale-cfg")
	if got.Version != 2 {
		t.Fatalf("version=%d", got.Version)
	}
	if !got.NextCheckAt.Equal(start) {
		t.Fatalf("NextCheckAt advanced despite stale claim: %v", got.NextCheckAt)
	}
}

func TestScheduler_CRUDCannotRewindNextCheckAt(t *testing.T) {
	start := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	monitors := memory.NewMonitorRepository()
	m := mustMonitor(t, "race", start, time.Minute)
	_ = monitors.Create(context.Background(), m)
	_, err := monitors.ClaimDue(context.Background(), "race", start, start.Add(time.Minute), m.Version)
	if err != nil {
		t.Fatal(err)
	}
	// Stale CRUD update with old NextCheckAt must not rewind schedule.
	stale := m
	stale.Name = "renamed"
	stale.NextCheckAt = start
	stale.Version = 1
	if err := monitors.Update(context.Background(), stale); err != nil {
		t.Fatal(err)
	}
	got, err := monitors.GetByID(context.Background(), "race")
	if err != nil {
		t.Fatal(err)
	}
	if !got.NextCheckAt.Equal(start.Add(time.Minute)) {
		t.Fatalf("NextCheckAt rewinded to %v", got.NextCheckAt)
	}
	if got.Name != "renamed" {
		t.Fatalf("name=%q", got.Name)
	}
}
