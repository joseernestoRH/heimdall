package agents

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

// RevokeInput disables an agent identity (admin).
type RevokeInput struct {
	OwnerID string
	AgentID string
	Role    identity.Role
}

// Revoke marks an agent revoked and drops any live session.
type Revoke struct {
	agents   ports.AgentRepository
	sessions ports.AgentSessionRegistry
}

// NewRevoke constructs the use case.
func NewRevoke(agents ports.AgentRepository, sessions ports.AgentSessionRegistry) *Revoke {
	return &Revoke{agents: agents, sessions: sessions}
}

// Execute revokes the agent and disconnects its session.
func (uc *Revoke) Execute(ctx context.Context, in RevokeInput) (agent.State, error) {
	if err := ctx.Err(); err != nil {
		return agent.State{}, err
	}
	if in.Role != identity.RoleAdmin {
		return agent.State{}, ports.ErrForbidden
	}
	st, err := uc.agents.Get(ctx, agent.Key{Owner: in.OwnerID, ID: in.AgentID})
	if err != nil {
		return agent.State{}, err
	}
	if st.Owner != in.OwnerID {
		return agent.State{}, ports.ErrNotFound
	}
	st.Revoke()
	if err := uc.agents.Update(ctx, st, st.Revision); err != nil {
		return agent.State{}, err
	}
	if uc.sessions != nil {
		_ = uc.sessions.Disconnect(ctx, st.Key)
	}
	return st, nil
}
