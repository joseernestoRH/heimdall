package incident

import (
	"errors"
	"time"
)

// ErrInvalidThresholds is returned when open/resolve thresholds are below 1.
var ErrInvalidThresholds = errors.New("incident thresholds must be >= 1")

// Thresholds are consecutive eligible outcome counts required to open/resolve.
type Thresholds struct {
	OpenAfter    int
	ResolveAfter int
}

// Action is what Apply should do.
type Action string

const (
	ActionNone    Action = ""
	ActionOpen    Action = "open"
	ActionResolve Action = "resolve"
)

// Decision is the pure result of evaluating thresholds against current state.
type Decision struct {
	Action   Action
	Incident Incident
	Event    Event
}

// EvaluateFor decides whether to open or resolve given the open incident (if any)
// and the current eligible streak. No I/O.
func EvaluateFor(monitorID string, open *Incident, streak Streak, th Thresholds, now time.Time) (Decision, error) {
	if th.OpenAfter < 1 || th.ResolveAfter < 1 {
		return Decision{}, ErrInvalidThresholds
	}
	now = now.UTC()

	if open == nil {
		if streak.Failures < th.OpenAfter {
			return Decision{Action: ActionNone}, nil
		}
		realID, loc := SplitLocationScope(monitorID)
		inc, err := NewOpenAt(realID, loc, now)
		if err != nil {
			return Decision{}, err
		}
		ev, err := NewEvent(inc, EventOpened, now)
		if err != nil {
			return Decision{}, err
		}
		return Decision{Action: ActionOpen, Incident: inc, Event: ev}, nil
	}

	if open.State != StateOpen {
		return Decision{Action: ActionNone}, nil
	}
	if streak.Successes < th.ResolveAfter {
		return Decision{Action: ActionNone}, nil
	}
	resolved, err := open.Resolve(now, open.Version)
	if err != nil {
		return Decision{}, err
	}
	ev, err := NewEvent(resolved, EventResolved, now)
	if err != nil {
		return Decision{}, err
	}
	return Decision{Action: ActionResolve, Incident: resolved, Event: ev}, nil
}
