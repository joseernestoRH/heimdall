// Package ingestcred models revocable owner-scoped telemetry ingest credentials.
package ingestcred

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	tokenBytes    = 32
	maxNameLen    = 120
	RotateOverlap = 5 * time.Minute
	ScopeMetrics  = "metrics"
	ScopeTraces   = "traces"
	ScopeLogs     = "logs"
)

var (
	ErrInvalid = errors.New("invalid ingest credential")
	ErrDenied  = errors.New("ingest credential denied")
)

// Credential is durable metadata. Plaintext is never stored.
type Credential struct {
	ID                 string
	OwnerID            string
	Name               string
	SecretHash         string
	PreviousSecretHash string
	PreviousUntil      time.Time
	CreatedAt          time.Time
	RotatedAt          time.Time
	RevokedAt          time.Time
	Scopes             []string
}

// NewInput constructs a credential from an already hashed secret.
type NewInput struct {
	ID         string
	OwnerID    string
	Name       string
	SecretHash string
	CreatedAt  time.Time
	Scopes     []string
}

// Hash returns the durable SHA-256 hex of a token.
func Hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewToken returns a high-entropy token and its hash.
func NewToken() (token, hash string, err error) {
	var raw [tokenBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", "", fmt.Errorf("generate ingest token: %w", err)
	}
	token = hex.EncodeToString(raw[:])
	return token, Hash(token), nil
}

// New validates metadata for a newly issued credential.
func New(in NewInput) (Credential, error) {
	id := strings.TrimSpace(in.ID)
	owner := strings.TrimSpace(in.OwnerID)
	name := strings.TrimSpace(in.Name)
	hash := strings.TrimSpace(in.SecretHash)
	if id == "" || owner == "" || hash == "" || in.CreatedAt.IsZero() {
		return Credential{}, ErrInvalid
	}
	if n := utf8.RuneCountInString(name); n < 1 || n > maxNameLen {
		return Credential{}, ErrInvalid
	}
	scopes := in.Scopes
	if len(scopes) == 0 {
		scopes = []string{ScopeMetrics, ScopeTraces, ScopeLogs}
	}
	return Credential{
		ID: id, OwnerID: owner, Name: name, SecretHash: hash,
		CreatedAt: in.CreatedAt.UTC(), Scopes: append([]string(nil), scopes...),
	}, nil
}

// Revoke marks the credential unusable immediately.
func (c Credential) Revoke(now time.Time) Credential {
	c.RevokedAt = now.UTC()
	c.PreviousSecretHash = ""
	c.PreviousUntil = time.Time{}
	return c
}

// Rotate issues a new token and keeps the previous hash for RotateOverlap.
func (c Credential) Rotate(now time.Time) (Credential, string, error) {
	if !c.RevokedAt.IsZero() {
		return Credential{}, "", ErrDenied
	}
	token, hash, err := NewToken()
	if err != nil {
		return Credential{}, "", err
	}
	c.PreviousSecretHash = c.SecretHash
	c.PreviousUntil = now.UTC().Add(RotateOverlap)
	c.SecretHash = hash
	c.RotatedAt = now.UTC()
	return c, token, nil
}

// Matches reports whether token is currently valid for this credential.
func (c Credential) Matches(token string, now time.Time) bool {
	if !c.RevokedAt.IsZero() || strings.TrimSpace(token) == "" {
		return false
	}
	sum := Hash(token)
	if sum == c.SecretHash {
		return true
	}
	return c.PreviousSecretHash != "" && now.Before(c.PreviousUntil) && sum == c.PreviousSecretHash
}
