package memory

import (
	"context"
	"sync"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/secret"
)

// SecretRepository is an in-memory sealed secret store.
type SecretRepository struct {
	mu   sync.Mutex
	byID map[string]secret.Item // ownerID\0id
}

// NewSecretRepository constructs an empty store.
func NewSecretRepository() *SecretRepository {
	return &SecretRepository{byID: map[string]secret.Item{}}
}

func key(owner, id string) string { return owner + "\x00" + id }

// Put upserts a sealed item.
func (r *SecretRepository) Put(ctx context.Context, item secret.Item) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.byID[key(item.OwnerID, item.ID)] = item
	return nil
}

// Get returns one sealed item.
func (r *SecretRepository) Get(ctx context.Context, ownerID, id string) (secret.Item, error) {
	if err := ctx.Err(); err != nil {
		return secret.Item{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	item, ok := r.byID[key(ownerID, id)]
	if !ok {
		return secret.Item{}, ports.ErrNotFound
	}
	return item, nil
}

// List returns owner secrets (metadata + ciphertext for worker open).
func (r *SecretRepository) List(ctx context.Context, ownerID string, limit int) ([]secret.Item, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]secret.Item, 0)
	for _, item := range r.byID {
		if item.OwnerID != ownerID {
			continue
		}
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Delete removes a secret when the version matches.
func (r *SecretRepository) Delete(ctx context.Context, ownerID, id string, expectedVersion int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := key(ownerID, id)
	item, ok := r.byID[k]
	if !ok {
		return ports.ErrNotFound
	}
	if item.Version != expectedVersion {
		return ports.ErrConflict
	}
	delete(r.byID, k)
	return nil
}
