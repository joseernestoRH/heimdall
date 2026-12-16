package agents

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

// AuthorizeBinding verifies a same-owner, non-revoked agent for private monitors.
// Failures always map to a generic denial so callers do not disclose existence.
func AuthorizeBinding(ctx context.Context, repo ports.AgentRepository, ownerID, agentID string) error {
	if repo == nil {
		return ports.ErrForbidden
	}
	st, err := repo.Get(ctx, agent.Key{Owner: ownerID, ID: agentID})
	if err != nil || st.Revoked {
		return ports.ErrForbidden
	}
	return nil
}
