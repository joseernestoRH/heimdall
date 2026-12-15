package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

func putEligible(t *testing.T, checks ports.CheckRepository, monitorID string, at time.Time, healthy bool) {
	t.Helper()
	var res check.Result
	if healthy {
		res = check.Healthy(200, time.Millisecond, at)
	} else {
		res = check.Unhealthy(check.ReasonTimeout, nil, time.Millisecond, at)
	}
	r, err := check.NewRecord(monitorID, at, res, 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := checks.Put(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func putCanceled(t *testing.T, checks ports.CheckRepository, monitorID string, at time.Time) {
	t.Helper()
	r, err := check.NewRecord(monitorID, at, check.Unhealthy(check.ReasonCanceled, nil, 0, at), 30*24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := checks.Put(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func TestEvaluateIncident_AC01_TwoFailuresOpenOneEvent(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	clk := fixedClock{now: historyNow}
	uc := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, WebhookURL: "https://hooks.example/hook",
	})
	ctx := context.Background()
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("must not open after one failure")
	}
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	ev, err := incidents.GetEvent(ctx, incident.StableEventID(open.ID, incident.EventOpened))
	if err != nil || ev.State != incident.DeliveryPending {
		t.Fatalf("event=%+v err=%v", ev, err)
	}
	if ev.Destination != incident.DestinationID("https://hooks.example/hook") {
		t.Fatalf("event destination=%q not bound to configured webhook", ev.Destination)
	}
	putEligible(t, checks, "m1", historyNow.Add(-30*time.Second), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open2, _ := incidents.GetOpenByMonitor(ctx, "m1")
	if open2.ID != open.ID {
		t.Fatalf("duplicate incident %q vs %q", open2.ID, open.ID)
	}
}

func TestEvaluateIncident_AC02_TwoSuccessesResolveOneEvent(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	clk := fixedClock{now: historyNow}
	uc := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, WebhookURL: "https://hooks.example/hook",
	})
	ctx := context.Background()
	putEligible(t, checks, "m1", historyNow.Add(-4*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-3*time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), true)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); err != nil {
		t.Fatalf("expected still open after 1 success: %v", err)
	}
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), true)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("want resolved")
	}
	ev, err := incidents.GetEvent(ctx, incident.StableEventID(open.ID, incident.EventResolved))
	if err != nil || ev.Type != incident.EventResolved {
		t.Fatalf("event=%+v err=%v", ev, err)
	}
}

func TestEvaluateIncident_AC03_DuplicateEvaluationNoSecondEvent(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	clk := fixedClock{now: historyNow}
	uc := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, WebhookURL: "https://hooks.example/hook",
	})
	ctx := context.Background()
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open, _ := incidents.GetOpenByMonitor(ctx, "m1")
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if due, _ := incidents.ListDueEvents(ctx, historyNow, 10); len(due) != 1 {
		t.Fatalf("due=%d want exactly one opened event", len(due))
	}
	tr, err := incidents.GetTracker(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	err = incidents.ApplyTransition(ctx, ports.IncidentTransition{
		Action:                 incident.ActionOpen,
		Incident:               open,
		Event:                  incident.Event{ID: incident.StableEventID(open.ID, incident.EventOpened)},
		Enqueue:                true,
		Tracker:                tr,
		ExpectedTrackerVersion: tr.Version,
	})
	if !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("err=%v want conflict", err)
	}
}

// flakyIncidents fails the next failApply ApplyTransition calls with applyErr.
type flakyIncidents struct {
	*memory.IncidentRepository
	failApply int
	applyErr  error
}

func (f *flakyIncidents) ApplyTransition(ctx context.Context, t ports.IncidentTransition) error {
	if f.failApply > 0 {
		f.failApply--
		return f.applyErr
	}
	return f.IncidentRepository.ApplyTransition(ctx, t)
}

func TestEvaluateIncident_RecoversOutageAfterEvaluationFailure(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := &flakyIncidents{IncidentRepository: memory.NewIncidentRepository(), applyErr: errors.New("dynamodb unavailable")}
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, WebhookURL: "https://hooks.example/hook",
	})
	ctx := context.Background()

	putEligible(t, checks, "m1", historyNow.Add(-3*time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	failAt := historyNow.Add(-2 * time.Minute)
	putEligible(t, checks, "m1", failAt, false)
	incidents.failApply = 1
	if err := uc.Execute(ctx, "m1"); err == nil {
		t.Fatal("infrastructure error must be returned, not swallowed")
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("failed evaluation must not open")
	}

	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), true)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(ctx, "m1")
	if err != nil {
		t.Fatalf("outage lost after evaluation failure: %v", err)
	}
	if !open.OpenedAt.Equal(failAt) {
		t.Fatalf("openedAt=%v want second failure %v", open.OpenedAt, failAt)
	}
	if _, err := incidents.GetEvent(ctx, incident.StableEventID(open.ID, incident.EventOpened)); err != nil {
		t.Fatalf("opened event: %v", err)
	}
	tr, _ := incidents.GetTracker(ctx, "m1")
	if tr.Successes != 1 || tr.Failures != 0 {
		t.Fatalf("tracker=%+v want one success after the outage", tr)
	}
}

