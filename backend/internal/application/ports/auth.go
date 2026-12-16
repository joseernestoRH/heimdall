package ports

import (
	"context"
	"errors"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

var (
	// ErrUnauthorized is returned when authentication fails.
	ErrUnauthorized = errors.New("unauthorized")
	// ErrForbidden is returned when the principal lacks permission.
	ErrForbidden = errors.New("forbidden")
)

// TokenVerifier validates a bearer access token and returns the principal.
type TokenVerifier interface {
	VerifyAccessToken(ctx context.Context, raw string) (identity.Principal, error)
}

// MembershipStore resolves owner memberships for a subject.
type MembershipStore interface {
	ListBySubject(ctx context.Context, subject string) ([]identity.Membership, error)
	Get(ctx context.Context, subject, ownerID string) (identity.Membership, error)
}

// AuditEvent is a redacted security audit record (no secrets/tokens/URLs with credentials).
type AuditEvent struct {
	Actor      string
	Action     string
	Resource   string
	ResourceID string
	OwnerID    string
	Result     string
}

// Auditor records security-relevant actions.
type Auditor interface {
	Record(ctx context.Context, ev AuditEvent)
}
