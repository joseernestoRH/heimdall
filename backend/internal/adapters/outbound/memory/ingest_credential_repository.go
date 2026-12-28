package memory

import (
	"context"
	"sync"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
)

// IngestCredentialRepository is an in-memory credential store.
type IngestCredentialRepository struct {
	mu     sync.Mutex
	byID   map[string]ingestcred.Credential
	byHash map[string]string
}

// NewIngestCredentialRepository constructs an empty store.
func NewIngestCredentialRepository() *IngestCredentialRepository {
	return &IngestCredentialRepository{
		byID:   map[string]ingestcred.Credential{},
		byHash: map[string]string{},
	}
}

func credKey(owner, id string) string { return owner + "\x00" + id }

func (r *IngestCredentialRepository) index(cred ingestcred.Credential) {
	r.byHash[cred.SecretHash] = credKey(cred.OwnerID, cred.ID)
	if cred.PreviousSecretHash != "" {
		r.byHash[cred.PreviousSecretHash] = credKey(cred.OwnerID, cred.ID)
	}
}

// Put upserts a credential.
func (r *IngestCredentialRepository) Put(ctx context.Context, cred ingestcred.Credential) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := credKey(cred.OwnerID, cred.ID)
	prev, exists := r.byID[key]
	switch {
	case !cred.RevokedAt.IsZero():
		if !exists {
			return ports.ErrConflict
		}
	case cred.PreviousSecretHash != "" || !cred.RotatedAt.IsZero():
		if !exists || !prev.RevokedAt.IsZero() || prev.SecretHash != cred.PreviousSecretHash {
			return ports.ErrConflict
		}
	default:
		if exists {
			return ports.ErrConflict
		}
	}
	if exists {
		delete(r.byHash, prev.SecretHash)
		if prev.PreviousSecretHash != "" {
			delete(r.byHash, prev.PreviousSecretHash)
		}
	}
	r.byID[key] = cred
	r.index(cred)
	return nil
}

// Get returns one owner credential.
func (r *IngestCredentialRepository) Get(ctx context.Context, ownerID, id string) (ingestcred.Credential, error) {
	if err := ctx.Err(); err != nil {
		return ingestcred.Credential{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cred, ok := r.byID[credKey(ownerID, id)]
	if !ok {
		return ingestcred.Credential{}, ports.ErrNotFound
	}
	return cred, nil
}

// FindByHash looks up a credential by current or overlapping previous hash.
func (r *IngestCredentialRepository) FindByHash(ctx context.Context, secretHash string) (ingestcred.Credential, error) {
	if err := ctx.Err(); err != nil {
		return ingestcred.Credential{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key, ok := r.byHash[secretHash]
	if !ok {
		return ingestcred.Credential{}, ports.ErrNotFound
	}
	cred, ok := r.byID[key]
	if !ok {
		return ingestcred.Credential{}, ports.ErrNotFound
	}
	return cred, nil
}

// List returns credentials for one owner.
func (r *IngestCredentialRepository) List(ctx context.Context, ownerID string) ([]ingestcred.Credential, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ingestcred.Credential, 0)
	for _, cred := range r.byID {
		if cred.OwnerID == ownerID {
			out = append(out, cred)
		}
	}
	return out, nil
}
