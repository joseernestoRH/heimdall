package dynamodb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

func TestIncidentRepositoryIntegration_AtomicOpenAndConflict(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	incTable := "heimdall-incidents-it"
	evTable := "heimdall-alert-events-it"
	if err := ddbadapter.EnsureIncidentsTable(ctx, client, incTable); err != nil {
		t.Fatal(err)
	}
	if err := ddbadapter.EnsureAlertEventsTable(ctx, client, evTable); err != nil {
		t.Fatal(err)
	}
	repo, err := ddbadapter.NewIncidentRepository(client, incTable, evTable)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("contract", func(t *testing.T) {
		repocontract.RunIncidentRepository(t, repo, now)
	})
	t.Run("reader_contract", func(t *testing.T) {
		repocontract.RunIncidentReader(t, repo, now)
	})

	empty, err := repo.GetTracker(ctx, "mon-1")
	if err != nil || empty.Version != 0 || empty.LastCheckSK != "" {
		t.Fatalf("empty tracker=%+v err=%v", empty, err)
	}
	tr := incident.Tracker{MonitorID: "mon-1", LastCheckSK: "sk-1", LastCheckAt: now, Failures: 1}
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{Tracker: tr}); err != nil {
		t.Fatalf("tracker-only advance: %v", err)
	}
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{Tracker: tr}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("stale tracker err=%v want conflict", err)
	}
	gotTr, err := repo.GetTracker(ctx, "mon-1")
	if err != nil || gotTr.Version != 1 || gotTr.LastCheckSK != "sk-1" || gotTr.Failures != 1 || !gotTr.LastCheckAt.Equal(now) {
		t.Fatalf("tracker=%+v err=%v", gotTr, err)
	}

	inc, err := incident.NewOpen("mon-1", now)
	if err != nil {
		t.Fatal(err)
	}
	inc.OwnerID = "owner-it"
	ev, err := incident.NewEvent(inc, incident.EventOpened, now)
	if err != nil {
		t.Fatal(err)
	}
	tr.LastCheckSK, tr.Failures = "sk-2", 2
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: true,
		Tracker: tr, ExpectedTrackerVersion: 1,
	}); err != nil {
		t.Fatalf("open: %v", err)
	}
	got, err := repo.GetOpenByMonitor(ctx, "mon-1")
	if err != nil || got.ID != inc.ID {
		t.Fatalf("open=%+v err=%v", got, err)
	}
	stored, err := repo.GetEvent(ctx, ev.ID)
	if err != nil || stored.State != incident.DeliveryPending {
		t.Fatalf("event=%+v err=%v", stored, err)
	}
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: true,
		Tracker: tr, ExpectedTrackerVersion: 2,
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate open err=%v want conflict", err)
	}
	if gotTr, _ := repo.GetTracker(ctx, "mon-1"); gotTr.Version != 2 {
		t.Fatalf("failed transaction must not advance tracker: %+v", gotTr)
	}

	due, err := repo.ListDueEvents(ctx, now.Add(time.Second), 100)
	if err != nil {
		t.Fatal(err)
	}
	matches := 0
	for _, d := range due {
		if d.ID == ev.ID {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("event %s appears %d times in due list", ev.ID, matches)
	}

	resolved, err := got.Resolve(now.Add(time.Minute), got.Version)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := incident.NewEvent(resolved, incident.EventResolved, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	tr.LastCheckSK, tr.Failures, tr.Successes = "sk-3", 0, 2
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
		Action: incident.ActionResolve, Incident: resolved, Event: rev, Enqueue: true,
		Tracker: tr, ExpectedTrackerVersion: 2,
	}); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if _, err := repo.GetOpenByMonitor(ctx, "mon-1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("err=%v want not found", err)
	}

	if err := repo.MarkAttempt(ctx, ev.ID, 0, ports.DeliveryAttempt{
		Attempts: 1, NextAttempt: now.Add(time.Hour), LastError: "connect", At: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkAttempt(ctx, ev.ID, 0, ports.DeliveryAttempt{
		Attempts: 1, NextAttempt: now, LastError: "stale", At: now,
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("stale attempts err=%v want conflict", err)
	}
	if err := repo.MarkDelivered(ctx, ev.ID, 0, now); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("stale delivered err=%v want conflict", err)
	}
	if err := repo.MarkAttempt(ctx, ev.ID, 1, ports.DeliveryAttempt{
		Attempts: 8, LastError: "timeout", DeadLetter: true, At: now,
	}); err != nil {
		t.Fatal(err)
	}
	dead, err := repo.GetEvent(ctx, ev.ID)
	if err != nil || dead.State != incident.DeliveryDeadLettered || dead.LastError != "timeout" || dead.Attempts != 8 {
		t.Fatalf("dead=%+v err=%v", dead, err)
	}
	if err := repo.MarkDelivered(ctx, rev.ID, 0, now); err != nil {
		t.Fatalf("deliver resolved: %v", err)
	}
	if err := repo.MarkDelivered(ctx, rev.ID, 0, now); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("redeliver err=%v want conflict", err)
	}
}
