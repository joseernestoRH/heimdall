package ports

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/secret"
)

// SecretRepository stores sealed secret items. Plaintext never leaves Seal/Open.
type SecretRepository interface {
	Put(ctx context.Context, item secret.Item) error
	Get(ctx context.Context, ownerID, id string) (secret.Item, error)
	List(ctx context.Context, ownerID string, limit int) ([]secret.Item, error)
	Delete(ctx context.Context, ownerID, id string, expectedVersion int) error
}

// SecretSeal encrypts plaintext for durable storage.
type SecretSeal interface {
	Seal(plaintext []byte) (ciphertext []byte, err error)
	Open(ciphertext []byte) (plaintext []byte, err error)
}
