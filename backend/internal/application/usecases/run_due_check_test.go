package usecases_test

import (
	"context"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
)

type stubProbe struct {
	res    check.Result
	block  chan struct{}
	hangOn context.Context
}

func (s stubProbe) Check(ctx context.Context, req ports.ProbeRequest) (check.Result, error) {
	if s.block != nil {
		select {
		case <-s.block:
		case <-ctx.Done():
			return check.Unhealthy(check.ReasonCanceled, nil, 0, time.Now().UTC()), nil
		}
	}
	if s.hangOn != nil {
		<-ctx.Done()
		return check.Unhealthy(check.ReasonCanceled, nil, 0, time.Now().UTC()), nil
	}
	if ctx.Err() != nil {
		return check.Unhealthy(check.ReasonCanceled, nil, 0, time.Now().UTC()), nil
	}
	return s.res, nil
}

func TestRunDueCheck_PersistsClassifiedResult(t *testing.T) {
	checks := memory.NewCheckRepository()
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m1", OwnerID: "o", Name: "n", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: now.Add(30 * time.Second), CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	probe := stubProbe{res: check.Unhealthy(check.ReasonTimeout, nil, 50*time.Millisecond, now)}
	uc := usecases.NewRunDueCheck(checks, probe, clock.System{}, 7*24*time.Hour, 5*time.Second)
	rec, err := uc.Execute(context.Background(), m, now)
	if err != nil {
		t.Fatal(err)
	}
	if rec.FailureReason != check.ReasonTimeout {
		t.Fatalf("reason=%q", rec.FailureReason)
	}
}

func TestRunDueCheck_CancelAfterClaimPersistsCanceled(t *testing.T) {
	checks := memory.NewCheckRepository()
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	m, _ := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m2", OwnerID: "o", Name: "n", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	uc := usecases.NewRunDueCheck(checks, stubProbe{}, clock.System{}, 24*time.Hour, 5*time.Second)
	rec, err := uc.Execute(ctx, m, now)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if rec.FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q want canceled", rec.FailureReason)
	}
	listed, _ := checks.ListByMonitor(context.Background(), "m2", 10)
	if len(listed) != 1 {
		t.Fatalf("persisted=%d want 1", len(listed))
	}
}

func TestRunDueCheck_CancelDuringProbeStillPersists(t *testing.T) {
	checks := memory.NewCheckRepository()
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	m, _ := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m3", OwnerID: "o", Name: "n", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	ctx, cancel := context.WithCancel(context.Background())
	probe := stubProbe{hangOn: ctx}
	uc := usecases.NewRunDueCheck(checks, probe, clock.System{}, 24*time.Hour, 5*time.Second)

	done := make(chan error, 1)
	go func() {
		_, err := uc.Execute(ctx, m, now)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Execute: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout")
	}
	listed, err := checks.ListByMonitor(context.Background(), "m3", 10)
	if err != nil || len(listed) != 1 {
		t.Fatalf("listed=%v err=%v", listed, err)
	}
	if listed[0].FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q", listed[0].FailureReason)
	}
}

type hangRegistry struct{}

func (hangRegistry) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	return hangRegistry{}.RunForOwner(ctx, "", spec)
}

func (hangRegistry) RunForOwner(ctx context.Context, _ string, _ probe.Spec) (check.Result, error) {
	<-ctx.Done()
	return check.Unhealthy(check.ReasonCanceled, nil, 0, time.Now().UTC()), ctx.Err()
}

func TestRunDueCheck_TypedProbeHonorsMonitorTimeout(t *testing.T) {
	checks := memory.NewCheckRepository()
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m-tcp", OwnerID: "o", Name: "tcp", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 1 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
		Probe: probe.Spec{Type: probe.TypeTCP, Version: 1, TCP: &probe.TCPSpec{Host: "example.com", Port: 443, Timeout: 30 * time.Second}},
	})
	if err != nil {
		t.Fatal(err)
	}
	uc := usecases.NewRunDueCheck(checks, stubProbe{}, clock.System{}, 24*time.Hour, 5*time.Second).WithProbeRegistry(hangRegistry{})
	start := time.Now()
	rec, err := uc.Execute(context.Background(), m, now)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("typed probe exceeded monitor timeout: %s", time.Since(start))
	}
	if rec.FailureReason != check.ReasonTimeout && rec.FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q", rec.FailureReason)
	}
}
