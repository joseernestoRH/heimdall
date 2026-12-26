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

// ExpireLeases marks overdue pending/leased jobs expired and records OutcomeUnknown.
type ExpireLeases struct {
	jobs      ports.RemoteJobRepository
	committer ports.RemoteResultCommitter
	clock     ports.Clock
	retention time.Duration
	limit     int
}

// NewExpireLeases constructs the use case.
func NewExpireLeases(jobs ports.RemoteJobRepository, committer ports.RemoteResultCommitter, clock ports.Clock, retention time.Duration) *ExpireLeases {
	return &ExpireLeases{jobs: jobs, committer: committer, clock: clock, retention: retention, limit: defaultExpireBatch}
}

// Tick expires one bounded batch of overdue jobs atomically with their observation.
func (uc *ExpireLeases) Tick(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if uc.jobs == nil || uc.committer == nil {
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
		retention = agent.TerminalJobTTL
	}
	n := 0
	for _, job := range jobs {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		res := agent.Missing(check.ReasonLeaseExpired, now)
		rec, err := check.NewRecordAt(job.MonitorID, "agent:"+job.AgentID, job.ScheduledAt, res, retention)
		if err != nil {
			return n, fmt.Errorf("missing observation record: %w", err)
		}
		if err := uc.committer.Expire(ctx, ports.ExpireRemoteJobInput{Job: job, Record: rec, Now: now}); err != nil {
			if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) || errors.Is(err, agent.ErrDenied) {
				continue
			}
			return n, fmt.Errorf("expire %s: %w", job.ID, err)
		}
		n++
	}
	return n, nil
}