func TestEvaluateIncident_ConflictRetriesFromFreshCheckpoint(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := &flakyIncidents{IncidentRepository: memory.NewIncidentRepository(), applyErr: ports.ErrConflict, failApply: 1}
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2,
	})
	ctx := context.Background()
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); err != nil {
		t.Fatalf("want open after retry: %v", err)
	}
}

func TestEvaluateIncident_Threshold101WithCanceledAcrossPages(t *testing.T) {
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{MaxRecordsPerMonitor: 1000})
	incidents := memory.NewIncidentRepository()
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 101, ResolveAfter: 101, WebhookURL: "https://hooks.example/hook",
	})
	ctx := context.Background()

	// 101 failures interleaved with 100 canceled checks span three pages of 100.
	start := historyNow.Add(-10 * time.Hour)
	at := start
	for i := 0; i < 101; i++ {
		if i > 0 {
			putCanceled(t, checks, "m1", at)
			at = at.Add(time.Minute)
		}
		putEligible(t, checks, "m1", at, false)
		at = at.Add(time.Minute)
	}
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(ctx, "m1")
	if err != nil {
		t.Fatalf("threshold 101 never opened: %v", err)
	}

	for i := 0; i < 101; i++ {
		putCanceled(t, checks, "m1", at)
		at = at.Add(time.Minute)
		putEligible(t, checks, "m1", at, true)
		at = at.Add(time.Minute)
	}
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("threshold 101 never resolved")
	}
	if _, err := incidents.GetEvent(ctx, incident.StableEventID(open.ID, incident.EventResolved)); err != nil {
		t.Fatalf("resolved event: %v", err)
	}
}

func TestEvaluateIncident_BudgetResumesAcrossExecutions(t *testing.T) {
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{MaxRecordsPerMonitor: 1000})
	incidents := memory.NewIncidentRepository()
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 50, ResolveAfter: 2, PageLimit: 10, MaxPages: 2, MaxRecords: 20,
	})
	ctx := context.Background()
	for i := 0; i < 50; i++ {
		putEligible(t, checks, "m1", historyNow.Add(-time.Hour+time.Duration(i)*time.Minute), false)
	}
	for run, wantFailures := range []int{20, 40} {
		if err := uc.Execute(ctx, "m1"); err != nil {
			t.Fatal(err)
		}
		tr, _ := incidents.GetTracker(ctx, "m1")
		if tr.Failures != wantFailures {
			t.Fatalf("run %d failures=%d want %d", run, tr.Failures, wantFailures)
		}
		if _, err := incidents.GetOpenByMonitor(ctx, "m1"); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("run %d opened too early", run)
		}
	}
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); err != nil {
		t.Fatalf("want open once backlog consumed: %v", err)
	}
}

func TestEvaluateIncident_SingleRecordPagesStillProgress(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 3, ResolveAfter: 2, PageLimit: 1, MaxPages: 1,
	})
	ctx := context.Background()
	for i := 3; i > 0; i-- {
		putEligible(t, checks, "m1", historyNow.Add(-time.Duration(i)*time.Minute), false)
	}
	for i := 0; i < 3; i++ {
		if err := uc.Execute(ctx, "m1"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); err != nil {
		t.Fatalf("checkpoint must not be re-read: %v", err)
	}
}

func TestEvaluateIncident_EmptyWebhookNoOutbox(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	clk := fixedClock{now: historyNow}
	uc := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, WebhookURL: "",
	})
	ctx := context.Background()
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(ctx, "m1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetEvent(ctx, incident.StableEventID(open.ID, incident.EventOpened)); !errors.Is(err, ports.ErrNotFound) {
		t.Fatal("must not enqueue without webhook URL")
	}
}

func TestEvaluateIncident_CanceledIgnoredInStreak(t *testing.T) {
	checks := memory.NewCheckRepository()
	incidents := memory.NewIncidentRepository()
	clk := fixedClock{now: historyNow}
	uc := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, WebhookURL: "https://hooks.example/hook",
	})
	ctx := context.Background()
	putEligible(t, checks, "m1", historyNow.Add(-3*time.Minute), false)
	putCanceled(t, checks, "m1", historyNow.Add(-2*time.Minute))
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if err := uc.Execute(ctx, "m1"); err != nil {
		t.Fatal(err)
	}
	if _, err := incidents.GetOpenByMonitor(ctx, "m1"); err != nil {
		t.Fatal("canceled must not break failure streak")
	}
}
