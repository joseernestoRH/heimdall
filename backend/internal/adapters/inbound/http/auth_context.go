package http

import (
	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

type contextKey string

const (
	ownerContextKey     contextKey = "ownerID"
	principalContextKey contextKey = "principal"
	roleContextKey      contextKey = "role"
)

func withOwner(ctx context.Context, ownerID string) context.Context {
	return context.WithValue(ctx, ownerContextKey, ownerID)
}

func ownerFromContext(ctx context.Context) (string, bool) {
	owner, ok := ctx.Value(ownerContextKey).(string)
	if !ok || owner == "" {
		return "", false
	}
	return owner, true
}

func withPrincipal(ctx context.Context, p identity.Principal) context.Context {
	return context.WithValue(ctx, principalContextKey, p)
}

func principalFromContext(ctx context.Context) (identity.Principal, bool) {
	p, ok := ctx.Value(principalContextKey).(identity.Principal)
	return p, ok && p.Subject != ""
}

func withRole(ctx context.Context, role identity.Role) context.Context {
	return context.WithValue(ctx, roleContextKey, role)
}

func roleFromContext(ctx context.Context) (identity.Role, bool) {
	r, ok := ctx.Value(roleContextKey).(identity.Role)
	return r, ok && r != ""
}
