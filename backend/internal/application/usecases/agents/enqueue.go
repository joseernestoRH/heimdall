package agents

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

// EnqueueLocation creates durable agent work after the monitor schedule was claimed.
type EnqueueLocation struct {
	jobs  ports.RemoteJobRepository
	ids   ports.IDGenerator
	clock ports.Clock
}

// NewEnqueueLocation constructs the use case.
func NewEnqueueLocation(jobs ports.RemoteJobRepository, ids ports.IDGenerator, clock ports.Clock) *EnqueueLocation {
	return &EnqueueLocation{jobs: jobs, ids: ids, clock: clock}
}

// Execute inserts a pending job for one agent location.
func (uc *EnqueueLocation) Execute(ctx context.Context, m monitor.Monitor, loc probe.Location, scheduledAt time.Time) (ports.RemoteJob, error) {
	if err := ctx.Err(); err != nil {
		return ports.RemoteJob{}, err
	}
	if loc.Type != probe.LocationAgent || strings.TrimSpace(loc.AgentID) == "" {
		return ports.RemoteJob{}, agent.ErrInvalid
	}
	jobID, err := uc.ids.NewID()
	if err != nil {
		return ports.RemoteJob{}, fmt.Errorf("job id: %w", err)
	}
	alias := strings.TrimSpace(loc.Alias)
	if alias == "" {
		alias = m.Alias
	}
	deadline := agent.LeaseDeadline(scheduledAt, m.Timeout)
	return uc.jobs.EnqueueLocation(ctx, ports.EnqueueLocationInput{
		Monitor: m, AgentID: loc.AgentID, Alias: alias, ScheduledAt: scheduledAt,
		JobID: jobID, Deadline: deadline, ExpectedVersion: m.Version,
	})
}
