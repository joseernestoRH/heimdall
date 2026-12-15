package incident_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

var now = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func TestDestinationID_StableNonSecretAndDistinct(t *testing.T) {
	a := incident.DestinationID("https://hooks.example.test/services/SECRETTOKEN?k=SECRETQUERY")
	if a == "" || a != incident.DestinationID(" https://hooks.example.test/services/SECRETTOKEN?k=SECRETQUERY ") {
		t.Fatalf("not stable: %q", a)
	}
	if strings.Contains(a, "SECRET") || strings.Contains(a, "hooks.example") {
		t.Fatalf("leaks url: %q", a)
	}
	if a == incident.DestinationID("https://hooks.example.test/services/OTHERTOKEN?k=SECRETQUERY") {
		t.Fatal("different URLs must have different identities")
	}
	if incident.DestinationID("") != "" {
		t.Fatal("empty URL has no identity")
	}
}

func TestTracker_ObserveOldestFirst(t *testing.T) {
	oldestFirst := []check.Record{
		{Outcome: check.OutcomeHealthy, ScheduledAt: now},
		{Outcome: check.OutcomeUnhealthy, FailureReason: check.ReasonTimeout, ScheduledAt: now.Add(time.Minute)},
		{Outcome: check.OutcomeUnhealthy, FailureReason: check.ReasonCanceled, ScheduledAt: now.Add(2 * time.Minute)},
		{Outcome: check.OutcomeUnhealthy, FailureReason: check.ReasonDNS, ScheduledAt: now.Add(3 * time.Minute)},
	}
	tr := incident.NewTracker("m1")
	for i, r := range oldestFirst {
		tr = tr.Observe(r, string(rune('a'+i)))
	}
	if s := tr.Streak(); s.Failures != 2 || s.Successes != 0 {
		t.Fatalf("streak=%+v want failures=2 (canceled ignored, healthy reset)", s)
	}
	if tr.LastCheckSK != "d" || !tr.LastCheckAt.Equal(now.Add(3*time.Minute)) {
		t.Fatalf("checkpoint=%q %v", tr.LastCheckSK, tr.LastCheckAt)
	}
}

func TestTracker_CanceledAdvancesCheckpointOnly(t *testing.T) {
	tr := incident.NewTracker("m1").Observe(check.Record{Outcome: check.OutcomeHealthy, ScheduledAt: now}, "a")
	tr = tr.Observe(check.Record{Outcome: check.OutcomeUnhealthy, FailureReason: check.ReasonCanceled, ScheduledAt: now.Add(time.Minute)}, "b")
	if s := tr.Streak(); s.Successes != 1 || s.Failures != 0 || tr.LastCheckSK != "b" {
		t.Fatalf("tracker=%+v", tr)
	}
}

func TestEvaluate_OpenAfterTwoFailures(t *testing.T) {
	th := incident.Thresholds{OpenAfter: 2, ResolveAfter: 2}
	d, err := incident.EvaluateFor("m1", nil, incident.Streak{Failures: 2}, th, now)
	if err != nil || d.Action != incident.ActionOpen {
		t.Fatalf("d=%+v err=%v", d, err)
	}
	if d.Incident.State != incident.StateOpen || d.Event.Type != incident.EventOpened {
		t.Fatalf("incident=%+v event=%+v", d.Incident, d.Event)
	}
	if d.Event.ID != incident.StableEventID(d.Incident.ID, incident.EventOpened) {
		t.Fatalf("event id=%q", d.Event.ID)
	}
}

func TestEvaluate_NoOpenBelowThreshold(t *testing.T) {
	th := incident.Thresholds{OpenAfter: 2, ResolveAfter: 2}
	d, err := incident.EvaluateFor("m1", nil, incident.Streak{Failures: 1}, th, now)
	if err != nil || d.Action != incident.ActionNone {
		t.Fatalf("d=%+v err=%v", d, err)
	}
}

func TestEvaluate_ResolveAfterTwoSuccesses(t *testing.T) {
	th := incident.Thresholds{OpenAfter: 2, ResolveAfter: 2}
	open, err := incident.NewOpen("m1", now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	d, err := incident.EvaluateFor("m1", &open, incident.Streak{Successes: 2}, th, now)
	if err != nil || d.Action != incident.ActionResolve {
		t.Fatalf("d=%+v err=%v", d, err)
	}
	if d.Incident.State != incident.StateResolved || d.Event.Type != incident.EventResolved {
		t.Fatalf("incident=%+v event=%+v", d.Incident, d.Event)
	}
	if d.Incident.Version != 2 || d.Incident.ResolvedAt == nil {
		t.Fatalf("resolved fields=%+v", d.Incident)
	}
}

func TestEvaluate_NoResolveWhileOpenBelowThreshold(t *testing.T) {
	th := incident.Thresholds{OpenAfter: 2, ResolveAfter: 2}
	open, _ := incident.NewOpen("m1", now.Add(-time.Hour))
	d, err := incident.EvaluateFor("m1", &open, incident.Streak{Successes: 1, Failures: 0}, th, now)
	if err != nil || d.Action != incident.ActionNone {
		t.Fatalf("d=%+v err=%v", d, err)
	}
}

func TestEvaluate_DoesNotReopenWhileOpen(t *testing.T) {
	th := incident.Thresholds{OpenAfter: 2, ResolveAfter: 2}
	open, _ := incident.NewOpen("m1", now.Add(-time.Hour))
	d, err := incident.EvaluateFor("m1", &open, incident.Streak{Failures: 5}, th, now)
	if err != nil || d.Action != incident.ActionNone {
		t.Fatalf("d=%+v err=%v want none while already open", d, err)
	}
}

func TestEvaluate_InvalidThresholds(t *testing.T) {
	_, err := incident.EvaluateFor("m1", nil, incident.Streak{Failures: 2}, incident.Thresholds{}, now)
	if !errors.Is(err, incident.ErrInvalidThresholds) {
		t.Fatalf("err=%v", err)
	}
}

func TestStableIDsDeterministic(t *testing.T) {
	a := incident.StableIncidentID("m1", now)
	b := incident.StableIncidentID("m1", now)
	if a != b || a != "m1:2026-12-14T12:00:00.000000000Z" {
		t.Fatalf("id=%q", a)
	}
	if incident.StableEventID(a, incident.EventOpened) != a+"#opened" {
		t.Fatal("event id")
	}
}

func TestParseIncidentID(t *testing.T) {
	id := incident.StableIncidentID("mon:with:colons", now.Add(123*time.Nanosecond))
	mon, at, err := incident.ParseIncidentID(id)
	if err != nil || mon != "mon:with:colons" || !at.Equal(now.Add(123*time.Nanosecond)) {
		t.Fatalf("mon=%q at=%v err=%v", mon, at, err)
	}
	for _, bad := range []string{"", "m1", ":2026-12-14T12:00:00.000000000Z", "m1:2026-12-14T12:00:00Z", "m1;2026-12-14T12:00:00.000000000Z", "m1:2026-13-14T12:00:00.000000000Z"} {
		if _, _, err := incident.ParseIncidentID(bad); err == nil {
			t.Fatalf("expected error for %q", bad)
		}
	}
}
