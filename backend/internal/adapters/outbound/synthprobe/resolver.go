package synthprobe

import (
	"context"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// SealedHeaderResolver opens sealed secrets for Authorization headers.
type SealedHeaderResolver struct {
	Repo ports.SecretRepository
	Seal ports.SecretSeal
}

// ResolveHeader returns the plaintext header value for owner+secretID.
func (r *SealedHeaderResolver) ResolveHeader(ctx context.Context, ownerID, secretID string) (string, error) {
	if r == nil || r.Repo == nil || r.Seal == nil {
		return "", ports.ErrNotFound
	}
	ownerID = strings.TrimSpace(ownerID)
	secretID = strings.TrimSpace(secretID)
	if ownerID == "" || secretID == "" {
		return "", ports.ErrNotFound
	}
	item, err := r.Repo.Get(ctx, ownerID, secretID)
	if err != nil {
		return "", err
	}
	plain, err := r.Seal.Open(item.Ciphertext)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
