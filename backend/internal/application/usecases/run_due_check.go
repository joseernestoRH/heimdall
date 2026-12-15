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
}

// NewRunDueCheck constructs the use case.
func NewRunDueCheck(checks ports.CheckRepository, probe ports.ProbeClient, clock ports.Clock, retention time.Duration) *RunDueCheck {
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	if clock == nil {
		clock = systemClock{}
	}
	return &RunDueCheck{
		checks:         checks,
		probe:          probe,
		clock:          clock,
		retention:      retention,
		persistTimeout: defaultPersistTimeout,
	}
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// Execute runs the probe for the authoritative claimed monitor.
//
// Persistence uses an independent bounded context (WithoutCancel + timeout) so
// shutdown cancellation during an active probe still records timeout/canceled
// outcomes. Cancellation before Execute starts returns without writing.
//
// Crash window: NextCheckAt was already advanced by ClaimDue; if the process
// dies before Put succeeds, that scheduled slot is skipped (at-most-once under
// crash — not exactly-once).
func (uc *RunDueCheck) Execute(ctx context.Context, m monitor.Monitor, scheduledAt time.Time) (check.Record, error) {
	if err := ctx.Err(); err != nil {
		// Cancelled before dispatch/probe — nothing to persist.
		return check.Record{}, err
	}
	if !m.Enabled {
		return check.Record{}, fmt.Errorf("monitor %s is disabled", m.ID)
	}

	res, err := uc.probe.Check(ctx, ports.ProbeRequest{
		URL:     m.URL,
		Timeout: m.Timeout,
	})
	if err != nil {
		// Unexpected probe adapter failure: synthesize canceled/timeout if ctx ended.
		if ctx.Err() != nil {
			res = check.Unhealthy(classifyCtx(ctx), nil, 0, uc.clock.Now().UTC())
		} else {
			return check.Record{}, fmt.Errorf("probe: %w", err)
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
	return rec, nil
}

func classifyCtx(ctx context.Context) check.FailureReason {
	if ctx.Err() == context.DeadlineExceeded {
		return check.ReasonTimeout
	}
	return check.ReasonCanceled
}
