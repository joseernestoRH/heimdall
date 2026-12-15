package usecases_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/checkcursor"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

const reconcileHookURL = "https://hooks.example/services/RECONCILETOKEN"

func newEvaluator(checks ports.CheckRepository, incidents ports.IncidentRepository, opts usecases.EvaluateIncidentOptions) *usecases.EvaluateIncident {
	if opts.OpenAfter == 0 {
		opts.OpenAfter, opts.ResolveAfter = 2, 2
	}
	return usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, opts)
}

func TestReconcileIncidents_RecoversAfterRestartWithoutNewChecks(t *testing.T) {
	ctx := context.Background()
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	seedMonitor(t, monitors, "m1", "owner-a", true)
	// Checks persisted, then the process crashed before any evaluation ran.
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)

	// Fresh process: new evaluator and reconciler, no new check executions.
	rec := usecases.NewReconcileIncidents(monitors,
		newEvaluator(checks, incidents, usecases.EvaluateIncidentOptions{WebhookURL: reconcileHookURL}), 10)
	res, err := rec.Tick(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Transitions != 1 || res.Folded != 2 || !res.PassComplete {
		t.Fatalf("res=%+v", res)
	}
	open, err := incidents.GetOpenByMonitor(ctx, "m1")
	if err != nil {
		t.Fatalf("incident not recovered: %v", err)
	}
	ev, err := incidents.GetEvent(ctx, incident.StableEventID(open.ID, incident.EventOpened))
	if err != nil || ev.Destination != incident.DestinationID(reconcileHookURL) {
		t.Fatalf("event=%+v err=%v", ev, err)
	}
	// Idempotent: a second pass changes nothing.
	res, err = rec.Tick(ctx)
	if err != nil || res.Transitions != 0 || res.Folded != 0 {
		t.Fatalf("second pass res=%+v err=%v", res, err)
	}
}

