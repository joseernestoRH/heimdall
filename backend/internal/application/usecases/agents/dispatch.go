package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// DispatchPrivate schedules a private monitor slot as durable agent work.
type DispatchPrivate struct {
	jobs  ports.RemoteJobRepository
	ids   ports.IDGenerator
	clock ports.Clock
}

// NewDispatchPrivate constructs the use case.
func NewDispatchPrivate(jobs ports.RemoteJobRepository, ids ports.IDGenerator, clock ports.Clock) *DispatchPrivate {
	return &DispatchPrivate{jobs: jobs, ids: ids, clock: clock}
}

// Execute claims the schedule and creates a pending remote job.
func (uc *DispatchPrivate) Execute(ctx context.Context, m monitor.Monitor, scheduledAt time.Time) (ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return ports.RemoteJob{}, err
	}
	if m.ExecutionMode() != monitor.ExecutionPrivateAgent {
		return ports.RemoteJob{}, agent.ErrInvalid
	}
	now := uc.clock.Now().UTC()
	jobID, err := uc.ids.NewID()
	if err != nil {
		return ports.RemoteJob{}, fmt.Errorf("job id: %w", err)
	}
	nextDue := now.Add(m.Interval)
	deadline := agent.LeaseDeadline(scheduledAt, m.Timeout)
	return uc.jobs.DispatchPrivate(ctx, ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: scheduledAt, NextDue: nextDue,
		JobID: jobID, Deadline: deadline, ExpectedVersion: m.Version,
	})
}
