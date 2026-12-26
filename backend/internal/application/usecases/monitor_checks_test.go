package usecases_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/checkcursor"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

type mutableClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *mutableClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *mutableClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

var historyNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

const week = 7 * 24 * time.Hour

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

func summarize(t *testing.T, uc *usecases.GetMonitorSummary, window time.Duration) usecases.MonitorSummary {
	t.Helper()
	got, err := uc.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1", Window: window})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestGetMonitorSummary_NoChecksIsPendingAndUndefined(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), 0)

	if got.Status != check.StatusPending || got.StatusResolution != usecases.StatusNoEligibleChecks || got.LatestCheck != nil {
		t.Fatalf("status=%q resolution=%q latest=%v", got.Status, got.StatusResolution, got.LatestCheck)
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
	if !got.Coverage.Complete || got.Truncated() || got.Coverage.RetentionLimited {
		t.Fatalf("coverage=%+v want complete", got.Coverage)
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
	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), time.Hour)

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
	if got.Truncated() || !got.Coverage.Complete {
		t.Fatalf("coverage=%+v", got.Coverage)
	}
}

func TestGetMonitorSummary_PausedMonitor(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", false)
	putCheck(t, checks, "m1", historyNow.Add(-time.Minute), check.Healthy(200, time.Millisecond, historyNow))
	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), 0)
	if got.Status != check.StatusPaused {
		t.Fatalf("status=%q want paused", got.Status)
	}
}

func TestMonitorChecks_MissingObservationsPreserveIncidentStreaks(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	incidents := memory.NewIncidentRepository()
	evaluate := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, Monitors: monitors,
	})
	summaryUC := usecases.NewGetMonitorSummary(monitors, checks, clk, week)
	listUC := usecases.NewListMonitorChecks(monitors, checks, clk, week)
	ctx := context.Background()

	failAt := historyNow.Add(-4 * time.Minute)
	putCheck(t, checks, "m1", failAt, check.Unhealthy(check.ReasonTimeout, nil, time.Millisecond, historyNow))
	if err := evaluate.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	putCheck(t, checks, "m1", historyNow.Add(-3*time.Minute), check.Result{
		Outcome: check.OutcomeUnknown, FailureReason: check.ReasonAgentOffline, CheckedAt: historyNow,
	})
	putCheck(t, checks, "m1", historyNow.Add(-2*time.Minute), check.Result{
		Outcome: check.OutcomeUnknown, FailureReason: check.ReasonLeaseExpired, CheckedAt: historyNow,
	})
	if err := evaluate.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("missing observations must not open an incident by themselves")
	}
	tr, err := incidents.GetTracker(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Failures != 1 || tr.Successes != 0 {
		t.Fatalf("tracker=%+v want failure streak preserved across gaps", tr)
	}

	putCheck(t, checks, "m1", historyNow.Add(-time.Minute), check.Unhealthy(check.ReasonHTTP5xx, nil, time.Millisecond, historyNow))
	if err := evaluate.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(ctx, "m1")
	if err != nil {
		t.Fatalf("want open after second eligible failure: %v", err)
	}
	if !open.OpenedAt.Equal(historyNow.Add(-time.Minute)) {
		t.Fatalf("openedAt=%v", open.OpenedAt)
	}

	got := summarize(t, summaryUC, time.Hour)
	if got.Status != check.StatusUnhealthy || got.LatestCheck == nil || got.LatestCheck.Outcome != check.OutcomeUnhealthy {
		t.Fatalf("status=%q latest=%+v", got.Status, got.LatestCheck)
	}
	if got.Summary.Eligible != 2 || got.Summary.Excluded != 2 || got.Summary.UptimeRatio == nil || *got.Summary.UptimeRatio != 0 {
		t.Fatalf("summary=%+v", got.Summary)
	}

	page, err := listUC.Execute(ctx, usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m1", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 4 {
		t.Fatalf("history items=%d want 4", len(page.Items))
	}
	if page.Items[1].Outcome != check.OutcomeUnknown || page.Items[1].FailureReason != check.ReasonLeaseExpired {
		t.Fatalf("history gap=%+v", page.Items[1])
	}
}

