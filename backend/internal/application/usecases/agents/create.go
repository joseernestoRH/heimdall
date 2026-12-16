package agents

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

// CreateInput registers a new agent for an owner.
type CreateInput struct {
	OwnerID string
	Name    string
	Role    identity.Role
}

// Create registers a pending agent (admin only).
type Create struct {
	repo  ports.AgentRepository
	ids   ports.IDGenerator
	clock ports.Clock
}

// NewCreate constructs the use case.
func NewCreate(repo ports.AgentRepository, ids ports.IDGenerator, clock ports.Clock) *Create {
	return &Create{repo: repo, ids: ids, clock: clock}
}

// Execute creates an agent in pending_enrollment state.
func (uc *Create) Execute(ctx context.Context, in CreateInput) (agent.State, error) {
	if err := ctx.Err(); err != nil {
		return agent.State{}, err
	}
	if in.Role != identity.RoleAdmin {
		return agent.State{}, ports.ErrForbidden
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return agent.State{}, agent.ErrInvalid
	}
	id, err := uc.ids.NewID()
	if err != nil {
		return agent.State{}, fmt.Errorf("generate agent id: %w", err)
	}
	st, err := agent.NewState(in.OwnerID, id, name, uc.clock.Now().UTC())
	if err != nil {
		return agent.State{}, err
	}
	if err := uc.repo.Create(ctx, st); err != nil {
		return agent.State{}, err
	}
	return st, nil
}
