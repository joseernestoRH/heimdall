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
