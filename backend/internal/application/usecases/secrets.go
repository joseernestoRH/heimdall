package usecases

import (
	"context"
	"fmt"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/secret"
)

// SecretService is the owner-scoped sealed secret lifecycle.
type SecretService struct {
	repo  ports.SecretRepository
	seal  ports.SecretSeal
	clock ports.Clock
	ids   ports.IDGenerator
}

// NewSecretService constructs the use case. Nil seal fails closed.
func NewSecretService(repo ports.SecretRepository, seal ports.SecretSeal, clock ports.Clock, ids ports.IDGenerator) *SecretService {
	return &SecretService{repo: repo, seal: seal, clock: clock, ids: ids}
}

// CreateSecretInput is plaintext that is sealed immediately.
type CreateSecretInput struct {
	OwnerID string
	Name    string
	Value   string
}

// Create seals and stores a secret; the response never includes plaintext.
func (uc *SecretService) Create(ctx context.Context, in CreateSecretInput) (secret.PublicView, error) {
	if uc == nil || uc.repo == nil || uc.seal == nil {
		return secret.PublicView{}, fmt.Errorf("secret seal not configured")
	}
	plain := []byte(in.Value)
	if len(plain) == 0 || len(plain) > 4096 {
		return secret.PublicView{}, secret.ErrInvalid
	}
	ct, err := uc.seal.Seal(plain)
	if err != nil {
		return secret.PublicView{}, err
	}
	id, err := uc.ids.NewID()
	if err != nil {
		return secret.PublicView{}, err
	}
	now := uc.clock.Now().UTC()
	item, err := secret.New(secret.NewInput{
		ID: id, OwnerID: strings.TrimSpace(in.OwnerID), Name: in.Name, Ciphertext: ct,
		CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		return secret.PublicView{}, err
	}
	if err := uc.repo.Put(ctx, item); err != nil {
		return secret.PublicView{}, err
	}
	return item.View(), nil
}

// List returns owner secret metadata only.
func (uc *SecretService) List(ctx context.Context, ownerID string) ([]secret.PublicView, error) {
	if uc == nil || uc.repo == nil {
		return nil, fmt.Errorf("secret store not configured")
	}
	items, err := uc.repo.List(ctx, ownerID, 100)
	if err != nil {
		return nil, err
	}
	out := make([]secret.PublicView, 0, len(items))
	for _, it := range items {
		out = append(out, it.View())
	}
	return out, nil
}

// Delete removes a secret when the version matches.
func (uc *SecretService) Delete(ctx context.Context, ownerID, id string, version int) error {
	if uc == nil || uc.repo == nil {
		return fmt.Errorf("secret store not configured")
	}
	return uc.repo.Delete(ctx, ownerID, id, version)
}
