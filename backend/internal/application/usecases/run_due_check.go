package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

const defaultPersistTimeout = 5 * time.Second

// RunDueCheck probes one already-claimed monitor and persists the outcome.
type RunDueCheck struct {
	checks         ports.CheckRepository
	probe          ports.ProbeClient
	probes         ports.ProbeRegistry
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

// WithProbeRegistry attaches typed synthetic probes (T012).
func (uc *RunDueCheck) WithProbeRegistry(reg ports.ProbeRegistry) *RunDueCheck {
	if uc != nil {
		uc.probes = reg
	}
	return uc
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// Execute runs public-location probes for the authoritative claimed monitor.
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

	var last check.Record
	var ran bool
	for _, loc := range m.EffectiveLocations() {
		if loc.Type != probe.LocationPublic {
			continue
		}
		rec, err := uc.executeLocation(ctx, m, loc, scheduledAt)
		if err != nil {
			return last, err
		}
		last = rec
		ran = true
	}
	if !ran {
		return check.Record{}, fmt.Errorf("monitor %s has no public location", m.ID)
	}
	return last, nil
}

func (uc *RunDueCheck) executeLocation(ctx context.Context, m monitor.Monitor, loc probe.Location, scheduledAt time.Time) (check.Record, error) {
	var res check.Result
	if err := ctx.Err(); err != nil {
		res = check.Unhealthy(classifyCtx(ctx), nil, 0, uc.clock.Now().UTC())
	} else {
		var err error
		res, err = uc.runProbe(ctx, m)
		if err != nil {
			if ctx.Err() != nil {
				res = check.Unhealthy(classifyCtx(ctx), nil, 0, uc.clock.Now().UTC())
			} else if errors.Is(err, context.DeadlineExceeded) {
				res = check.Unhealthy(check.ReasonTimeout, nil, 0, uc.clock.Now().UTC())
			} else if errors.Is(err, context.Canceled) {
				res = check.Unhealthy(check.ReasonCanceled, nil, 0, uc.clock.Now().UTC())
			} else {
				return check.Record{}, fmt.Errorf("probe: %w", err)
			}
		}
	}

	rec, err := check.NewRecordAt(m.ID, loc.ID(), scheduledAt, res, uc.retention)
	if err != nil {
		return check.Record{}, err
	}

	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), uc.persistTimeout)
	defer cancel()
	if err := uc.checks.Put(persistCtx, rec); err != nil {
		return check.Record{}, fmt.Errorf("persist check: %w", err)
	}
	if uc.incidents != nil {
		if err := uc.incidents.ExecuteForOwnerLocation(persistCtx, m.ID, m.OwnerID, loc.ID()); err != nil {
			return rec, fmt.Errorf("evaluate incident: %w", err)
		}
	}
	return rec, nil
}

func (uc *RunDueCheck) runProbe(ctx context.Context, m monitor.Monitor) (check.Result, error) {
	budget := probe.MonitorBudget(m.Timeout)
	probeCtx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	spec := m.ProbeSpec().CapForExecution(budget)
	if uc.probes != nil && spec.Type != "" && spec.Type != probe.TypeHTTP {
		return uc.probes.RunForOwner(probeCtx, m.OwnerID, spec)
	}
	if uc.probes != nil && spec.Type == probe.TypeHTTP && spec.HTTP != nil {
		return uc.probes.RunForOwner(probeCtx, m.OwnerID, spec)
	}
	return uc.probe.Check(probeCtx, ports.ProbeRequest{
		URL:     m.URL,
		Timeout: m.Timeout,
	})
}

func classifyCtx(ctx context.Context) check.FailureReason {
	if ctx.Err() == context.DeadlineExceeded {
		return check.ReasonTimeout
	}
	return check.ReasonCanceled
}
