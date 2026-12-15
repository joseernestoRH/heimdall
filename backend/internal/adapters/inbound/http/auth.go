package http

import (
	"errors"
	stdhttp "net/http"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

const (
	ownerHeader  = "X-Heimdall-Owner-Id"
	authzHeader  = "Authorization"
	bearerPrefix = "Bearer "
)

// AuthMode selects how API requests are authenticated.
type AuthMode string

const (
	// AuthModeDev trusts X-Heimdall-Owner-Id on loopback only (pre-T010 stub).
	AuthModeDev AuthMode = "dev"
	// AuthModeOIDC requires a Bearer access token + membership for the owner.
	AuthModeOIDC AuthMode = "oidc"
)

// AuthDeps wires authentication and authorization for protected routes.
type AuthDeps struct {
	Mode        AuthMode
	Verifier    ports.TokenVerifier
	Memberships ports.MembershipStore
	Auditor     ports.Auditor
}

// requireAuth authenticates the caller and binds owner + role into context.
func (a AuthDeps) requireAuth(next stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		switch a.Mode {
		case AuthModeDev:
			owner := strings.TrimSpace(r.Header.Get(ownerHeader))
			if owner == "" {
				writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity header", nil)
				return
			}
			ctx := withOwner(r.Context(), owner)
			ctx = withPrincipal(ctx, identity.Principal{Subject: "dev:" + owner})
			ctx = withRole(ctx, identity.RoleAdmin)
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		case AuthModeOIDC:
			a.handleOIDC(w, r, next)
			return
		default:
			writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "authentication is not configured", nil)
		}
	})
}

func (a AuthDeps) handleOIDC(w stdhttp.ResponseWriter, r *stdhttp.Request, next stdhttp.Handler) {
	if a.Verifier == nil || a.Memberships == nil {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "authentication is not configured", nil)
		return
	}
	raw := strings.TrimSpace(r.Header.Get(authzHeader))
	if !strings.HasPrefix(raw, bearerPrefix) {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing bearer token", nil)
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(raw, bearerPrefix))
	principal, err := a.Verifier.VerifyAccessToken(r.Context(), token)
	if err != nil {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "invalid or expired access token", nil)
		return
	}
	owner := strings.TrimSpace(r.Header.Get(ownerHeader))
	if owner == "" {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner selection header", nil)
		return
	}
	mem, err := a.Memberships.Get(r.Context(), principal.Subject, owner)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			if a.Auditor != nil {
				a.Auditor.Record(r.Context(), ports.AuditEvent{
					Actor: principal.Subject, Action: "authz.deny", Resource: "owner", ResourceID: owner, Result: "forbidden",
				})
			}
			writeError(w, stdhttp.StatusForbidden, codeUnauthorized, "no membership for requested owner", nil)
			return
		}
		writeError(w, stdhttp.StatusInternalServerError, codeInternal, "membership lookup failed", nil)
		return
	}
	ctx := withOwner(r.Context(), owner)
	ctx = withPrincipal(ctx, principal)
	ctx = withRole(ctx, mem.Role)
	next.ServeHTTP(w, r.WithContext(ctx))
}

// requireAction enforces RBAC for a specific action after requireAuth.
func requireAction(action identity.Action, next stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		role, ok := roleFromContext(r.Context())
		if !ok || !role.Allows(action) {
			writeError(w, stdhttp.StatusForbidden, codeUnauthorized, "insufficient permissions", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireOwner is the legacy dev-header gate used by older unit tests.
func requireOwner(next stdhttp.Handler) stdhttp.Handler {
	return AuthDeps{Mode: AuthModeDev}.requireAuth(next)
}
