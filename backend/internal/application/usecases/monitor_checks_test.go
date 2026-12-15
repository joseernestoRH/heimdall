package usecases_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

var historyNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func seedMonitor(t *testing.T, repo *memory.MonitorRepository, id, owner string, enabled bool) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: owner, Name: id, URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: enabled,
		CreatedAt: historyNow.Add(-48 * time.Hour), UpdatedAt: historyNow.Add(-48 * time.Hour), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func putCheck(t *testing.T, repo ports.CheckRepository, monitorID string, at time.Time, res check.Result) {
	t.Helper()
	r, err := check.NewRecord(monitorID, at, res, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func newHistoryFixture(t *testing.T) (*memory.MonitorRepository, *memory.CheckRepository, fixedClock) {
	t.Helper()
	clk := fixedClock{now: historyNow}
	return memory.NewMonitorRepository(),
		memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk}),
		clk
}

func TestGetMonitorSummary_NoChecksIsPendingAndUndefined(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	uc := usecases.NewGetMonitorSummary(monitors, checks, clk, 7*24*time.Hour)

	got, err := uc.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != check.StatusPending || got.LatestCheck != nil {
		t.Fatalf("status=%q latest=%v", got.Status, got.LatestCheck)
	}
	if got.Summary.UptimeRatio != nil || got.Summary.Latency != nil {
		t.Fatalf("summary=%+v want undefined rates", got.Summary)
	}
	if got.Window != usecases.DefaultSummaryWindow || !got.CalculatedAt.Equal(historyNow) {
		t.Fatalf("window=%v calculatedAt=%v", got.Window, got.CalculatedAt)
	}
	if !got.Summary.Window.From.Equal(historyNow.Add(-24*time.Hour)) || !got.Summary.Window.To.Equal(historyNow) {
		t.Fatalf("window bounds=%+v", got.Summary.Window)
	}
}

func TestGetMonitorSummary_WindowExcludesOlderAndCanceled(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	putCheck(t, checks, "m1", historyNow.Add(-2*time.Hour), check.Unhealthy(check.ReasonTimeout, nil, 0, historyNow)) // outside 1h
	putCheck(t, checks, "m1", historyNow.Add(-50*time.Minute), check.Healthy(200, 100*time.Millisecond, historyNow))
	putCheck(t, checks, "m1", historyNow.Add(-40*time.Minute), check.Unhealthy(check.ReasonHTTP5xx, nil, 0, historyNow))
	putCheck(t, checks, "m1", historyNow.Add(-10*time.Minute), check.Healthy(200, 300*time.Millisecond, historyNow))
	putCheck(t, checks, "m1", historyNow.Add(-time.Minute), check.Unhealthy(check.ReasonCanceled, nil, 0, historyNow))
	uc := usecases.NewGetMonitorSummary(monitors, checks, clk, 7*24*time.Hour)

	got, err := uc.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	s := got.Summary
	if s.Eligible != 3 || s.Healthy != 2 || s.Unhealthy != 1 || s.Excluded != 1 {
		t.Fatalf("counts=%+v", s)
	}
	if s.UptimeRatio == nil || *s.UptimeRatio != 2.0/3.0 {
		t.Fatalf("uptime=%v", s.UptimeRatio)
	}
	if got.Status != check.StatusHealthy || got.LatestCheck == nil || !got.LatestCheck.ScheduledAt.Equal(historyNow.Add(-10*time.Minute)) {
		t.Fatalf("status=%q latest=%+v (canceled must be skipped)", got.Status, got.LatestCheck)
	}
	if got.Truncated {
		t.Fatal("unexpected truncation")
	}
}

func TestGetMonitorSummary_PausedMonitor(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", false)
	putCheck(t, checks, "m1", historyNow.Add(-time.Minute), check.Healthy(200, time.Millisecond, historyNow))
	uc := usecases.NewGetMonitorSummary(monitors, checks, clk, 7*24*time.Hour)

	got, err := uc.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != check.StatusPaused {
		t.Fatalf("status=%q want paused", got.Status)
	}
}

func TestGetMonitorSummary_RejectsUnsupportedWindow(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	uc := usecases.NewGetMonitorSummary(monitors, checks, clk, 7*24*time.Hour)
	_, err := uc.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1", Window: 2 * time.Hour})
	if !errors.Is(err, usecases.ErrInvalidWindow) {
		t.Fatalf("err=%v want ErrInvalidWindow", err)
	}
}

func TestHistoryUseCases_OwnerIsolation(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m-b", "owner-b", true)
	putCheck(t, checks, "m-b", historyNow.Add(-time.Minute), check.Healthy(200, time.Millisecond, historyNow))

	list := usecases.NewListMonitorChecks(monitors, checks, clk, 7*24*time.Hour)
	if _, err := list.Execute(context.Background(), usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m-b"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("list err=%v want not found", err)
	}
	summary := usecases.NewGetMonitorSummary(monitors, checks, clk, 7*24*time.Hour)
	if _, err := summary.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m-b"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("summary err=%v want not found", err)
	}
	if _, err := list.Execute(context.Background(), usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "missing"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unknown err=%v want not found", err)
	}
}

func TestListMonitorChecks_DefaultRangeAndValidation(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	putCheck(t, checks, "m1", historyNow.Add(-8*24*time.Hour), check.Healthy(200, 0, historyNow)) // beyond retention window
	putCheck(t, checks, "m1", historyNow.Add(-time.Hour), check.Healthy(200, 0, historyNow))
	uc := usecases.NewListMonitorChecks(monitors, checks, clk, 7*24*time.Hour)

	page, err := uc.Execute(context.Background(), usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items=%d want 1 within default retention range", len(page.Items))
	}

	from := historyNow
	to := historyNow.Add(-time.Hour)
	if _, err := uc.Execute(context.Background(), usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m1", From: &from, To: &to}); !errors.Is(err, usecases.ErrInvalidTimeRange) {
		t.Fatalf("err=%v want ErrInvalidTimeRange", err)
	}
}

// endlessChecks returns full pages forever to exercise the summary sample cap.
type endlessChecks struct {
	pages int
}

func (e *endlessChecks) Put(context.Context, check.Record) error { return nil }
func (e *endlessChecks) ListByMonitor(context.Context, string, int) ([]check.Record, error) {
	return nil, nil
}
func (e *endlessChecks) ListPage(_ context.Context, monitorID string, q ports.CheckQuery) (ports.CheckPage, error) {
	e.pages++
	items := make([]check.Record, 0, q.Limit)
	for i := 0; i < q.Limit; i++ {
		at := q.To.Add(-time.Duration(e.pages*q.Limit+i) * time.Millisecond)
		r, err := check.NewRecord(monitorID, at, check.Healthy(200, time.Millisecond, at), time.Hour)
		if err != nil {
			return ports.CheckPage{}, err
		}
		items = append(items, r)
	}
	return ports.CheckPage{Items: items, NextCursor: "next-" + strconv.Itoa(e.pages)}, nil
}

func TestGetMonitorSummary_SampleCapTruncates(t *testing.T) {
	monitors := memory.NewMonitorRepository()
	seedMonitor(t, monitors, "m1", "owner-a", true)
	checks := &endlessChecks{}
	uc := usecases.NewGetMonitorSummary(monitors, checks, fixedClock{now: historyNow}, 7*24*time.Hour)

	got, err := uc.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1", Window: 7 * 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated {
		t.Fatal("want truncated")
	}
	if got.Summary.Eligible != usecases.MaxSummarySamples {
		t.Fatalf("eligible=%d want %d", got.Summary.Eligible, usecases.MaxSummarySamples)
	}
}
