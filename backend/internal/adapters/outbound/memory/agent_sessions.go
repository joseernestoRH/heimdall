package memory

import (
	"context"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

// AgentSessions is a process-local registry of effective agent streams.
type AgentSessions struct {
	mu       sync.Mutex
	sessions map[string]ports.AgentSession
}

var _ ports.AgentSessionRegistry = (*AgentSessions)(nil)

// NewAgentSessions constructs an empty session registry.
func NewAgentSessions() *AgentSessions {
	return &AgentSessions{sessions: make(map[string]ports.AgentSession)}
}

func (s *AgentSessions) Register(ctx context.Context, sess ports.AgentSession) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[agentMapKey(sess.Key)] = sess
	return nil
}

func (s *AgentSessions) Heartbeat(ctx context.Context, key agent.Key, sessionID string, capacity int, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[agentMapKey(key)]
	if !ok || sess.SessionID != sessionID {
		return ports.ErrConflict
	}
	sess.Capacity = capacity
	sess.LastBeat = now.UTC()
	s.sessions[agentMapKey(key)] = sess
	return nil
}

func (s *AgentSessions) Unregister(ctx context.Context, key agent.Key, sessionID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[agentMapKey(key)]
	if ok && sess.SessionID == sessionID {
		delete(s.sessions, agentMapKey(key))
	}
	return nil
}

func (s *AgentSessions) GetSession(ctx context.Context, key agent.Key) (ports.AgentSession, bool) {
	_ = ctx
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[agentMapKey(key)]
	return sess, ok
}

func (s *AgentSessions) Disconnect(ctx context.Context, key agent.Key) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, agentMapKey(key))
	return nil
}
