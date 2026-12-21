package memory

import (
	"context"
	"strings"
	"sync"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

// MembershipStore is an in-memory subject→owner role map for local/tests.
type MembershipStore struct {
	mu    sync.RWMutex
	bySub map[string]map[string]identity.Role // subject -> owner -> role
}

var _ ports.MembershipStore = (*MembershipStore)(nil)

// NewMembershipStore constructs an empty store.
func NewMembershipStore() *MembershipStore {
	return &MembershipStore{bySub: make(map[string]map[string]identity.Role)}
}

// Grant upserts a membership.
func (s *MembershipStore) Grant(subject, ownerID string, role identity.Role) {
	s.mu.Lock()
	defer s.mu.Unlock()
	subject = strings.TrimSpace(subject)
	ownerID = strings.TrimSpace(ownerID)
	if s.bySub[subject] == nil {
		s.bySub[subject] = make(map[string]identity.Role)
	}
	s.bySub[subject][ownerID] = role
}

func (s *MembershipStore) ListBySubject(ctx context.Context, subject string) ([]identity.Membership, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	owners := s.bySub[strings.TrimSpace(subject)]
	out := make([]identity.Membership, 0, len(owners))
	for o, r := range owners {
		out = append(out, identity.Membership{Subject: subject, OwnerID: o, Role: r})
	}
	return out, nil
}

func (s *MembershipStore) Get(ctx context.Context, subject, ownerID string) (identity.Membership, error) {
	if err := ctx.Err(); err != nil {
		return identity.Membership{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	role, ok := s.bySub[strings.TrimSpace(subject)][strings.TrimSpace(ownerID)]
	if !ok {
		return identity.Membership{}, ports.ErrNotFound
	}
	return identity.Membership{Subject: subject, OwnerID: ownerID, Role: role}, nil
}