func TestGetMonitorSummary_LatestMissingObservationIsUnknown(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	putCheck(t, checks, "m1", historyNow.Add(-20*time.Minute), check.Healthy(200, 100*time.Millisecond, historyNow))
	putCheck(t, checks, "m1", historyNow.Add(-10*time.Minute), check.Unhealthy(check.ReasonTimeout, nil, time.Millisecond, historyNow))
	putCheck(t, checks, "m1", historyNow.Add(-time.Minute), check.Result{
		Outcome: check.OutcomeUnknown, FailureReason: check.ReasonAgentUnavailable, CheckedAt: historyNow,
	})
	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), time.Hour)
	if got.Status != check.StatusUnknown || got.StatusResolution != usecases.StatusResolved {
		t.Fatalf("status=%q resolution=%q", got.Status, got.StatusResolution)
	}
	if got.LatestCheck == nil || got.LatestCheck.Outcome != check.OutcomeUnknown || got.LatestCheck.FailureReason != check.ReasonAgentUnavailable {
		t.Fatalf("latest=%+v", got.LatestCheck)
	}
	if got.Summary.Eligible != 2 || got.Summary.Excluded != 1 || got.Summary.UptimeRatio == nil || *got.Summary.UptimeRatio != 0.5 {
		t.Fatalf("summary=%+v", got.Summary)
	}
	if got.Summary.Latency == nil || got.Summary.Latency.P99 != 100*time.Millisecond {
		t.Fatalf("latency=%+v", got.Summary.Latency)
	}
}

func TestGetMonitorSummary_PausedWinsOverMissingObservation(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", false)
	putCheck(t, checks, "m1", historyNow.Add(-time.Minute), check.Result{
		Outcome: check.OutcomeUnknown, FailureReason: check.ReasonAgentRevoked, CheckedAt: historyNow,
	})
	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), 0)
	if got.Status != check.StatusPaused {
		t.Fatalf("status=%q want paused", got.Status)
	}
}

func TestGetMonitorSummary_RejectsUnsupportedWindow(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	uc := usecases.NewGetMonitorSummary(monitors, checks, clk, week)
	_, err := uc.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1", Window: 2 * time.Hour})
	if !errors.Is(err, usecases.ErrInvalidWindow) {
		t.Fatalf("err=%v want ErrInvalidWindow", err)
	}
}

func TestGetMonitorSummary_StatusSkipsMoreThan100Canceled(t *testing.T) {
	clk := fixedClock{now: historyNow}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk, MaxRecordsPerMonitor: 1000})
	seedMonitor(t, monitors, "m1", "owner-a", true)
	eligibleAt := historyNow.Add(-3 * time.Hour)
	putCheck(t, checks, "m1", eligibleAt, check.Unhealthy(check.ReasonTimeout, nil, 0, historyNow))
	for i := 1; i <= 250; i++ {
		putCheck(t, checks, "m1", eligibleAt.Add(time.Duration(i)*30*time.Second), check.Unhealthy(check.ReasonCanceled, nil, 0, historyNow))
	}
	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), 0)
	if got.Status != check.StatusUnhealthy || got.StatusResolution != usecases.StatusResolved {
		t.Fatalf("status=%q resolution=%q want unhealthy/resolved", got.Status, got.StatusResolution)
	}
	if got.LatestCheck == nil || !got.LatestCheck.ScheduledAt.Equal(eligibleAt) {
		t.Fatalf("latest=%+v", got.LatestCheck)
	}
	if got.Summary.Excluded != 250 || got.Summary.Eligible != 1 {
		t.Fatalf("summary=%+v", got.Summary)
	}
}

func TestHistoryUseCases_OwnerIsolation(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m-b", "owner-b", true)
	putCheck(t, checks, "m-b", historyNow.Add(-time.Minute), check.Healthy(200, time.Millisecond, historyNow))

	list := usecases.NewListMonitorChecks(monitors, checks, clk, week)
	if _, err := list.Execute(context.Background(), usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m-b"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("list err=%v want not found", err)
	}
	summary := usecases.NewGetMonitorSummary(monitors, checks, clk, week)
	if _, err := summary.Execute(context.Background(), usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m-b"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("summary err=%v want not found", err)
	}
	if _, err := list.Execute(context.Background(), usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "missing"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("unknown err=%v want not found", err)
	}
	// A structurally valid cursor never bypasses ownership.
	c := checkcursor.Encode(checkcursor.Cursor{
		MonitorID: "m-b", From: historyNow.Add(-time.Hour), To: historyNow,
		SortKey: checkcursor.SortKey(historyNow.Add(-time.Minute), check.StableID("m-b", historyNow.Add(-time.Minute))),
	})
	if _, err := list.Execute(context.Background(), usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m-b", Cursor: c}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cursor err=%v want not found", err)
	}
}

