package incident

import (
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

// Streak is the consecutive eligible outcome count from newest history.
type Streak struct {
	Failures  int // consecutive unhealthy from newest eligible
	Successes int // consecutive healthy from newest eligible
}

// CountStreak walks newest-first records, ignoring ineligible checks (e.g. canceled).
// The first eligible outcome sets the direction; further eligible outcomes of the
// same kind increment; the opposite kind stops the walk.
func CountStreak(newestFirst []check.Record) Streak {
	var s Streak
	var direction check.Outcome
	for _, r := range newestFirst {
		if !check.IsEligible(r) {
			continue
		}
		if direction == "" {
			direction = r.Outcome
		}
		if r.Outcome != direction {
			break
		}
		if direction == check.OutcomeHealthy {
			s.Successes++
		} else {
			s.Failures++
		}
	}
	return s
}
