package config

import (
	"fmt"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

const (
	envOIDCIssuer   = "HEIMDALL_OIDC_ISSUER"
	envOIDCAudience = "HEIMDALL_OIDC_AUDIENCE"
	envOIDCJWKSURL  = "HEIMDALL_OIDC_JWKS_URL"
	envAuthMode     = "HEIMDALL_AUTH_MODE"
	// Memberships are local/demo grants: subject:ownerId:role, comma-separated.
	// Not a production directory; AWS uses a durable membership store (ADR-0006).
	envMemberships = "HEIMDALL_MEMBERSHIPS"

	AuthModeNone = "none"
	AuthModeDev  = "dev"
	AuthModeOIDC = "oidc"
)

// MembershipGrant is one subject→owner role binding loaded from env.
type MembershipGrant struct {
	Subject string
	OwnerID string
	Role    identity.Role
}

// OIDCConfigured reports whether issuer/audience/JWKS are all set.
func (c Config) OIDCConfigured() bool {
	return c.OIDCIssuer != "" && c.OIDCAudience != "" && c.OIDCJWKSURL != ""
}

// ValidateAuthMode enforces auth/OIDC consistency and hosted fail-closed rules.
func (c Config) ValidateAuthMode() error {
	switch c.AuthMode {
	case AuthModeNone, AuthModeDev, AuthModeOIDC:
	default:
		return fmt.Errorf("invalid %s: %q (want %s, %s or %s)", envAuthMode, c.AuthMode, AuthModeNone, AuthModeDev, AuthModeOIDC)
	}
	if c.Hosted {
		if c.DevOwnerAuth {
			return fmt.Errorf("%s=true forbids %s=true", envHosted, envDevOwnerAuth)
		}
		if c.AuthMode != AuthModeOIDC {
			return fmt.Errorf("%s=true requires %s=%s", envHosted, envAuthMode, AuthModeOIDC)
		}
	}
	if c.AuthMode == AuthModeOIDC {
		if !c.OIDCConfigured() {
			return fmt.Errorf("%s=%s requires %s, %s and %s", envAuthMode, AuthModeOIDC, envOIDCIssuer, envOIDCAudience, envOIDCJWKSURL)
		}
		if c.DevOwnerAuth {
			return fmt.Errorf("%s=%s forbids %s=true", envAuthMode, AuthModeOIDC, envDevOwnerAuth)
		}
		switch c.MembershipStore {
		case MembershipStoreMemory, MembershipStoreDynamoDB, "":
		default:
			return fmt.Errorf("invalid %s: %q", envMembershipStore, c.MembershipStore)
		}
		if c.MembershipStore == MembershipStoreDynamoDB && strings.TrimSpace(c.DynamoDBMembershipsTable) == "" {
			return fmt.Errorf("%s=%s requires %s", envMembershipStore, MembershipStoreDynamoDB, envDynamoDBMembershipsTable)
		}
		if c.Hosted && c.MembershipStore != MembershipStoreDynamoDB {
			return fmt.Errorf("%s=true requires %s=%s", envHosted, envMembershipStore, MembershipStoreDynamoDB)
		}
	}
	if c.AuthMode == AuthModeDev && !c.DevOwnerAuth {
		return fmt.Errorf("%s=%s requires %s=true", envAuthMode, AuthModeDev, envDevOwnerAuth)
	}
	return nil
}

func parseMembershipStore(raw string, hosted bool) (string, error) {
	_ = hosted
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "":
		return MembershipStoreMemory, nil
	case MembershipStoreMemory, MembershipStoreDynamoDB:
		return value, nil
	default:
		return "", fmt.Errorf("invalid %s: %q (want %s or %s)", envMembershipStore, raw, MembershipStoreMemory, MembershipStoreDynamoDB)
	}
}

func parseAuthMode(raw string, devOwnerAuth bool) (string, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		if devOwnerAuth {
			return AuthModeDev, nil
		}
		// Health-only until OIDC is explicitly enabled (Compose base profile).
		return AuthModeNone, nil
	}
	switch v {
	case AuthModeNone, AuthModeDev, AuthModeOIDC:
		return v, nil
	default:
		return "", fmt.Errorf("invalid %s: %q (want %s, %s or %s)", envAuthMode, raw, AuthModeNone, AuthModeDev, AuthModeOIDC)
	}
}

// ParseMemberships parses "subject:owner:role,..." grants.
func ParseMemberships(raw string) ([]MembershipGrant, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]MembershipGrant, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		fields := strings.Split(p, ":")
		if len(fields) != 3 {
			return nil, fmt.Errorf("invalid %s entry %q: want subject:ownerId:role", envMemberships, p)
		}
		role, err := identity.ParseRole(fields[2])
		if err != nil {
			return nil, fmt.Errorf("invalid %s entry %q: %w", envMemberships, p, err)
		}
		sub := strings.TrimSpace(fields[0])
		owner := strings.TrimSpace(fields[1])
		if sub == "" || owner == "" {
			return nil, fmt.Errorf("invalid %s entry %q: empty subject or owner", envMemberships, p)
		}
		out = append(out, MembershipGrant{Subject: sub, OwnerID: owner, Role: role})
	}
	return out, nil
}
