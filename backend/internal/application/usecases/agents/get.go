package agents

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

// GetInput fetches one agent owned by the caller.
type GetInput struct {
	OwnerID string
	AgentID string
}

// Get returns an owned agent or ErrNotFound.
type Get struct {
	repo ports.AgentRepository
}

// NewGet constructs the use case.
func NewGet(repo ports.AgentRepository) *Get {
	return &Get{repo: repo}
}

// Execute loads the agent when it belongs to OwnerID.
func (uc *Get) Execute(ctx context.Context, in GetInput) (agent.State, error) {
	if err := ctx.Err(); err != nil {
		return agent.State{}, err
	}
	st, err := uc.repo.Get(ctx, agent.Key{Owner: in.OwnerID, ID: in.AgentID})
	if err != nil {
		return agent.State{}, err
	}
	if st.Owner != in.OwnerID {
		return agent.State{}, ports.ErrNotFound
	}
	return st, nil
}
