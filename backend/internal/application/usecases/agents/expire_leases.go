package agents

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

const defaultExpireBatch = 50

// ExpireLeases marks overdue leased jobs expired and records OutcomeUnknown.
type ExpireLeases struct {
	jobs      ports.RemoteJobRepository
	checks    ports.CheckRepository
	clock     ports.Clock
	retention time.Duration
	limit     int
}

// NewExpireLeases constructs the use case.
func NewExpireLeases(jobs ports.RemoteJobRepository, checks ports.CheckRepository, clock ports.Clock, retention time.Duration) *ExpireLeases {
	return &ExpireLeases{jobs: jobs, checks: checks, clock: clock, retention: retention, limit: defaultExpireBatch}
}

// Tick expires one bounded batch of leased jobs past their deadline.
func (uc *ExpireLeases) Tick(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if uc.jobs == nil || uc.checks == nil {
		return 0, nil
	}
	now := uc.clock.Now().UTC()
	limit := uc.limit
	if limit <= 0 {
		limit = defaultExpireBatch
	}
	jobs, err := uc.jobs.ListExpired(ctx, now, limit)
	if err != nil {
		return 0, fmt.Errorf("list expired jobs: %w", err)
	}
	retention := uc.retention
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	n := 0
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		// Mark expired first so a late agent Commit cannot overwrite the gap.
		if err := uc.jobs.MarkExpired(ctx, job.ID, now); err != nil {
			if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
				continue
			}
			return n, fmt.Errorf("mark expired %s: %w", job.ID, err)
		}
		res := agent.Missing(check.ReasonLeaseExpired, now)
		rec, err := check.NewRecord(job.MonitorID, job.ScheduledAt, res, retention)
		if err != nil {
			return n, fmt.Errorf("missing observation record: %w", err)
		}
		if err := uc.checks.Put(ctx, rec); err != nil {
			return n, fmt.Errorf("persist missing observation: %w", err)
		}
		n++
	}
	return n, nil
}
