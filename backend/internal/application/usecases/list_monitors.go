package usecases

import (
	"context"
	"fmt"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// ListMonitorsInput requests an owner-scoped page of monitors.
type ListMonitorsInput struct {
	OwnerID string
	Limit   int
	Cursor  string
}

// ListMonitors lists monitors for a single owner.
type ListMonitors struct {
	repo ports.MonitorRepository
}

// NewListMonitors constructs the use case.
func NewListMonitors(repo ports.MonitorRepository) *ListMonitors {
	return &ListMonitors{repo: repo}
}

// Execute returns one page of the caller's monitors.
func (uc *ListMonitors) Execute(ctx context.Context, in ListMonitorsInput) (ports.MonitorListPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.MonitorListPage{}, err
	}
	ownerID := strings.TrimSpace(in.OwnerID)
	if ownerID == "" {
		return ports.MonitorListPage{}, fmt.Errorf("ownerID must not be empty")
	}
	return uc.repo.ListByOwner(ctx, ownerID, in.Limit, in.Cursor)
}
