package agents

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// ListInput pages agents for one owner.
type ListInput struct {
	OwnerID string
	Limit   int
	Cursor  string
}

// List returns an owner-scoped agent page.
type List struct {
	repo ports.AgentRepository
}

// NewList constructs the use case.
func NewList(repo ports.AgentRepository) *List {
	return &List{repo: repo}
}

// Execute lists agents without disclosing other owners.
func (uc *List) Execute(ctx context.Context, in ListInput) (ports.AgentListPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.AgentListPage{}, err
	}
	return uc.repo.ListByOwner(ctx, in.OwnerID, in.Limit, in.Cursor)
}
