package dynamodb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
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
	inc, err := incident.NewOpen("mon-1", now)
	if err != nil {
		t.Fatal(err)
	}
	ev, err := incident.NewEvent(inc, incident.EventOpened, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: true,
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
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate open err=%v want conflict", err)
	}

	due, err := repo.ListDueEvents(ctx, now.Add(time.Second), 10)
	if err != nil || len(due) != 1 || due[0].ID != ev.ID {
		t.Fatalf("due=%v err=%v", due, err)
	}

	resolved, err := got.Resolve(now.Add(time.Minute), got.Version)
	if err != nil {
		t.Fatal(err)
	}
	rev, err := incident.NewEvent(resolved, incident.EventResolved, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
		Action: incident.ActionResolve, Incident: resolved, Event: rev, Enqueue: true,
	}); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if _, err := repo.GetOpenByMonitor(ctx, "mon-1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("err=%v want not found", err)
	}

	if err := repo.MarkAttempt(ctx, ev.ID, 1, now.Add(time.Hour), "boom", false, now); err != nil {
		t.Fatal(err)
	}
	if err := repo.MarkAttempt(ctx, ev.ID, 8, now, "final", true, now); err != nil {
		t.Fatal(err)
	}
	dead, err := repo.GetEvent(ctx, ev.ID)
	if err != nil || dead.State != incident.DeliveryDeadLettered || dead.LastError != "final" {
		t.Fatalf("dead=%+v err=%v", dead, err)
	}
}
