package usecases

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// GetMonitorInput identifies a monitor for an authenticated owner.
type GetMonitorInput struct {
	OwnerID   string
	MonitorID string
}

// GetMonitor loads a monitor and enforces owner isolation.
type GetMonitor struct {
	repo ports.MonitorRepository
}

// NewGetMonitor constructs the use case.
func NewGetMonitor(repo ports.MonitorRepository) *GetMonitor {
	return &GetMonitor{repo: repo}
}

// Execute returns the monitor when it belongs to OwnerID.
func (uc *GetMonitor) Execute(ctx context.Context, in GetMonitorInput) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}

	m, err := uc.repo.GetByID(ctx, in.MonitorID)
	if err != nil {
		return monitor.Monitor{}, err
	}
	if m.OwnerID != in.OwnerID {
		// Identical to unknown ID to avoid cross-owner existence leaks.
		return monitor.Monitor{}, ports.ErrNotFound
	}
	return m, nil
}
