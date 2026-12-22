package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// UpdateMonitorInput applies a partial update with optimistic locking.
type UpdateMonitorInput struct {
	OwnerID         string
	MonitorID       string
	ExpectedVersion int
	PrivateAccess   PrivateMonitorAccess

	Name      *string
	AgentID   *string
	Alias     *string
	URL       *string
	Interval  *time.Duration
	Timeout   *time.Duration
	Enabled   *bool
	Probe     *probe.Spec
	Locations []probe.Location
}

// UpdateMonitor partially updates a monitor owned by the caller.
type UpdateMonitor struct {
	repo  ports.MonitorRepository
	clock ports.Clock
}

// NewUpdateMonitor constructs the use case.
func NewUpdateMonitor(repo ports.MonitorRepository, clock ports.Clock) *UpdateMonitor {
	return &UpdateMonitor{repo: repo, clock: clock}
}

// Execute applies the patch when ownership and version checks succeed.
func (uc *UpdateMonitor) Execute(ctx context.Context, in UpdateMonitorInput) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}
	if in.ExpectedVersion < 1 {
		return monitor.Monitor{}, ErrInvalidVersion
	}

	current, err := uc.repo.GetByID(ctx, in.MonitorID)
	if err != nil {
		return monitor.Monitor{}, err
	}
	if current.OwnerID != in.OwnerID {
		return monitor.Monitor{}, ports.ErrNotFound
	}
	private := current.ExecutionMode() == monitor.ExecutionPrivateAgent
	if private {
		role := in.PrivateAccess.Role
		timingOrPauseOnly := in.Name == nil && in.URL == nil && in.AgentID == nil && in.Alias == nil && in.Probe == nil && in.Locations == nil
		if role != identity.RoleAdmin && !(role == identity.RoleOperator && timingOrPauseOnly) {
			return monitor.Monitor{}, ports.ErrForbidden
		}
	}
	if current.Version != in.ExpectedVersion {
		return monitor.Monitor{}, ports.ErrConflict
	}

	name := current.Name
	if in.Name != nil {
		name = *in.Name
	}
	agentID, alias := current.AgentID, current.Alias
	if in.AgentID != nil {
		agentID = *in.AgentID
	}
	if in.Alias != nil {
		alias = *in.Alias
	}
	rawURL := current.URL
	if in.URL != nil {
		rawURL = *in.URL
	}
	if !private && in.URL != nil {
		if err := netpolicy.ValidateMonitorURL(rawURL); err != nil {
			return monitor.Monitor{}, err
		}
	}
	interval := current.Interval
	if in.Interval != nil {
		interval = *in.Interval
	}
	timeout := current.Timeout
	if in.Timeout != nil {
		timeout = *in.Timeout
	}
	enabled := current.Enabled
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	ps := current.Probe
	if in.Probe != nil {
		ps = *in.Probe
	}
	ps = ps.WithMonitorBudget(timeout)
	if err := ps.ValidateBudget(timeout); err != nil {
		return monitor.Monitor{}, err
	}
	locs := current.Locations
	if in.Locations != nil {
		locs = in.Locations
	} else if (in.AgentID != nil || in.Alias != nil) && current.ExecutionMode() == monitor.ExecutionPrivateAgent {
		rewritten := append([]probe.Location(nil), current.EffectiveLocations()...)
		for i, loc := range rewritten {
			if loc.Type != probe.LocationAgent {
				continue
			}
			if in.AgentID != nil {
				rewritten[i].AgentID = agentID
			}
			if in.Alias != nil {
				rewritten[i].Alias = alias
			}
		}
		locs = rewritten
	}

	now := uc.clock.Now().UTC()
	nextCheckAt := current.NextCheckAt
	switch {
	case !enabled:
		nextCheckAt = time.Time{}
	case enabled && !current.Enabled:
		// Re-enable: due immediately.
		nextCheckAt = now
	case enabled && current.NextCheckAt.IsZero():
		nextCheckAt = now
	}

	next, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:          current.ID,
		OwnerID:     current.OwnerID,
		Name:        name,
		Execution:   current.Execution,
		AgentID:     agentID,
		Alias:       alias,
		URL:         rawURL,
		Interval:    interval,
		Timeout:     timeout,
		Enabled:     enabled,
		NextCheckAt: nextCheckAt,
		CreatedAt:   current.CreatedAt,
		UpdatedAt:   now,
		Version:     current.Version,
		Probe:       ps,
		Locations:   locs,
	})
	if err != nil {
		return monitor.Monitor{}, err
	}
	bindingChanged := next.AgentID != current.AgentID || next.Alias != current.Alias || in.Locations != nil
	if bindingChanged && len(next.AgentLocations()) > 0 {
		if err := authorizeAgentLocations(ctx, in.PrivateAccess, next); err != nil {
			return monitor.Monitor{}, err
		}
	}

	if err := uc.repo.Update(ctx, next); err != nil {
		return monitor.Monitor{}, fmt.Errorf("update monitor: %w", err)
	}

	next.Version = current.Version + 1
	return next, nil
}
