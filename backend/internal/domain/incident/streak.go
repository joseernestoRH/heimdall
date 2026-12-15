package incident

import (
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

// Streak is the current run of consecutive eligible outcomes.
type Streak struct {
	Failures  int
	Successes int
}

// Tracker is the per-monitor evaluation checkpoint. It records the last check
// folded into the streak so evaluation can resume after a failure without
// skipping or double-counting checks. Version is the stored version
// (0 = never persisted) used for optimistic concurrency.
type Tracker struct {
	MonitorID   string
	LastCheckSK string
	LastCheckAt time.Time
	Failures    int
	Successes   int
	Version     int
}

// NewTracker returns an empty, unpersisted tracker for monitorID.
func NewTracker(monitorID string) Tracker {
	return Tracker{MonitorID: strings.TrimSpace(monitorID)}
}

// Observe folds one check (oldest-first order) into the tracker. The checkpoint
// always advances; ineligible checks (e.g. canceled) leave the streak untouched.
func (t Tracker) Observe(r check.Record, sortKey string) Tracker {
	t.LastCheckSK = sortKey
	t.LastCheckAt = r.ScheduledAt.UTC()
	if !check.IsEligible(r) {
		return t
	}
	if r.Outcome == check.OutcomeHealthy {
		t.Successes++
		t.Failures = 0
	} else {
		t.Failures++
		t.Successes = 0
	}
	return t
}

// Streak returns the current consecutive eligible run.
func (t Tracker) Streak() Streak {
	return Streak{Failures: t.Failures, Successes: t.Successes}
}
