package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

const defaultPersistTimeout = 5 * time.Second

// RunDueCheck probes one already-claimed monitor and persists the outcome.
type RunDueCheck struct {
	checks         ports.CheckRepository
	probe          ports.ProbeClient
	clock          ports.Clock
	retention      time.Duration
	persistTimeout time.Duration
	incidents      *EvaluateIncident // optional; nil skips T008 evaluation
}

// NewRunDueCheck constructs the use case.
// persistTimeout bounds check persistence and should align with the process
// shutdown budget (typically Config.ShutdownTimeout). Zero uses a safe default.
func NewRunDueCheck(checks ports.CheckRepository, probe ports.ProbeClient, clock ports.Clock, retention, persistTimeout time.Duration) *RunDueCheck {
	return NewRunDueCheckWithIncidents(checks, probe, clock, retention, persistTimeout, nil)
}

// NewRunDueCheckWithIncidents constructs RunDueCheck with optional incident evaluation.
func NewRunDueCheckWithIncidents(checks ports.CheckRepository, probe ports.ProbeClient, clock ports.Clock, retention, persistTimeout time.Duration, incidents *EvaluateIncident) *RunDueCheck {
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	if persistTimeout <= 0 {
		persistTimeout = defaultPersistTimeout
	}
	if clock == nil {
		clock = systemClock{}
	}
	return &RunDueCheck{
		checks:         checks,
		probe:          probe,
		clock:          clock,
		retention:      retention,
		persistTimeout: persistTimeout,
		incidents:      incidents,
	}
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// Execute runs the probe for the authoritative claimed monitor.
//
// After a successful ClaimDue, cancellation before or during the probe still
// persists a classified canceled/timeout result so the claimed slot is recorded.
// Persistence uses WithoutCancel + persistTimeout so shutdown can finish writes.
//
// Crash window: NextCheckAt was already advanced by ClaimDue; if the process
// dies before Put succeeds, that scheduled slot is skipped (at-most-once under
// crash — not exactly-once).
func (uc *RunDueCheck) Execute(ctx context.Context, m monitor.Monitor, scheduledAt time.Time) (check.Record, error) {
	if !m.Enabled {
		return check.Record{}, fmt.Errorf("monitor %s is disabled", m.ID)
	}

	var res check.Result
	if err := ctx.Err(); err != nil {
		// Cancelled after claim, before probe — still record the claimed slot.
		res = check.Unhealthy(classifyCtx(ctx), nil, 0, uc.clock.Now().UTC())
	} else {
		var err error
		res, err = uc.probe.Check(ctx, ports.ProbeRequest{
			URL:     m.URL,
			Timeout: m.Timeout,
		})
		if err != nil {
			if ctx.Err() != nil {
				res = check.Unhealthy(classifyCtx(ctx), nil, 0, uc.clock.Now().UTC())
			} else {
				return check.Record{}, fmt.Errorf("probe: %w", err)
			}
		}
	}

	rec, err := check.NewRecord(m.ID, scheduledAt, res, uc.retention)
	if err != nil {
		return check.Record{}, err
	}

	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), uc.persistTimeout)
	defer cancel()
	if err := uc.checks.Put(persistCtx, rec); err != nil {
		return check.Record{}, fmt.Errorf("persist check: %w", err)
	}
	if uc.incidents != nil {
		// Incident evaluation uses the same persist budget so shutdown can finish.
		// It resumes from a per-monitor checkpoint, so a failure here is
		// recovered by the next evaluation of this monitor.
		if err := uc.incidents.ExecuteForOwner(persistCtx, m.ID, m.OwnerID); err != nil {
			return rec, fmt.Errorf("evaluate incident: %w", err)
		}
	}
	return rec, nil
}

func classifyCtx(ctx context.Context) check.FailureReason {
	if ctx.Err() == context.DeadlineExceeded {
		return check.ReasonTimeout
	}
	return check.ReasonCanceled
}