func TestReconcileIncidents_EvaluatesPausedMonitor(t *testing.T) {
	ctx := context.Background()
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	base := memory.NewIncidentRepository()
	incidents := &flakyIncidents{IncidentRepository: base, applyErr: errors.New("dynamodb unavailable")}
	seedMonitor(t, monitors, "paused", "owner-a", false)
	eval := newEvaluator(checks, incidents, usecases.EvaluateIncidentOptions{})

	putEligible(t, checks, "paused", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "paused", historyNow.Add(-time.Minute), false)
	incidents.failApply = 1
	if err := eval.Execute(ctx, "paused"); err == nil {
		t.Fatal("want inline evaluation failure")
	}
	// The monitor is paused: no further checks will ever trigger evaluation.
	if _, err := usecases.NewReconcileIncidents(monitors, eval, 10).Tick(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := base.GetOpenByMonitor(ctx, "paused"); err != nil {
		t.Fatalf("paused monitor outage not recovered: %v", err)
	}
}

func TestReconcileIncidents_BoundedBatchesWrap(t *testing.T) {
	ctx := context.Background()
	monitors := memory.NewMonitorRepository()
	for _, id := range []string{"a", "b", "c"} {
		seedMonitor(t, monitors, id, "owner-a", true)
	}
	rec := usecases.NewReconcileIncidents(monitors,
		newEvaluator(memory.NewCheckRepository(), memory.NewIncidentRepository(), usecases.EvaluateIncidentOptions{}), 2)
	for i, want := range []struct {
		examined int
		complete bool
	}{{2, false}, {1, true}, {2, false}} {
		res, err := rec.Tick(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if res.Examined != want.examined || res.PassComplete != want.complete {
			t.Fatalf("tick %d res=%+v want examined=%d complete=%v", i, res, want.examined, want.complete)
		}
	}
}

func TestReconcileIncidents_ErrorsDoNotStopBatch(t *testing.T) {
	ctx := context.Background()
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	base := memory.NewIncidentRepository()
	incidents := &flakyIncidents{IncidentRepository: base, applyErr: errors.New("throttled"), failApply: 1}
	for _, id := range []string{"a", "b"} {
		seedMonitor(t, monitors, id, "owner-a", true)
		putEligible(t, checks, id, historyNow.Add(-2*time.Minute), false)
		putEligible(t, checks, id, historyNow.Add(-time.Minute), false)
	}
	res, err := usecases.NewReconcileIncidents(monitors, newEvaluator(checks, incidents, usecases.EvaluateIncidentOptions{}), 10).Tick(ctx)
	if err == nil || !strings.Contains(err.Error(), "monitor a") {
		t.Fatalf("err=%v want monitor a failure", err)
	}
	if res.Failed != 1 || res.Examined != 2 {
		t.Fatalf("res=%+v", res)
	}
	if _, err := base.GetOpenByMonitor(ctx, "b"); err != nil {
		t.Fatalf("monitor b must still be evaluated: %v", err)
	}
}

func TestEvaluateIncident_ConcurrentEvaluationsOpenOnce(t *testing.T) {
	ctx := context.Background()
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	// Two evaluators (e.g. two processes) plus in-process concurrency.
	evals := []*usecases.EvaluateIncident{
		newEvaluator(checks, incidents, usecases.EvaluateIncidentOptions{WebhookURL: reconcileHookURL}),
		newEvaluator(checks, incidents, usecases.EvaluateIncidentOptions{WebhookURL: reconcileHookURL}),
	}
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(e *usecases.EvaluateIncident) {
			defer wg.Done()
			errs <- e.Execute(ctx, "m1")
		}(evals[i%2])
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	due, _ := incidents.ListDueEvents(ctx, historyNow, 100)
	if len(due) != 1 {
		t.Fatalf("due events=%d want exactly one", len(due))
	}
	tr, _ := incidents.GetTracker(ctx, "m1")
	if tr.Failures != 2 {
		t.Fatalf("tracker=%+v: checks double-counted or lost", tr)
	}
}

// pagedChecks returns fixed pages regardless of the query.
type pagedChecks struct {
	ports.CheckRepository
	pages []ports.CheckPage
	calls int
}

func (s *pagedChecks) ListPage(context.Context, string, ports.CheckQuery) (ports.CheckPage, error) {
	if s.calls >= len(s.pages) {
		return ports.CheckPage{}, nil
	}
	p := s.pages[s.calls]
	s.calls++
	return p, nil
}

func failRecord(t *testing.T, monitorID string, at time.Time) check.Record {
	t.Helper()
	r, err := check.NewRecord(monitorID, at, check.Unhealthy(check.ReasonTimeout, nil, time.Millisecond, at), 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestEvaluateIncident_RepeatedCursorIsErrorAndKeepsCheckpoint(t *testing.T) {
	ctx := context.Background()
	incidents := memory.NewIncidentRepository()
	r1 := failRecord(t, "m1", historyNow.Add(-3*time.Minute))
	r2 := failRecord(t, "m1", historyNow.Add(-2*time.Minute))
	cursor := checkcursor.Encode(checkcursor.Cursor{
		MonitorID: "m1", From: historyNow.Add(-time.Hour), To: historyNow,
		SortKey: checkcursor.SortKey(r1.ScheduledAt, r1.ID), Ascending: true,
	})
	checks := &pagedChecks{pages: []ports.CheckPage{
		{Items: []check.Record{r1}, NextCursor: cursor},
		{Items: []check.Record{r2}, NextCursor: cursor},
	}}
	eval := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{OpenAfter: 5, ResolveAfter: 2})
	err := eval.Execute(ctx, "m1")
	if !errors.Is(err, usecases.ErrEvaluationCursor) {
		t.Fatalf("err=%v want ErrEvaluationCursor", err)
	}
	tr, _ := incidents.GetTracker(ctx, "m1")
	if tr.Version != 0 || tr.LastCheckSK != "" {
		t.Fatalf("uncommitted progress must not be persisted on cursor error: %+v", tr)
	}
}

func TestEvaluateIncident_NonProgressingRecordsAreError(t *testing.T) {
	ctx := context.Background()
	incidents := memory.NewIncidentRepository()
	r1 := failRecord(t, "m1", historyNow.Add(-2*time.Minute))
	older := failRecord(t, "m1", historyNow.Add(-3*time.Minute))
	checks := &pagedChecks{pages: []ports.CheckPage{{Items: []check.Record{r1, older}}}}
	eval := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{OpenAfter: 5, ResolveAfter: 2})
	if err := eval.Execute(ctx, "m1"); !errors.Is(err, usecases.ErrEvaluationCursor) {
		t.Fatalf("err=%v want ErrEvaluationCursor", err)
	}
}

func TestEvaluateIncident_CursorErrorKeepsLastCommittedTransition(t *testing.T) {
	ctx := context.Background()
	incidents := memory.NewIncidentRepository()
	r1 := failRecord(t, "m1", historyNow.Add(-4*time.Minute))
	r2 := failRecord(t, "m1", historyNow.Add(-3*time.Minute))
	r3 := failRecord(t, "m1", historyNow.Add(-2*time.Minute))
	cursor := checkcursor.Encode(checkcursor.Cursor{
		MonitorID: "m1", From: historyNow.Add(-time.Hour), To: historyNow,
		SortKey: checkcursor.SortKey(r2.ScheduledAt, r2.ID), Ascending: true,
	})
	checks := &pagedChecks{pages: []ports.CheckPage{
		{Items: []check.Record{r1, r2}, NextCursor: cursor},
		{Items: []check.Record{r3}, NextCursor: cursor},
	}}
	eval := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{OpenAfter: 2, ResolveAfter: 2})
	if err := eval.Execute(ctx, "m1"); !errors.Is(err, usecases.ErrEvaluationCursor) {
		t.Fatalf("err=%v", err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); err != nil {
		t.Fatalf("committed open must survive: %v", err)
	}
	tr, _ := incidents.GetTracker(ctx, "m1")
	if tr.LastCheckSK != checkcursor.SortKey(r2.ScheduledAt, r2.ID) || tr.Failures != 2 {
		t.Fatalf("checkpoint=%+v want last commit at r2", tr)
	}
}

func TestEvaluateIncident_ReportsRetentionGapAndIncomplete(t *testing.T) {
	ctx := context.Background()
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	oldAt := historyNow.Add(-48 * time.Hour)
	stale := incident.Tracker{MonitorID: "m1", LastCheckSK: checkcursor.SortKey(oldAt, check.StableID("m1", oldAt)), LastCheckAt: oldAt, Failures: 1}
	if err := incidents.ApplyTransition(ctx, ports.IncidentTransition{Tracker: stale}); err != nil {
		t.Fatal(err)
	}
	for i := 3; i > 0; i-- {
		putEligible(t, checks, "m1", historyNow.Add(-time.Duration(i)*time.Minute), true)
	}
	eval := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, Lookback: 24 * time.Hour, MaxRecords: 2,
	})
	res, err := eval.Evaluate(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if !res.RetentionGap || res.Complete || res.Folded != 2 {
		t.Fatalf("res=%+v want gap, incomplete, folded=2", res)
	}
	res, err = eval.Evaluate(ctx, "m1")
	if err != nil || res.RetentionGap || !res.Complete || res.Folded != 1 {
		t.Fatalf("second res=%+v err=%v", res, err)
	}
}
