package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// RunDueCheck probes one already-claimed monitor and persists the outcome.
type RunDueCheck struct {
	monitors  ports.MonitorRepository
	checks    ports.CheckRepository
	probe     ports.ProbeClient
	retention time.Duration
}

// NewRunDueCheck constructs the use case.
func NewRunDueCheck(monitors ports.MonitorRepository, checks ports.CheckRepository, probe ports.ProbeClient, retention time.Duration) *RunDueCheck {
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	return &RunDueCheck{
		monitors:  monitors,
		checks:    checks,
		probe:     probe,
		retention: retention,
	}
}

// Execute runs the probe for m using scheduledAt as the idempotency key instant.
// m must already have been claimed (NextCheckAt advanced) by the scheduler.
func (uc *RunDueCheck) Execute(ctx context.Context, m monitor.Monitor, scheduledAt time.Time) (check.Record, error) {
	if err := ctx.Err(); err != nil {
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
		return check.Record{}, fmt.Errorf("probe: %w", err)
	}

	rec, err := check.NewRecord(m.ID, scheduledAt, res, uc.retention)
	if err != nil {
		return check.Record{}, err
	}
	if err := uc.checks.Put(ctx, rec); err != nil {
		return check.Record{}, fmt.Errorf("persist check: %w", err)
	}
	return rec, nil
}
