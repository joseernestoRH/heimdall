package usecases

import (
	"context"
	"fmt"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// DeleteMonitorInput removes a monitor with optimistic locking.
type DeleteMonitorInput struct {
	OwnerID         string
	MonitorID       string
	ExpectedVersion int
}

// DeleteMonitor deletes a monitor owned by the caller.
type DeleteMonitor struct {
	repo ports.MonitorRepository
}

// NewDeleteMonitor constructs the use case.
func NewDeleteMonitor(repo ports.MonitorRepository) *DeleteMonitor {
	return &DeleteMonitor{repo: repo}
}

// Execute deletes the monitor when ownership and version checks succeed.
func (uc *DeleteMonitor) Execute(ctx context.Context, in DeleteMonitorInput) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if in.ExpectedVersion < 1 {
		return ErrInvalidVersion
	}

	current, err := uc.repo.GetByID(ctx, in.MonitorID)
	if err != nil {
		return err
	}
	if current.OwnerID != in.OwnerID {
		return ports.ErrNotFound
	}
	if current.Version != in.ExpectedVersion {
		return ports.ErrConflict
	}

	if err := uc.repo.Delete(ctx, in.MonitorID, in.ExpectedVersion); err != nil {
		return fmt.Errorf("delete monitor: %w", err)
	}
	return nil
}
