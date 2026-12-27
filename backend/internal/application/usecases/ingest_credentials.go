package usecases

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
)

// IngestCredentialService issues, rotates and revokes owner ingest credentials.
type IngestCredentialService struct {
	repo  ports.IngestCredentialRepository
	clock ports.Clock
	ids   ports.IDGenerator
}

// NewIngestCredentialService constructs the credential use case.
func NewIngestCredentialService(repo ports.IngestCredentialRepository, clock ports.Clock, ids ports.IDGenerator) *IngestCredentialService {
	return &IngestCredentialService{repo: repo, clock: clock, ids: ids}
}

// CreateIngestCredentialInput names a new owner credential.
type CreateIngestCredentialInput struct {
	OwnerID string
	Name    string
}

// IssuedIngestCredential returns metadata plus the one-time plaintext token.
type IssuedIngestCredential struct {
	Credential ingestcred.Credential
	Token      string
}

// Create stores only the token hash and returns plaintext once.
func (uc *IngestCredentialService) Create(ctx context.Context, in CreateIngestCredentialInput) (IssuedIngestCredential, error) {
	if uc == nil || uc.repo == nil || uc.clock == nil || uc.ids == nil {
		return IssuedIngestCredential{}, fmt.Errorf("ingest credential store not configured")
	}
	token, hash, err := ingestcred.NewToken()
	if err != nil {
		return IssuedIngestCredential{}, err
	}
	id, err := uc.ids.NewID()
	if err != nil {
		return IssuedIngestCredential{}, err
	}
	cred, err := ingestcred.New(ingestcred.NewInput{
		ID: id, OwnerID: strings.TrimSpace(in.OwnerID), Name: in.Name, SecretHash: hash, CreatedAt: uc.clock.Now().UTC(),
	})
	if err != nil {
		return IssuedIngestCredential{}, err
	}
	if err := uc.repo.Put(ctx, cred); err != nil {
		return IssuedIngestCredential{}, err
	}
	return IssuedIngestCredential{Credential: cred, Token: token}, nil
}

// List returns owner credential metadata. Plaintext is never included.
func (uc *IngestCredentialService) List(ctx context.Context, ownerID string) ([]ingestcred.Credential, error) {
	if uc == nil || uc.repo == nil {
		return nil, fmt.Errorf("ingest credential store not configured")
	}
	return uc.repo.List(ctx, strings.TrimSpace(ownerID))
}

// Rotate issues a new token and keeps the previous secret for RotateOverlap.
func (uc *IngestCredentialService) Rotate(ctx context.Context, ownerID, id string) (IssuedIngestCredential, error) {
	cred, err := uc.owned(ctx, ownerID, id)
	if err != nil {
		return IssuedIngestCredential{}, err
	}
	rotated, token, err := cred.Rotate(uc.clock.Now().UTC())
	if err != nil {
		return IssuedIngestCredential{}, err
	}
	if err := uc.repo.Put(ctx, rotated); err != nil {
		if errors.Is(err, ports.ErrConflict) {
			return IssuedIngestCredential{}, ingestcred.ErrDenied
		}
		return IssuedIngestCredential{}, err
	}
	return IssuedIngestCredential{Credential: rotated, Token: token}, nil
}

// Revoke marks the credential unusable immediately.
func (uc *IngestCredentialService) Revoke(ctx context.Context, ownerID, id string) error {
	cred, err := uc.owned(ctx, ownerID, id)
	if err != nil {
		return err
	}
	if err := uc.repo.Put(ctx, cred.Revoke(uc.clock.Now().UTC())); err != nil {
		if errors.Is(err, ports.ErrConflict) {
			return ingestcred.ErrDenied
		}
		return err
	}
	return nil
}

// Authenticate resolves a presented ingest token to its owner credential.
func (uc *IngestCredentialService) Authenticate(ctx context.Context, token string) (ingestcred.Credential, error) {
	if uc == nil || uc.repo == nil || uc.clock == nil {
		return ingestcred.Credential{}, ingestcred.ErrDenied
	}
	located, err := uc.repo.FindByHash(ctx, ingestcred.Hash(strings.TrimSpace(token)))
	if err != nil {
		return ingestcred.Credential{}, ingestcred.ErrDenied
	}
	cred, err := uc.repo.Get(ctx, located.OwnerID, located.ID)
	if err != nil {
		return ingestcred.Credential{}, ingestcred.ErrDenied
	}
	if !cred.Matches(token, uc.clock.Now().UTC()) {
		return ingestcred.Credential{}, ingestcred.ErrDenied
	}
	return cred, nil
}

func (uc *IngestCredentialService) owned(ctx context.Context, ownerID, id string) (ingestcred.Credential, error) {
	if uc == nil || uc.repo == nil || uc.clock == nil {
		return ingestcred.Credential{}, fmt.Errorf("ingest credential store not configured")
	}
	cred, err := uc.repo.Get(ctx, strings.TrimSpace(ownerID), strings.TrimSpace(id))
	if err != nil {
		return ingestcred.Credential{}, err
	}
	return cred, nil
}
