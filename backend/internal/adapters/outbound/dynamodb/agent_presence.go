package dynamodb

import (
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

// PresenceSessions persists heartbeat timestamps onto DynamoDB agent items
// while keeping the live stream registry process-local.
type PresenceSessions struct {
	inner  ports.AgentSessionRegistry
	agents *AgentRepository
}

// NewPresenceSessions wraps a process-local registry with durable lastBeat updates.
func NewPresenceSessions(inner ports.AgentSessionRegistry, agents *AgentRepository) *PresenceSessions {
	return &PresenceSessions{inner: inner, agents: agents}
}

var _ ports.AgentSessionRegistry = (*PresenceSessions)(nil)

func (s *PresenceSessions) Register(ctx context.Context, sess ports.AgentSession) error {
	if err := s.inner.Register(ctx, sess); err != nil {
		return err
	}
	beat := sess.LastBeat
	if beat.IsZero() {
		beat = time.Now().UTC()
	}
	return s.agents.RecordPresence(ctx, sess.Key, sess.Capacity, beat)
}

func (s *PresenceSessions) Heartbeat(ctx context.Context, key agent.Key, sessionID string, capacity int, now time.Time) error {
	if err := s.inner.Heartbeat(ctx, key, sessionID, capacity, now); err != nil {
		return err
	}
	return s.agents.RecordPresence(ctx, key, capacity, now)
}

func (s *PresenceSessions) Unregister(ctx context.Context, key agent.Key, sessionID string) error {
	return s.inner.Unregister(ctx, key, sessionID)
}

func (s *PresenceSessions) GetSession(ctx context.Context, key agent.Key) (ports.AgentSession, bool) {
	return s.inner.GetSession(ctx, key)
}

func (s *PresenceSessions) Disconnect(ctx context.Context, key agent.Key) error {
	return s.inner.Disconnect(ctx, key)
}
