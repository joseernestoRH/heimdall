package usecases

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// CreateMonitorInput is the application command for registering a monitor.
type CreateMonitorInput struct {
	OwnerID  string
	Name     string
	URL      string
	Interval time.Duration
	Timeout  time.Duration
}

// CreateMonitor validates input, assigns identity, and persists a monitor.
type CreateMonitor struct {
	repo  ports.MonitorRepository
	clock ports.Clock
	ids   ports.IDGenerator
}

// NewCreateMonitor constructs the use case with required ports.
func NewCreateMonitor(repo ports.MonitorRepository, clock ports.Clock, ids ports.IDGenerator) *CreateMonitor {
	return &CreateMonitor{repo: repo, clock: clock, ids: ids}
}

// Execute creates a monitor with a generated ID and normalized configuration.
func (uc *CreateMonitor) Execute(ctx context.Context, in CreateMonitorInput) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}

	if err := netpolicy.ValidateMonitorURL(in.URL); err != nil {
		return monitor.Monitor{}, err
	}

	id, err := uc.ids.NewID()
	if err != nil {
		return monitor.Monitor{}, fmt.Errorf("generate monitor id: %w", err)
	}

	now := uc.clock.Now().UTC()
	created, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID:          id,
		OwnerID:     in.OwnerID,
		Name:        in.Name,
		URL:         in.URL,
		Interval:    in.Interval,
		Timeout:     in.Timeout,
		Enabled:     true,
		NextCheckAt: now, // first check due immediately
		CreatedAt:   now,
		UpdatedAt:   now,
		Version:     1,
	})
	if err != nil {
		return monitor.Monitor{}, err
	}

	if err := uc.repo.Create(ctx, created); err != nil {
		return monitor.Monitor{}, fmt.Errorf("persist monitor: %w", err)
	}

	// Return the validated entity that was written. A follow-up GetByID is not
	// required for success and could fail after the write committed.
	return created, nil
}
