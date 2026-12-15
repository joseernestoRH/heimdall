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
	err := incidents.ApplyTransition(ctx, ports.IncidentTransition{
		Action:   incident.ActionOpen,
		Incident: open,
		Event:    incident.Event{ID: incident.StableEventID(open.ID, incident.EventOpened)},
		Enqueue:  true,
	})
	if !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("err=%v want conflict", err)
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