func TestListMonitorChecks_DefaultRangeAndValidation(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	putCheck(t, checks, "m1", historyNow.Add(-8*24*time.Hour), check.Healthy(200, 0, historyNow)) // beyond retention window
	putCheck(t, checks, "m1", historyNow.Add(-time.Hour), check.Healthy(200, 0, historyNow))
	uc := usecases.NewListMonitorChecks(monitors, checks, clk, week)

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

func TestListMonitorChecks_CursorKeepsBoundsAsClockAdvances(t *testing.T) {
	clk := &mutableClock{now: historyNow}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
	seedMonitor(t, monitors, "m1", "owner-a", true)
	seedMonitor(t, monitors, "m2", "owner-a", true)
	for i := 1; i <= 5; i++ {
		putCheck(t, checks, "m1", historyNow.Add(-time.Duration(i)*time.Minute), check.Healthy(200, 0, historyNow))
	}
	uc := usecases.NewListMonitorChecks(monitors, checks, clk, week)
	ctx := context.Background()

	first, err := uc.Execute(ctx, usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m1", Limit: 2})
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" {
		t.Fatalf("first page=%+v err=%v", first, err)
	}

	clk.Advance(time.Hour)
	putCheck(t, checks, "m1", clk.Now().Add(-time.Second), check.Healthy(200, 0, historyNow))

	var got []time.Time
	for _, r := range first.Items {
		got = append(got, r.ScheduledAt)
	}
	cursor := first.NextCursor
	for cursor != "" {
		page, err := uc.Execute(ctx, usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m1", Limit: 2, Cursor: cursor})
		if err != nil {
			t.Fatalf("continuation with omitted bounds after clock advance: %v", err)
		}
		for _, r := range page.Items {
			got = append(got, r.ScheduledAt)
		}
		cursor = page.NextCursor
	}
	if len(got) != 5 {
		t.Fatalf("got %d items %v, want the original 5 without duplicates or the new check", len(got), got)
	}
	for i := 1; i < len(got); i++ {
		if !got[i].Before(got[i-1]) {
			t.Fatalf("not strictly descending: %v", got)
		}
	}

	otherTo := clk.Now()
	if _, err := uc.Execute(ctx, usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m1", Cursor: first.NextCursor, To: &otherTo}); !errors.Is(err, ports.ErrInvalidCursor) {
		t.Fatalf("different range err=%v want ErrInvalidCursor", err)
	}
	if _, err := uc.Execute(ctx, usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m2", Cursor: first.NextCursor}); !errors.Is(err, ports.ErrInvalidCursor) {
		t.Fatalf("other monitor err=%v want ErrInvalidCursor", err)
	}
	if _, err := uc.Execute(ctx, usecases.ListMonitorChecksInput{OwnerID: "owner-a", MonitorID: "m1", Cursor: "garbage"}); !errors.Is(err, ports.ErrInvalidCursor) {
		t.Fatalf("garbage err=%v want ErrInvalidCursor", err)
	}
}

func TestGetMonitorSummary_RetentionShorterThanWindow(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	putCheck(t, checks, "m1", historyNow.Add(-3*time.Hour), check.Unhealthy(check.ReasonTimeout, nil, 0, historyNow))
	putCheck(t, checks, "m1", historyNow.Add(-time.Hour), check.Healthy(200, time.Millisecond, historyNow))
	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, 2*time.Hour), 24*time.Hour)

	c := got.Coverage
	if !c.RetentionLimited || c.Complete || got.Truncated() {
		t.Fatalf("coverage=%+v want retention-limited, incomplete, not truncated", c)
	}
	if !c.From.Equal(historyNow.Add(-2*time.Hour)) || !c.To.Equal(historyNow) {
		t.Fatalf("coverage bounds=%v..%v", c.From, c.To)
	}
	if !got.RequestedWindow.From.Equal(historyNow.Add(-24 * time.Hour)) {
		t.Fatalf("requested=%+v", got.RequestedWindow)
	}
	if got.Summary.Eligible != 1 || got.Summary.Healthy != 1 {
		t.Fatalf("summary=%+v want only the retained sample", got.Summary)
	}
}

