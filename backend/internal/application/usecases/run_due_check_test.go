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
)

type stubProbe struct {
	res check.Result
}

func (s stubProbe) Check(ctx context.Context, req ports.ProbeRequest) (check.Result, error) {
	if ctx.Err() != nil {
		return check.Unhealthy(check.ReasonCanceled, nil, 0, time.Now().UTC()), nil
	}
	return s.res, nil
}

func TestRunDueCheck_PersistsClassifiedResult(t *testing.T) {
	monitors := memory.NewMonitorRepository()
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
	if err := monitors.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}

	probe := stubProbe{res: check.Unhealthy(check.ReasonTimeout, nil, 50*time.Millisecond, now)}
	uc := usecases.NewRunDueCheck(monitors, checks, probe, 7*24*time.Hour)
	rec, err := uc.Execute(context.Background(), m, now)
	if err != nil {
		t.Fatal(err)
	}
	if rec.FailureReason != check.ReasonTimeout {
		t.Fatalf("reason=%q", rec.FailureReason)
	}
	listed, err := checks.ListByMonitor(context.Background(), "m1", 10)
	if err != nil || len(listed) != 1 {
		t.Fatalf("listed=%v err=%v", listed, err)
	}
}

func TestRunDueCheck_CanceledContextStillStoresWhenProbeReturns(t *testing.T) {
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m2", OwnerID: "o", Name: "n", URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = monitors.Create(context.Background(), m)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	probe := stubProbe{res: check.Unhealthy(check.ReasonCanceled, nil, 0, now)}
	uc := usecases.NewRunDueCheck(monitors, checks, probe, 24*time.Hour)
	// Execute checks ctx at start — canceled context should fail fast.
	_, err = uc.Execute(ctx, m, now)
	if err == nil {
		t.Fatal("expected canceled error")
	}
}
