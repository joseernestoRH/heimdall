package usecases_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func seedOwnedMonitor(t *testing.T, repo ports.MonitorRepository, id, owner string) {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: owner, Name: "fixture", URL: "https://status.example.com/health",
		Interval: time.Minute, Timeout: 5 * time.Second, Enabled: true,
		CreatedAt: historyNow.Add(-24 * time.Hour), UpdatedAt: historyNow.Add(-24 * time.Hour), Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
}

func TestEvaluateIncident_StampsCallerOwner(t *testing.T) {
	checks, incidents := memory.NewCheckRepository(), memory.NewIncidentRepository()
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{OpenAfter: 2, ResolveAfter: 2})
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if err := uc.ExecuteForOwner(context.Background(), "m1", "owner-a"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(context.Background(), "m1")
	if err != nil || open.OwnerID != "owner-a" {
		t.Fatalf("open=%+v err=%v", open, err)
	}
	page, err := incidents.ListByOwner(context.Background(), "owner-a", ports.IncidentListQuery{Status: ports.IncidentStatusOpen})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != open.ID {
		t.Fatalf("owner list=%+v err=%v", page, err)
	}
}

func TestEvaluateIncident_ReconcilerResolvesOwnerFromMonitor(t *testing.T) {
	checks, incidents, monitors := memory.NewCheckRepository(), memory.NewIncidentRepository(), memory.NewMonitorRepository()
	seedOwnedMonitor(t, monitors, "m1", "owner-b")
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{OpenAfter: 2, ResolveAfter: 2, Monitors: monitors})
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if _, err := usecases.NewReconcileIncidents(monitors, uc, 10).Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(context.Background(), "m1")
	if err != nil || open.OwnerID != "owner-b" {
		t.Fatalf("open=%+v err=%v", open, err)
	}
	// Resolution keeps the owner stamped at open time.
	putEligible(t, checks, "m1", historyNow.Add(-40*time.Second), true)
	putEligible(t, checks, "m1", historyNow.Add(-20*time.Second), true)
	if err := uc.Execute(context.Background(), "m1"); err != nil {
		t.Fatal(err)
	}
	page, err := incidents.ListByOwner(context.Background(), "owner-b", ports.IncidentListQuery{Status: ports.IncidentStatusResolved})
	if err != nil || len(page.Items) != 1 || page.Items[0].OwnerID != "owner-b" {
		t.Fatalf("resolved=%+v err=%v", page, err)
	}
}

type failingMonitorLookup struct{ ports.MonitorRepository }

func (failingMonitorLookup) GetByID(context.Context, string) (monitor.Monitor, error) {
	return monitor.Monitor{}, errors.New("store unavailable")
}

func TestEvaluateIncident_OwnerLookupFailureKeepsCheckpoint(t *testing.T) {
	checks, incidents := memory.NewCheckRepository(), memory.NewIncidentRepository()
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, Monitors: failingMonitorLookup{memory.NewMonitorRepository()},
	})
	putEligible(t, checks, "m1", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "m1", historyNow.Add(-time.Minute), false)
	if err := uc.Execute(context.Background(), "m1"); err == nil {
		t.Fatal("expected owner lookup error")
	}
	tr, err := incidents.GetTracker(context.Background(), "m1")
	if err != nil || tr.Version != 0 {
		t.Fatalf("checkpoint advanced despite failure: %+v err=%v", tr, err)
	}
	if _, err := incidents.GetOpenByMonitor(context.Background(), "m1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("incident opened without owner resolution: %v", err)
	}
}

func TestEvaluateIncident_DeletedMonitorOpensOwnerless(t *testing.T) {
	checks, incidents := memory.NewCheckRepository(), memory.NewIncidentRepository()
	uc := usecases.NewEvaluateIncident(checks, incidents, fixedClock{now: historyNow}, usecases.EvaluateIncidentOptions{
		OpenAfter: 2, ResolveAfter: 2, Monitors: memory.NewMonitorRepository(),
	})
	putEligible(t, checks, "gone", historyNow.Add(-2*time.Minute), false)
	putEligible(t, checks, "gone", historyNow.Add(-time.Minute), false)
	if err := uc.Execute(context.Background(), "gone"); err != nil {
		t.Fatal(err)
	}
	open, err := incidents.GetOpenByMonitor(context.Background(), "gone")
	if err != nil || open.OwnerID != "" {
		t.Fatalf("open=%+v err=%v", open, err)
	}
}
