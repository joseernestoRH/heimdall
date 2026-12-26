package usecases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// PrivateMonitorAccess is supplied by the authenticated adapter, never decoded
// from the request. The zero value denies all private writes.
type PrivateMonitorAccess struct {
	Role           identity.Role
	AuthorizeAgent func(ctx context.Context, ownerID, agentID string) error
}

func (a PrivateMonitorAccess) authorizeBinding(ctx context.Context, m monitor.Monitor) error {
	if a.Role != identity.RoleAdmin || a.AuthorizeAgent == nil {
		return ports.ErrForbidden
	}
	if err := a.AuthorizeAgent(ctx, m.OwnerID, m.AgentID); err != nil {
		// Do not disclose whether a foreign, revoked or unavailable agent exists.
		return ports.ErrForbidden
	}
	return nil
}

func authorizeAgentLocations(ctx context.Context, access PrivateMonitorAccess, m monitor.Monitor) error {
	if access.Role != identity.RoleAdmin || access.AuthorizeAgent == nil {
		return ports.ErrForbidden
	}
	seen := map[string]struct{}{}
	for _, loc := range m.AgentLocations() {
		if _, ok := seen[loc.AgentID]; ok {
			continue
		}
		seen[loc.AgentID] = struct{}{}
		if err := access.AuthorizeAgent(ctx, m.OwnerID, loc.AgentID); err != nil {
			return ports.ErrForbidden
		}
	}
	if m.AgentID != "" {
		if _, ok := seen[m.AgentID]; !ok {
			if err := access.AuthorizeAgent(ctx, m.OwnerID, m.AgentID); err != nil {
				return ports.ErrForbidden
			}
		}
	}
	return nil
}

// CreateMonitorInput is the application command for registering a monitor.
type CreateMonitorInput struct {
	OwnerID       string
	Name          string
	Execution     string
	AgentID       string
	Alias         string
	URL           string
	Interval      time.Duration
	Timeout       time.Duration
	Probe         probe.Spec
	Locations     []probe.Location
	PrivateAccess PrivateMonitorAccess
}

// CreateMonitor validates input, assigns identity, and persists a monitor.
type CreateMonitor struct {
	repo        ports.MonitorRepository
	clock       ports.Clock
	ids         ports.IDGenerator
	maxPerOwner int
}

// NewCreateMonitor constructs the use case with required ports.
// maxPerOwner <= 0 disables the quota check.
func NewCreateMonitor(repo ports.MonitorRepository, clock ports.Clock, ids ports.IDGenerator, maxPerOwner int) *CreateMonitor {
	return &CreateMonitor{repo: repo, clock: clock, ids: ids, maxPerOwner: maxPerOwner}
}

// Execute creates a monitor with a generated ID and normalized configuration.
func (uc *CreateMonitor) Execute(ctx context.Context, in CreateMonitorInput) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}

	if in.Execution == "" || in.Execution == monitor.ExecutionPublicHTTP {
		pt := in.Probe.Type
		if pt == "" || pt == probe.TypeHTTP {
			if err := netpolicy.ValidateMonitorURL(in.URL); err != nil {
				return monitor.Monitor{}, err
			}
		} else if strings.TrimSpace(in.URL) != "" {
			if err := netpolicy.ValidateMonitorURL(in.URL); err != nil {
				return monitor.Monitor{}, err
			}
		}
	}

	id, err := uc.ids.NewID()
	if err != nil {
		return monitor.Monitor{}, fmt.Errorf("generate monitor id: %w", err)
	}

	in.Probe = in.Probe.WithMonitorBudget(in.Timeout)
	if err := in.Probe.ValidateBudget(in.Timeout); err != nil {
		return monitor.Monitor{}, err
	}

	now := uc.clock.Now().UTC()
	created, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:          id,
		OwnerID:     in.OwnerID,
		Name:        in.Name,
		Execution:   in.Execution,
		AgentID:     in.AgentID,
		Alias:       in.Alias,
		URL:         in.URL,
		Interval:    in.Interval,
		Timeout:     in.Timeout,
		Enabled:     true,
		NextCheckAt: now, // first check due immediately
		CreatedAt:   now,
		UpdatedAt:   now,
		Version:     1,
		Probe:       in.Probe,
		Locations:   in.Locations,
	})
	if err != nil {
		return monitor.Monitor{}, err
	}
	if created.ExecutionMode() == monitor.ExecutionPrivateAgent || len(created.AgentLocations()) > 0 {
		if err := authorizeAgentLocations(ctx, in.PrivateAccess, created); err != nil {
			return monitor.Monitor{}, err
		}
	}

	if uc.maxPerOwner > 0 {
		if q, ok := uc.repo.(ports.MonitorQuotaEnforcer); ok {
			if err := q.CreateUnderQuota(ctx, created, uc.maxPerOwner); err != nil {
				if errors.Is(err, ports.ErrQuotaExceeded) || errors.Is(err, ports.ErrConflict) {
					return monitor.Monitor{}, err
				}
				return monitor.Monitor{}, fmt.Errorf("persist monitor: %w", err)
			}
			return created, nil
		}
		return monitor.Monitor{}, errors.New("configured quota requires atomic repository support")
	}

	if err := uc.repo.Create(ctx, created); err != nil {
		return monitor.Monitor{}, fmt.Errorf("persist monitor: %w", err)
	}

	// Return the validated entity that was written. A follow-up GetByID is not
	// required for success and could fail after the write committed.
	return created, nil
}
