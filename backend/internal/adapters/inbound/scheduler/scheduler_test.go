package scheduler_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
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
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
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

type hangTypedProbe struct {
	started chan struct{}
}

func (h hangTypedProbe) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	return h.RunForOwner(ctx, "", spec)
}

func (h hangTypedProbe) RunForOwner(ctx context.Context, _ string, spec probe.Spec) (check.Result, error) {
	if spec.Type == probe.TypeHTTP || spec.Type == "" {
		return check.Healthy(200, time.Millisecond, time.Now().UTC()), nil
	}
	if h.started != nil {
		select {
		case <-h.started:
		default:
			close(h.started)
		}
	}
	<-ctx.Done()
	return check.Unhealthy(check.ReasonTimeout, nil, 0, time.Now().UTC()), nil
}

func TestScheduler_TypedProbeTimeoutReleasesWorker(t *testing.T) {
	start := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clk := &fakeClock{now: start}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	hang := hangTypedProbe{started: make(chan struct{})}

	slow, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "a-slow", OwnerID: "owner", Name: "slow", URL: "https://example.com/health",
		Interval: 30 * time.Second, Timeout: 1 * time.Second, Enabled: true,
		NextCheckAt: start, CreatedAt: start, UpdatedAt: start, Version: 1,
		Probe: probe.Spec{Type: probe.TypeTCP, Version: 1, TCP: &probe.TCPSpec{Host: "example.com", Port: 443, Timeout: 30 * time.Second}},
	})
	if err != nil {
		t.Fatal(err)
	}
	fast := mustMonitor(t, "z-fast", start, 30*time.Second)
	if err := monitors.Create(context.Background(), slow); err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(context.Background(), fast); err != nil {
		t.Fatal(err)
	}

	probeClient := &fakeProbe{}
	runner := usecases.NewRunDueCheck(checks, probeClient, clk, 7*24*time.Hour, 5*time.Second).WithProbeRegistry(hang)
	tick := &manualTicker{ch: make(chan time.Time, 8), stopped: make(chan struct{})}
	sched := scheduler.New(monitors, runner, clk, scheduler.Options{
		Tick:    time.Hour,
		Workers: 1,
		Logger:  slog.Default(),
		NewTicker: func(d time.Duration) scheduler.Ticker {
			_ = d
			return tick
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = sched.Run(ctx) }()

	tick.Tick()
	select {
	case <-hang.started:
	case <-time.After(2 * time.Second):
		t.Fatal("typed probe did not start")
	}
	listed, err := checks.ListByMonitor(context.Background(), "z-fast", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatal("second monitor ran while the typed probe still held the only worker")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		tick.Tick()
		listed, err = checks.ListByMonitor(context.Background(), "z-fast", 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(listed) >= 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker was not released after typed probe timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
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

type reconcileScriptRepo struct {
	ports.MonitorRepository
	mu      sync.Mutex
	calls   []string // cursors observed
	failFor map[string]int
	err     error
}

func (r *reconcileScriptRepo) ReconcileMissingSchedules(ctx context.Context, now time.Time, cursor string, limit int) (ports.ScheduleReconcilePage, error) {
	_ = ctx
	_ = now
	_ = limit
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, cursor)
	if n := r.failFor[cursor]; n > 0 {
		r.failFor[cursor] = n - 1
		return ports.ScheduleReconcilePage{}, r.err
	}
	switch cursor {
	case "":
		return ports.ScheduleReconcilePage{Examined: 1, Updated: 1, NextCursor: "page-2"}, nil
	case "page-2":
		return ports.ScheduleReconcilePage{Examined: 1, Updated: 1}, nil
	default:
		return ports.ScheduleReconcilePage{}, fmt.Errorf("unexpected cursor %q", cursor)
	}
}

func (r *reconcileScriptRepo) cursors() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.calls))
	copy(out, r.calls)
	return out
}

