package agents

import (
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

// AcceptResultInput validates and commits a typed agent report.
type AcceptResultInput struct {
	Principal agent.Principal
	Report    agent.Report
	Retention time.Duration
}

// AcceptResult commits at most one durable observation per job.
type AcceptResult struct {
	agents    ports.AgentRepository
	jobs      ports.RemoteJobRepository
	committer ports.RemoteResultCommitter
	clock     ports.Clock
}

// NewAcceptResult constructs the use case.
func NewAcceptResult(agents ports.AgentRepository, jobs ports.RemoteJobRepository, committer ports.RemoteResultCommitter, clock ports.Clock) *AcceptResult {
	return &AcceptResult{agents: agents, jobs: jobs, committer: committer, clock: clock}
}

// Execute validates authority and persists the result idempotently.
func (uc *AcceptResult) Execute(ctx context.Context, in AcceptResultInput) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	now := uc.clock.Now().UTC()
	st, err := uc.agents.Get(ctx, in.Principal.Key)
	if err != nil || !st.Allows(in.Principal, now) {
		return false, agent.ErrDenied
	}
	job, err := uc.jobs.GetJob(ctx, in.Report.ID)
	if err != nil {
		return false, agent.ErrDenied
	}
	if !job.BoundTo(in.Principal) {
		return false, agent.ErrDenied
	}
	if job.Status == ports.RemoteJobCompleted && job.Fence == in.Report.Fence {
		return true, nil
	}
	res, err := job.Result(in.Report, now)
	if err != nil {
		return false, err
	}
	retention := in.Retention
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	rec, err := check.NewRecordAt(job.MonitorID, "agent:"+job.AgentID, job.ScheduledAt, res, retention)
	if err != nil {
		return false, err
	}
	if err := uc.committer.Commit(ctx, ports.CommitRemoteResultInput{
		Principal: in.Principal, Job: job, Report: in.Report, Result: res, Record: rec, Now: now,
	}); err != nil {
		return false, err
	}
	return true, nil
}