// scriptedChecks is a CheckRepository fake whose ListPage behavior is scripted.
type scriptedChecks struct {
	mu    sync.Mutex
	calls int
	list  func(ctx context.Context, call int, monitorID string, q ports.CheckQuery) (ports.CheckPage, error)
}

func (s *scriptedChecks) Put(context.Context, check.Record) error { return nil }
func (s *scriptedChecks) ListByMonitor(context.Context, string, int) ([]check.Record, error) {
	return nil, nil
}
func (s *scriptedChecks) ListPage(ctx context.Context, monitorID string, q ports.CheckQuery) (ports.CheckPage, error) {
	s.mu.Lock()
	s.calls++
	call := s.calls
	s.mu.Unlock()
	return s.list(ctx, call, monitorID, q)
}

func (s *scriptedChecks) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func cursorAt(monitorID string, q ports.CheckQuery, at time.Time) string {
	return checkcursor.Encode(checkcursor.Cursor{
		MonitorID: monitorID, From: q.From, To: q.To,
		SortKey: checkcursor.SortKey(at, check.StableID(monitorID, at)),
	})
}

func record(t *testing.T, monitorID string, at time.Time, res check.Result) check.Record {
	t.Helper()
	r, err := check.NewRecord(monitorID, at, res, week)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// cursorPosition returns the time encoded in q.Cursor, or q.To for the first page.
func cursorPosition(t *testing.T, q ports.CheckQuery) time.Time {
	t.Helper()
	if q.Cursor == "" {
		return q.To
	}
	c, err := checkcursor.Decode(q.Cursor)
	if err != nil {
		t.Errorf("use case sent invalid cursor: %v", err)
		return q.To
	}
	at, _ := checkcursor.SortKeyTime(c.SortKey)
	return at
}

func summaryWith(t *testing.T, checks ports.CheckRepository, limits usecases.HistoryLimits) *usecases.GetMonitorSummary {
	t.Helper()
	monitors := memory.NewMonitorRepository()
	seedMonitor(t, monitors, "m1", "owner-a", true)
	return usecases.NewGetMonitorSummaryWithLimits(monitors, checks, fixedClock{now: historyNow}, week, limits)
}

func TestGetMonitorSummary_StatusFollowsEmptyPagesWithCursors(t *testing.T) {
	eligibleAt := historyNow.Add(-time.Hour)
	checks := &scriptedChecks{list: func(_ context.Context, call int, mid string, q ports.CheckQuery) (ports.CheckPage, error) {
		pos := cursorPosition(t, q)
		if pos.After(eligibleAt.Add(time.Minute)) {
			// Empty page (e.g. only expired rows read) with a valid continuation cursor.
			next := pos.Add(-10 * time.Minute)
			return ports.CheckPage{NextCursor: cursorAt(mid, q, next), Scanned: 100}, nil
		}
		return ports.CheckPage{Items: []check.Record{record(t, mid, eligibleAt, check.Healthy(200, time.Millisecond, historyNow))}, Scanned: 1}, nil
	}}
	got := summarize(t, summaryWith(t, checks, usecases.HistoryLimits{}), time.Hour)
	if got.Status != check.StatusHealthy || got.StatusResolution != usecases.StatusResolved {
		t.Fatalf("status=%q resolution=%q", got.Status, got.StatusResolution)
	}
	if !got.Coverage.Complete || got.Summary.Eligible != 1 {
		t.Fatalf("coverage=%+v summary=%+v", got.Coverage, got.Summary)
	}
}

// endlessEmpty returns empty pages forever with strictly advancing cursors.
func endlessEmpty(t *testing.T, scanned int) *scriptedChecks {
	return &scriptedChecks{list: func(_ context.Context, _ int, mid string, q ports.CheckQuery) (ports.CheckPage, error) {
		next := cursorPosition(t, q).Add(-time.Second)
		if next.Before(q.From) {
			t.Error("fake ran past range start; budget not enforced")
			return ports.CheckPage{}, nil
		}
		return ports.CheckPage{NextCursor: cursorAt(mid, q, next), Scanned: scanned}, nil
	}}
}

func TestGetMonitorSummary_ExhaustedStatusBudgetIsUnknownNotPending(t *testing.T) {
	checks := endlessEmpty(t, 0)
	got := summarize(t, summaryWith(t, checks, usecases.HistoryLimits{StatusMaxPages: 5, SummaryMaxPages: 7}), time.Hour)
	if got.Status != check.StatusUnknown || got.StatusResolution != usecases.StatusIncomplete {
		t.Fatalf("status=%q resolution=%q want unknown/incomplete", got.Status, got.StatusResolution)
	}
	if got.Coverage.TruncatedReason != usecases.TruncatedPageLimit || got.Coverage.Complete || got.Coverage.PagesRead != 7 {
		t.Fatalf("coverage=%+v want page_limit after 7 pages", got.Coverage)
	}
	if got.Summary.UptimeRatio != nil {
		t.Fatal("empty truncated coverage must not report uptime")
	}
	if checks.Calls() != 12 {
		t.Fatalf("calls=%d want 5 status + 7 summary (empty pages count)", checks.Calls())
	}
}

func TestGetMonitorSummary_ReadLimit(t *testing.T) {
	checks := endlessEmpty(t, 100)
	got := summarize(t, summaryWith(t, checks, usecases.HistoryLimits{StatusMaxRecords: 300, SummaryMaxRecords: 500}), time.Hour)
	if got.StatusResolution != usecases.StatusIncomplete || got.Status != check.StatusUnknown {
		t.Fatalf("status=%q resolution=%q", got.Status, got.StatusResolution)
	}
	if got.Coverage.TruncatedReason != usecases.TruncatedReadLimit || got.Coverage.RecordsRead != 500 {
		t.Fatalf("coverage=%+v want read_limit at 500", got.Coverage)
	}
	if checks.Calls() != 3+5 {
		t.Fatalf("calls=%d want 8", checks.Calls())
	}
}

func TestGetMonitorSummary_RepeatedCursorStops(t *testing.T) {
	checks := &scriptedChecks{list: func(_ context.Context, _ int, mid string, q ports.CheckQuery) (ports.CheckPage, error) {
		return ports.CheckPage{NextCursor: cursorAt(mid, q, historyNow.Add(-time.Minute))}, nil
	}}
	got := summarize(t, summaryWith(t, checks, usecases.HistoryLimits{}), time.Hour)
	if got.StatusResolution != usecases.StatusIncomplete || got.Status != check.StatusUnknown {
		t.Fatalf("status=%q resolution=%q", got.Status, got.StatusResolution)
	}
	if got.Coverage.TruncatedReason != usecases.TruncatedNonProgressingCursor {
		t.Fatalf("coverage=%+v want non_progressing_cursor", got.Coverage)
	}
	if checks.Calls() != 4 {
		t.Fatalf("calls=%d want 2 per scan", checks.Calls())
	}
}

func TestGetMonitorSummary_BackwardsCursorStops(t *testing.T) {
	checks := &scriptedChecks{list: func(_ context.Context, call int, mid string, q ports.CheckQuery) (ports.CheckPage, error) {
		item := record(t, mid, historyNow.Add(-30*time.Minute), check.Healthy(200, time.Millisecond, historyNow))
		// Cursor points above the record already returned.
		return ports.CheckPage{Items: []check.Record{item}, NextCursor: cursorAt(mid, q, historyNow.Add(-10*time.Minute))}, nil
	}}
	got := summarize(t, summaryWith(t, checks, usecases.HistoryLimits{}), time.Hour)
	if got.Coverage.TruncatedReason != usecases.TruncatedNonProgressingCursor {
		t.Fatalf("coverage=%+v", got.Coverage)
	}
}

func TestGetMonitorSummary_SampleLimitTruncatesWithCoverage(t *testing.T) {
	checks := &scriptedChecks{list: func(_ context.Context, _ int, mid string, q ports.CheckQuery) (ports.CheckPage, error) {
		pos := cursorPosition(t, q)
		items := make([]check.Record, 0, q.Limit)
		for i := 1; i <= q.Limit; i++ {
			items = append(items, record(t, mid, pos.Add(-time.Duration(i)*time.Second), check.Healthy(200, time.Millisecond, historyNow)))
		}
		last := items[len(items)-1].ScheduledAt
		return ports.CheckPage{Items: items, NextCursor: cursorAt(mid, q, last), Scanned: len(items)}, nil
	}}
	got := summarize(t, summaryWith(t, checks, usecases.HistoryLimits{SummaryMaxSamples: 250}), time.Hour)
	c := got.Coverage
	if c.TruncatedReason != usecases.TruncatedSampleLimit || c.Complete {
		t.Fatalf("coverage=%+v want sample_limit", c)
	}
	if got.Summary.Eligible != 250 {
		t.Fatalf("eligible=%d want 250", got.Summary.Eligible)
	}
	if want := historyNow.Add(-250 * time.Second); !c.From.Equal(want) || !got.Summary.Window.From.Equal(want) {
		t.Fatalf("coverage.from=%v summary.from=%v want %v", c.From, got.Summary.Window.From, want)
	}
	if c.PagesRead != 3 {
		t.Fatalf("pages=%d want 3", c.PagesRead)
	}
}

func TestGetMonitorSummary_SampleLimitExactlyReachedIsComplete(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	seedMonitor(t, monitors, "m1", "owner-a", true)
	for i := 1; i <= 10; i++ {
		putCheck(t, checks, "m1", historyNow.Add(-time.Duration(i)*time.Minute), check.Healthy(200, time.Millisecond, historyNow))
	}
	uc := usecases.NewGetMonitorSummaryWithLimits(monitors, checks, clk, week, usecases.HistoryLimits{SummaryMaxSamples: 10})
	got := summarize(t, uc, time.Hour)
	if got.Truncated() || !got.Coverage.Complete || got.Summary.Eligible != 10 {
		t.Fatalf("coverage=%+v eligible=%d", got.Coverage, got.Summary.Eligible)
	}
}

func TestGetMonitorSummary_DeadlineTruncates(t *testing.T) {
	checks := &scriptedChecks{list: func(ctx context.Context, _ int, _ string, _ ports.CheckQuery) (ports.CheckPage, error) {
		<-ctx.Done()
		return ports.CheckPage{}, ctx.Err()
	}}
	limits := usecases.HistoryLimits{StatusTimeout: 20 * time.Millisecond, SummaryTimeout: 20 * time.Millisecond}
	got := summarize(t, summaryWith(t, checks, limits), time.Hour)
	if got.Status != check.StatusUnknown || got.StatusResolution != usecases.StatusIncomplete {
		t.Fatalf("status=%q resolution=%q", got.Status, got.StatusResolution)
	}
	c := got.Coverage
	if c.TruncatedReason != usecases.TruncatedDeadline || c.Complete || !c.From.Equal(c.To) {
		t.Fatalf("coverage=%+v want deadline with empty coverage", c)
	}
	if got.Summary.Eligible != 0 || got.Summary.UptimeRatio != nil {
		t.Fatalf("summary=%+v", got.Summary)
	}
}

func TestGetMonitorSummary_ParentCancellationPropagates(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	checks := &scriptedChecks{list: func(c context.Context, _ int, _ string, _ ports.CheckQuery) (ports.CheckPage, error) {
		cancel()
		<-c.Done()
		return ports.CheckPage{}, c.Err()
	}}
	uc := summaryWith(t, checks, usecases.HistoryLimits{})
	_, err := uc.Execute(ctx, usecases.GetMonitorSummaryInput{OwnerID: "owner-a", MonitorID: "m1"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v want context.Canceled", err)
	}
	if checks.Calls() != 1 {
		t.Fatalf("calls=%d want 1", checks.Calls())
	}
}

func TestGetMonitorSummary_StatusUsesConsistentRead(t *testing.T) {
	var consistent []bool
	checks := &scriptedChecks{list: func(_ context.Context, _ int, _ string, q ports.CheckQuery) (ports.CheckPage, error) {
		consistent = append(consistent, q.ConsistentRead)
		return ports.CheckPage{}, nil
	}}
	summarize(t, summaryWith(t, checks, usecases.HistoryLimits{}), time.Hour)
	if len(consistent) != 2 || !consistent[0] || consistent[1] {
		t.Fatalf("consistent=%v want status strongly consistent, summary eventual", consistent)
	}
}

func seedLocatedMonitor(t *testing.T, repo *memory.MonitorRepository, id string, locs []probe.Location) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: "owner-a", Name: id, URL: "https://example.com/",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		CreatedAt: historyNow.Add(-48 * time.Hour), UpdatedAt: historyNow.Add(-48 * time.Hour), Version: 1,
		Locations: locs,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func putLocationCheck(t *testing.T, repo ports.CheckRepository, monitorID, locationID string, at time.Time, res check.Result) {
	t.Helper()
	r, err := check.NewRecordAt(monitorID, locationID, at, res, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func replaceLocations(t *testing.T, repo *memory.MonitorRepository, current monitor.Monitor, locs []probe.Location) {
	t.Helper()
	next, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: current.ID, OwnerID: current.OwnerID, Name: current.Name, URL: current.URL,
		Interval: current.Interval, Timeout: current.Timeout, Enabled: current.Enabled,
		NextCheckAt: current.NextCheckAt, CreatedAt: current.CreatedAt, UpdatedAt: historyNow, Version: current.Version,
		Probe: current.Probe, Locations: locs,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(context.Background(), next); err != nil {
		t.Fatal(err)
	}
}

func TestGetMonitorSummary_ReduceToOneLocationIgnoresRemoved(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	m := seedLocatedMonitor(t, monitors, "m1", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	putLocationCheck(t, checks, "m1", "public", historyNow.Add(-2*time.Minute), check.Healthy(200, 20*time.Millisecond, historyNow))
	putLocationCheck(t, checks, "m1", "agent:agent-a", historyNow.Add(-time.Minute), check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyNow))
	replaceLocations(t, monitors, m, []probe.Location{{Type: probe.LocationPublic}})

	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), time.Hour)
	if got.Status != check.StatusHealthy {
		t.Fatalf("status=%s want healthy from remaining public location", got.Status)
	}
	if got.LatestCheck == nil || got.LatestCheck.LocationID != "public" {
		t.Fatalf("latest=%+v", got.LatestCheck)
	}
	if got.Summary.Eligible != 1 || got.Summary.Healthy != 1 {
		t.Fatalf("summary=%+v", got.Summary)
	}
}

func TestGetMonitorSummary_StatusIndependentOfWindowAfterRebind(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	m := seedLocatedMonitor(t, monitors, "m1", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	putLocationCheck(t, checks, "m1", "public", historyNow.Add(-2*time.Hour), check.Healthy(200, 20*time.Millisecond, historyNow))
	putLocationCheck(t, checks, "m1", "agent:agent-a", historyNow.Add(-30*time.Minute), check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyNow))
	replaceLocations(t, monitors, m, []probe.Location{{Type: probe.LocationPublic}})

	uc := usecases.NewGetMonitorSummary(monitors, checks, clk, week)
	hour := summarize(t, uc, time.Hour)
	day := summarize(t, uc, 24*time.Hour)
	if hour.Status != check.StatusHealthy || day.Status != check.StatusHealthy {
		t.Fatalf("status hour=%s day=%s want healthy independent of window", hour.Status, day.Status)
	}
}

func TestGetMonitorSummary_MissingRemainingLocationDoesNotInherit(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	m := seedLocatedMonitor(t, monitors, "m1", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	putLocationCheck(t, checks, "m1", "agent:agent-a", historyNow.Add(-time.Minute), check.Healthy(200, 20*time.Millisecond, historyNow))
	replaceLocations(t, monitors, m, []probe.Location{{Type: probe.LocationPublic}})

	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), time.Hour)
	if got.Status == check.StatusHealthy {
		t.Fatalf("remaining location inherited removed location status: %+v", got)
	}
	if got.LatestCheck != nil {
		t.Fatalf("latest=%+v want none for remaining location", got.LatestCheck)
	}
}

func TestGetMonitorSummary_RebindDoesNotUsePreviousAgent(t *testing.T) {
	monitors, checks, clk := newHistoryFixture(t)
	m := seedLocatedMonitor(t, monitors, "m1", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	putLocationCheck(t, checks, "m1", "public", historyNow.Add(-2*time.Minute), check.Healthy(200, 20*time.Millisecond, historyNow))
	putLocationCheck(t, checks, "m1", "agent:agent-a", historyNow.Add(-time.Minute), check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyNow))
	replaceLocations(t, monitors, m, []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-b", Alias: "private-health"},
	})

	got := summarize(t, usecases.NewGetMonitorSummary(monitors, checks, clk, week), time.Hour)
	byID := map[string]usecases.LocationSummary{}
	for _, loc := range got.Locations {
		byID[loc.LocationID] = loc
	}
	if byID["agent:agent-b"].Status == check.StatusUnhealthy {
		t.Fatalf("rebound agent inherited previous agent status: %+v", byID["agent:agent-b"])
	}
	if byID["public"].Status != check.StatusHealthy {
		t.Fatalf("public=%s", byID["public"].Status)
	}
}