func newReconcileTestScheduler(t *testing.T, repo ports.MonitorRepository, sleep func(context.Context, time.Duration) error) *scheduler.Scheduler {
	t.Helper()
	clk := &fakeClock{now: time.Date(2026, 12, 14, 21, 0, 0, 0, time.UTC)}
	runner := usecases.NewRunDueCheck(memory.NewCheckRepository(), &fakeProbe{}, clk, 24*time.Hour, time.Second)
	return scheduler.New(repo, runner, clk, scheduler.Options{
		Tick:    time.Hour,
		Workers: 1,
		Logger:  slog.Default(),
		NewTicker: func(d time.Duration) scheduler.Ticker {
			_ = d
			return &manualTicker{ch: make(chan time.Time), stopped: make(chan struct{})}
		},
		Sleep: sleep,
	})
}

func TestScheduler_ReconcileTransientRecoveryPreservesCursor(t *testing.T) {
	transient := errors.New("transient scan failure")
	repo := &reconcileScriptRepo{
		MonitorRepository: memory.NewMonitorRepository(),
		failFor:           map[string]int{"page-2": 2},
		err:               transient,
	}
	var backoffs []time.Duration
	sleep := func(ctx context.Context, d time.Duration) error {
		_ = ctx
		backoffs = append(backoffs, d)
		return nil
	}
	sched := newReconcileTestScheduler(t, repo, sleep)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- sched.Run(ctx) }()

	deadline := time.Now().Add(2 * time.Second)
	for {
		cursors := repo.cursors()
		if len(cursors) >= 4 { // "" success, page-2 fail, page-2 fail, page-2 success
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for reconcile retries; cursors=%v", cursors)
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want canceled after successful reconcile", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return")
	}

	cursors := repo.cursors()
	wantPrefix := []string{"", "page-2", "page-2", "page-2"}
	if len(cursors) < len(wantPrefix) {
		t.Fatalf("cursors=%v want prefix %v", cursors, wantPrefix)
	}
	for i, want := range wantPrefix {
		if cursors[i] != want {
			t.Fatalf("cursors[%d]=%q want %q (full=%v)", i, cursors[i], want, cursors)
		}
	}
	if len(backoffs) != 2 {
		t.Fatalf("backoffs=%v want 2 retry sleeps", backoffs)
	}
}

func TestScheduler_ReconcilePermanentFailureFailsStartup(t *testing.T) {
	permanent := errors.New("permanent infrastructure failure")
	repo := &reconcileScriptRepo{
		MonitorRepository: memory.NewMonitorRepository(),
		failFor:           map[string]int{"": 100},
		err:               permanent,
	}
	sleepCalls := 0
	sleep := func(ctx context.Context, d time.Duration) error {
		_ = ctx
		_ = d
		sleepCalls++
		return nil
	}
	sched := newReconcileTestScheduler(t, repo, sleep)

	err := sched.Run(context.Background())
	if err == nil {
		t.Fatal("expected startup failure")
	}
	if !errors.Is(err, permanent) {
		t.Fatalf("error = %v, want wrapped permanent", err)
	}
	if !strings.Contains(err.Error(), "exhausted retries") {
		t.Fatalf("error = %q, want exhausted retries", err)
	}
	cursors := repo.cursors()
	if len(cursors) != 5 {
		t.Fatalf("attempts=%d want 5; cursors=%v", len(cursors), cursors)
	}
	for _, c := range cursors {
		if c != "" {
			t.Fatalf("cursor advanced despite failures: %v", cursors)
		}
	}
	if sleepCalls != 4 {
		t.Fatalf("sleepCalls=%d want 4 (retries before final attempt)", sleepCalls)
	}
}

func TestScheduler_ReconcileCancelDuringBackoff(t *testing.T) {
	transient := errors.New("transient")
	repo := &reconcileScriptRepo{
		MonitorRepository: memory.NewMonitorRepository(),
		failFor:           map[string]int{"": 100},
		err:               transient,
	}
	entered := make(chan struct{})
	sleep := func(ctx context.Context, d time.Duration) error {
		_ = d
		close(entered)
		<-ctx.Done()
		return ctx.Err()
	}
	sched := newReconcileTestScheduler(t, repo, sleep)

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- sched.Run(ctx) }()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting for backoff")
	}
	cancel()
	select {
	case err := <-errCh:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Run error = %v, want canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	if got := len(repo.cursors()); got != 1 {
		t.Fatalf("reconcile calls=%d want 1 before backoff cancel", got)
	}
}
