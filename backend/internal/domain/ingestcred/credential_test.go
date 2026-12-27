package ingestcred

import (
	"testing"
	"time"
)

func TestHashAndMatchActiveSecret(t *testing.T) {
	token, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || hash == "" || hash == token {
		t.Fatalf("token=%q hash=%q", token, hash)
	}
	if Hash(token) != hash {
		t.Fatal("hash mismatch")
	}
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cred, err := New(NewInput{ID: "c1", OwnerID: "owner-a", Name: "java", SecretHash: hash, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	if !cred.Matches(token, now) {
		t.Fatal("active credential must match")
	}
	if cred.Matches("other", now) {
		t.Fatal("foreign token must not match")
	}
}

func TestRevokedCredentialFailsClosed(t *testing.T) {
	token, hash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cred, err := New(NewInput{ID: "c1", OwnerID: "owner-a", Name: "java", SecretHash: hash, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	cred = cred.Revoke(now.Add(time.Minute))
	if cred.Matches(token, now.Add(2*time.Minute)) {
		t.Fatal("revoked credential must fail closed")
	}
}

func TestRotateKeepsPreviousSecretDuringOverlap(t *testing.T) {
	oldToken, oldHash, err := NewToken()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cred, err := New(NewInput{ID: "c1", OwnerID: "owner-a", Name: "java", SecretHash: oldHash, CreatedAt: now})
	if err != nil {
		t.Fatal(err)
	}
	rotated, newToken, err := cred.Rotate(now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if newToken == "" || newToken == oldToken {
		t.Fatal("rotate must issue a new token")
	}
	if !rotated.Matches(newToken, now.Add(2*time.Minute)) {
		t.Fatal("new token must match")
	}
	if !rotated.Matches(oldToken, now.Add(2*time.Minute)) {
		t.Fatal("previous token must match during overlap")
	}
	if rotated.Matches(oldToken, now.Add(time.Minute+RotateOverlap+time.Second)) {
		t.Fatal("previous token must expire after overlap")
	}
}

func TestNewRejectsEmptyOwner(t *testing.T) {
	_, err := New(NewInput{ID: "c1", Name: "java", SecretHash: "abc", CreatedAt: time.Now().UTC()})
	if err == nil {
		t.Fatal("expected invalid owner")
	}
}
