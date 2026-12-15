package repocontract

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// RunIncidentRepository exercises behavior shared by incident repository
// adapters (memory and DynamoDB). Subtests use distinct monitor IDs so one
// repository instance can be reused.
func RunIncidentRepository(t *testing.T, repo ports.IncidentRepository, now time.Time) {
	t.Helper()
	ctx := context.Background()
	now = now.UTC().Truncate(time.Millisecond)
	const destination = "whd1_contract"

	openWithEvent := func(t *testing.T, monitorID string, at time.Time, trVersion int, enqueue bool) (incident.Incident, incident.Event) {
		t.Helper()
		inc, err := incident.NewOpen(monitorID, at)
		if err != nil {
			t.Fatal(err)
		}
		inc.OwnerID = "owner-contract"
		ev, err := incident.NewEvent(inc, incident.EventOpened, at)
		if err != nil {
			t.Fatal(err)
		}
		ev.Destination = destination
		tr := incident.Tracker{MonitorID: monitorID, LastCheckSK: "sk-open", LastCheckAt: at, Failures: 2}
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
			Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: enqueue,
			Tracker: tr, ExpectedTrackerVersion: trVersion,
		}); err != nil {
			t.Fatalf("open: %v", err)
		}
		return inc, ev
	}

	t.Run("tracker_absent_then_versioned", func(t *testing.T) {
		id := uniqueID(t, "mon")
		empty, err := repo.GetTracker(ctx, id)
		if err != nil || empty.Version != 0 || empty.LastCheckSK != "" || empty.MonitorID != id {
			t.Fatalf("empty=%+v err=%v", empty, err)
		}
		tr := incident.Tracker{MonitorID: id, LastCheckSK: "sk-1", LastCheckAt: now, Failures: 1}
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{Tracker: tr}); err != nil {
			t.Fatalf("advance: %v", err)
		}
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{Tracker: tr}); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("stale err=%v want conflict", err)
		}
		tr.LastCheckSK, tr.Failures, tr.Successes = "sk-2", 0, 1
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{Tracker: tr, ExpectedTrackerVersion: 1}); err != nil {
			t.Fatalf("second advance: %v", err)
		}
		got, err := repo.GetTracker(ctx, id)
		if err != nil || got.Version != 2 || got.LastCheckSK != "sk-2" || got.Successes != 1 || got.Failures != 0 || !got.LastCheckAt.Equal(now) {
			t.Fatalf("tracker=%+v err=%v", got, err)
		}
	})

	t.Run("open_resolve_preserves_event_destination", func(t *testing.T) {
		id := uniqueID(t, "mon")
		inc, ev := openWithEvent(t, id, now, 0, true)
		got, err := repo.GetEvent(ctx, ev.ID)
		if err != nil || got.Destination != destination || got.State != incident.DeliveryPending || got.Attempts != 0 {
			t.Fatalf("event=%+v err=%v", got, err)
		}
		due, err := repo.ListDueEvents(ctx, now.Add(time.Second), 1000)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, d := range due {
			if d.ID == ev.ID {
				found = d.Destination == destination
			}
		}
		if !found {
			t.Fatal("due list must include the event with its destination")
		}
		open, err := repo.GetOpenByMonitor(ctx, id)
		if err != nil || open.ID != inc.ID {
			t.Fatalf("open=%+v err=%v", open, err)
		}
		resolved, err := open.Resolve(now.Add(time.Minute), open.Version)
		if err != nil {
			t.Fatal(err)
		}
		rev, _ := incident.NewEvent(resolved, incident.EventResolved, now.Add(time.Minute))
		rev.Destination = destination
		tr := incident.Tracker{MonitorID: id, LastCheckSK: "sk-res", LastCheckAt: now.Add(time.Minute), Successes: 2}
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
			Action: incident.ActionResolve, Incident: resolved, Event: rev, Enqueue: true,
			Tracker: tr, ExpectedTrackerVersion: 1,
		}); err != nil {
			t.Fatalf("resolve: %v", err)
		}
		if _, err := repo.GetOpenByMonitor(ctx, id); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("err=%v want not found", err)
		}
		if got, err := repo.GetEvent(ctx, rev.ID); err != nil || got.Destination != destination {
			t.Fatalf("resolved event=%+v err=%v", got, err)
		}
	})

	t.Run("failed_transition_is_all_or_nothing", func(t *testing.T) {
		id := uniqueID(t, "mon")
		inc, ev := openWithEvent(t, id, now, 0, true)
		tr := incident.Tracker{MonitorID: id, LastCheckSK: "sk-dup", LastCheckAt: now, Failures: 3}
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
			Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: true,
			Tracker: tr, ExpectedTrackerVersion: 1,
		}); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("duplicate open err=%v want conflict", err)
		}
		got, _ := repo.GetTracker(ctx, id)
		if got.Version != 1 || got.LastCheckSK != "sk-open" {
			t.Fatalf("tracker advanced by failed transaction: %+v", got)
		}
	})

	t.Run("enqueue_false_writes_no_event", func(t *testing.T) {
		id := uniqueID(t, "mon")
		_, ev := openWithEvent(t, id, now, 0, false)
		if _, err := repo.GetEvent(ctx, ev.ID); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("err=%v want not found", err)
		}
	})

	t.Run("delivery_updates_conditional_on_attempts", func(t *testing.T) {
		id := uniqueID(t, "mon")
		_, ev := openWithEvent(t, id, now, 0, true)
		if err := repo.MarkAttempt(ctx, ev.ID, 0, ports.DeliveryAttempt{
			Attempts: 1, NextAttempt: now.Add(time.Hour), LastError: "timeout", At: now,
		}); err != nil {
			t.Fatal(err)
		}
		if err := repo.MarkAttempt(ctx, ev.ID, 0, ports.DeliveryAttempt{Attempts: 1, NextAttempt: now, At: now}); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("stale attempt err=%v want conflict", err)
		}
		if err := repo.MarkDelivered(ctx, ev.ID, 0, now); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("stale delivered err=%v want conflict", err)
		}
		got, _ := repo.GetEvent(ctx, ev.ID)
		if got.Attempts != 1 || !got.NextAttempt.Equal(now.Add(time.Hour)) || got.LastError != "timeout" || got.Destination != destination {
			t.Fatalf("event=%+v", got)
		}
		if err := repo.MarkAttempt(ctx, ev.ID, 1, ports.DeliveryAttempt{
			Attempts: 1, LastError: "destination_mismatch", DeadLetter: true, At: now,
		}); err != nil {
			t.Fatal(err)
		}
		got, _ = repo.GetEvent(ctx, ev.ID)
		if got.State != incident.DeliveryDeadLettered || got.LastError != "destination_mismatch" {
			t.Fatalf("event=%+v", got)
		}
		if err := repo.MarkDelivered(ctx, ev.ID, 1, now); !errors.Is(err, ports.ErrConflict) {
			t.Fatalf("dead-lettered must not become delivered: %v", err)
		}
		due, _ := repo.ListDueEvents(ctx, now.Add(2*time.Hour), 1000)
		for _, d := range due {
			if d.ID == ev.ID {
				t.Fatal("dead-lettered event must leave the due list")
			}
		}
	})
}
