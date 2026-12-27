package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
)

type credIDs struct{ n int }

func (s *credIDs) NewID() (string, error) {
	s.n++
	return fmt.Sprintf("cred-%d", s.n), nil
}

func TestIngestCredentialCreateShowsPlaintextOnce(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	svc := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	created, err := svc.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if created.Token == "" || created.Credential.SecretHash == created.Token {
		t.Fatalf("create must return a one-time token, got %#v", created)
	}
	listed, err := svc.List(context.Background(), "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].SecretHash == "" {
		t.Fatalf("list=%#v", listed)
	}
}

func TestIngestCredentialRevokeFailsClosed(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	repo := memory.NewIngestCredentialRepository()
	svc := usecases.NewIngestCredentialService(repo, clk, &credIDs{})
	created, err := svc.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(context.Background(), created.Token); err != nil {
		t.Fatal(err)
	}
	if err := svc.Revoke(context.Background(), "owner-a", created.Credential.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(context.Background(), created.Token); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("revoked authenticate err=%v", err)
	}
}

func TestIngestCredentialRotateKeepsPreviousSecretForFiveMinutes(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	svc := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	created, err := svc.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := svc.Rotate(context.Background(), "owner-a", created.Credential.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rotated.Token == "" || rotated.Token == created.Token {
		t.Fatal("rotate must issue a new token")
	}
	if _, err := svc.Authenticate(context.Background(), created.Token); err != nil {
		t.Fatalf("previous token should work during overlap: %v", err)
	}
	clk.Advance(ingestcred.RotateOverlap)
	if _, err := svc.Authenticate(context.Background(), created.Token); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("previous token after overlap err=%v", err)
	}
	if _, err := svc.Authenticate(context.Background(), rotated.Token); err != nil {
		t.Fatal(err)
	}
}

type staleHashIndexRepo struct {
	inner ports.IngestCredentialRepository
	stale ingestcred.Credential
}

func (r *staleHashIndexRepo) Put(ctx context.Context, cred ingestcred.Credential) error {
	return r.inner.Put(ctx, cred)
}

func (r *staleHashIndexRepo) Get(ctx context.Context, ownerID, id string) (ingestcred.Credential, error) {
	return r.inner.Get(ctx, ownerID, id)
}

func (r *staleHashIndexRepo) FindByHash(ctx context.Context, secretHash string) (ingestcred.Credential, error) {
	if secretHash == r.stale.SecretHash || secretHash == r.stale.PreviousSecretHash {
		return r.stale, nil
	}
	return r.inner.FindByHash(ctx, secretHash)
}

func (r *staleHashIndexRepo) List(ctx context.Context, ownerID string) ([]ingestcred.Credential, error) {
	return r.inner.List(ctx, ownerID)
}

func TestAuthenticateRejectsStaleHashIndexAfterRevoke(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	inner := memory.NewIngestCredentialRepository()
	svc := usecases.NewIngestCredentialService(inner, clk, &credIDs{})
	created, err := svc.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Revoke(context.Background(), "owner-a", created.Credential.ID); err != nil {
		t.Fatal(err)
	}
	stale := created.Credential
	stale.RevokedAt = time.Time{}
	svc = usecases.NewIngestCredentialService(&staleHashIndexRepo{inner: inner, stale: stale}, clk, &credIDs{})
	if _, err := svc.Authenticate(context.Background(), created.Token); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("stale index authenticate err=%v", err)
	}
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(svc, store)
	rec := ports.Record{Signal: "span", ServiceName: "checkout", TraceID: "t1", SpanID: "s1", Timestamp: clk.Now()}
	if err := ingest.Ingest(context.Background(), created.Token, "", []ports.Record{rec}); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("stale index ingest err=%v", err)
	}
	if _, err := store.GetTrace(context.Background(), "owner-a", "t1", 10); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("stale index ingest stored data: %v", err)
	}
}

type revokeBeforeRotatePutRepo struct {
	inner ports.IngestCredentialRepository
	now   time.Time
}

func (r *revokeBeforeRotatePutRepo) Put(ctx context.Context, cred ingestcred.Credential) error {
	if cred.PreviousSecretHash != "" && cred.RevokedAt.IsZero() {
		current, err := r.inner.Get(ctx, cred.OwnerID, cred.ID)
		if err != nil {
			return err
		}
		if current.RevokedAt.IsZero() {
			if err := r.inner.Put(ctx, current.Revoke(r.now)); err != nil {
				return err
			}
		}
	}
	return r.inner.Put(ctx, cred)
}

func (r *revokeBeforeRotatePutRepo) Get(ctx context.Context, ownerID, id string) (ingestcred.Credential, error) {
	return r.inner.Get(ctx, ownerID, id)
}

func (r *revokeBeforeRotatePutRepo) FindByHash(ctx context.Context, secretHash string) (ingestcred.Credential, error) {
	return r.inner.FindByHash(ctx, secretHash)
}

func (r *revokeBeforeRotatePutRepo) List(ctx context.Context, ownerID string) ([]ingestcred.Credential, error) {
	return r.inner.List(ctx, ownerID)
}

func TestServiceRotateCannotResurrectInterleavedRevoke(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	inner := memory.NewIngestCredentialRepository()
	createSvc := usecases.NewIngestCredentialService(inner, clk, &credIDs{})
	created, err := createSvc.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	svc := usecases.NewIngestCredentialService(&revokeBeforeRotatePutRepo{inner: inner, now: clk.Now()}, clk, &credIDs{})
	if _, err := svc.Rotate(context.Background(), "owner-a", created.Credential.ID); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("interleaved rotate err=%v", err)
	}
	got, err := inner.Get(context.Background(), "owner-a", created.Credential.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RevokedAt.IsZero() {
		t.Fatal("interleaved rotate resurrected a revoked credential")
	}
	if _, err := createSvc.Authenticate(context.Background(), created.Token); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("revoked authenticate err=%v", err)
	}
}

func TestRotateCannotResurrectConcurrentRevoke(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	repo := memory.NewIngestCredentialRepository()
	svc := usecases.NewIngestCredentialService(repo, clk, &credIDs{})
	created, err := svc.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	rotated, _, err := created.Credential.Rotate(clk.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Revoke(context.Background(), "owner-a", created.Credential.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(context.Background(), rotated); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("stale rotate put err=%v", err)
	}
	got, err := repo.Get(context.Background(), "owner-a", created.Credential.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.RevokedAt.IsZero() {
		t.Fatal("revoked credential was resurrected")
	}
	if _, err := svc.Authenticate(context.Background(), created.Token); !errors.Is(err, ingestcred.ErrDenied) {
		t.Fatalf("revoked authenticate err=%v", err)
	}
}

func TestIngestCredentialCrossOwnerIsNotFound(t *testing.T) {
	clk := &mutableClock{now: time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)}
	svc := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clk, &credIDs{})
	created, err := svc.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Revoke(context.Background(), "owner-b", created.Credential.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-owner revoke err=%v", err)
	}
	if _, err := svc.Rotate(context.Background(), "owner-b", created.Credential.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-owner rotate err=%v", err)
	}
}
