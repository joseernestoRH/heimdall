package agents

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

// CreateGrantInput issues a one-use enrollment token (admin).
type CreateGrantInput struct {
	OwnerID string
	AgentID string
	Role    identity.Role
}

// IssuedGrant is one-shot enrollment material. Never log Token.
type IssuedGrant struct {
	Token     string
	ExpiresAt time.Time
}

// CreateGrant stores a hashed grant and returns the plaintext token once.
type CreateGrant struct {
	agents ports.AgentRepository
	grants ports.EnrollmentRepository
	clock  ports.Clock
}

// NewCreateGrant constructs the use case.
func NewCreateGrant(agents ports.AgentRepository, grants ports.EnrollmentRepository, clock ports.Clock) *CreateGrant {
	return &CreateGrant{agents: agents, grants: grants, clock: clock}
}

// Execute creates a hashed grant bound to the agent.
func (uc *CreateGrant) Execute(ctx context.Context, in CreateGrantInput) (IssuedGrant, error) {
	if err := ctx.Err(); err != nil {
		return IssuedGrant{}, err
	}
	if in.Role != identity.RoleAdmin {
		return IssuedGrant{}, ports.ErrForbidden
	}
	st, err := uc.agents.Get(ctx, agent.Key{Owner: in.OwnerID, ID: in.AgentID})
	if err != nil {
		return IssuedGrant{}, err
	}
	if st.Owner != in.OwnerID || st.Revoked {
		return IssuedGrant{}, ports.ErrNotFound
	}
	token, hash, err := agent.NewGrantToken()
	if err != nil {
		return IssuedGrant{}, err
	}
	now := uc.clock.Now().UTC()
	expires := now.Add(agent.GrantTTL)
	if err := uc.grants.PutGrant(ctx, ports.EnrollmentGrant{
		OwnerID: in.OwnerID, AgentID: in.AgentID, Hash: hash, ExpiresAt: expires,
	}); err != nil {
		return IssuedGrant{}, fmt.Errorf("store grant: %w", err)
	}
	st.GrantHash = hash
	st.GrantUntil = expires
	if err := uc.agents.Update(ctx, st, st.Revision); err != nil {
		return IssuedGrant{}, err
	}
	return IssuedGrant{Token: token, ExpiresAt: expires}, nil
}
