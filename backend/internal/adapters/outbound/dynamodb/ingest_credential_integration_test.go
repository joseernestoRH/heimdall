package dynamodb_test

import (
	"context"
	"errors"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
)

func TestIngestCredentialRepositoryIntegration(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	table := "heimdall-ingest-credentials-it"
	if err := ddbadapter.EnsureIngestCredentialsTable(ctx, client, table); err != nil {
		t.Fatal(err)
	}
	repo := ddbadapter.NewIngestCredentialRepository(client, table)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	token, hash, err := ingestcred.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	cred, err := ingestcred.New(ingestcred.NewInput{ID: "c1", OwnerID: "owner-a", Name: "java", SecretHash: hash, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, cred); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, "owner-a", "c1")
	if err != nil || got.SecretHash != hash {
		t.Fatalf("get=%#v err=%v", got, err)
	}
	if _, err := repo.Get(ctx, "owner-b", "c1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-owner get err=%v", err)
	}
	found, err := repo.FindByHash(ctx, hash)
	if err != nil || found.ID != "c1" || !found.Matches(token, now) {
		t.Fatalf("find=%#v err=%v", found, err)
	}
	rotated, next, err := cred.Rotate(now)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, rotated); err != nil {
		t.Fatal(err)
	}
	prev, err := repo.FindByHash(ctx, hash)
	if err != nil || !prev.Matches(token, now) {
		t.Fatalf("previous hash lookup=%#v err=%v", prev, err)
	}
	if _, err := repo.FindByHash(ctx, ingestcred.Hash(next)); err != nil {
		t.Fatal(err)
	}
	listed, err := repo.List(ctx, "owner-a")
	if err != nil || len(listed) != 1 {
		t.Fatalf("list=%#v err=%v", listed, err)
	}

	revoked := rotated.Revoke(now.Add(time.Minute))
	if err := repo.Put(ctx, revoked); err != nil {
		t.Fatal(err)
	}
	found, err = repo.FindByHash(ctx, ingestcred.Hash(next))
	if err != nil || found.RevokedAt.IsZero() || found.Matches(next, now.Add(time.Minute)) {
		t.Fatalf("revoked find=%#v err=%v", found, err)
	}

	liveToken, liveHash, err := ingestcred.NewToken()
	if err != nil {
		t.Fatal(err)
	}
	live, err := ingestcred.New(ingestcred.NewInput{ID: "c2", OwnerID: "owner-a", Name: "sdk", SecretHash: liveHash, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, live); err != nil {
		t.Fatal(err)
	}
	raced, _, err := live.Rotate(now)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, live.Revoke(now.Add(time.Second))); err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, raced); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("stale rotate after revoke err=%v", err)
	}
	got, err = repo.Get(ctx, "owner-a", "c2")
	if err != nil || got.RevokedAt.IsZero() {
		t.Fatalf("revoked credential resurrected: %#v err=%v", got, err)
	}
	found, err = repo.FindByHash(ctx, liveHash)
	if err == nil && found.Matches(liveToken, now.Add(time.Second)) {
		t.Fatal("revoked secret still authenticated")
	}
}
