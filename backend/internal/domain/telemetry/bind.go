package telemetry

import (
	"errors"
	"strings"
)

var (
	ErrDenied  = errors.New("telemetry denied")
	ErrInvalid = errors.New("invalid telemetry")
)

var tenantKeys = []string{"heimdall.owner_id", "tenant.id", "ownerid", "owner_id"}

// BindOwner derives the tenant from the verified credential owner.
// Client-supplied tenant attributes may match that owner; they never replace it.
func BindOwner(credentialOwner string, attrs map[string]string) (string, error) {
	owner := strings.TrimSpace(credentialOwner)
	if owner == "" {
		return "", ErrDenied
	}
	for key, value := range attrs {
		if !isTenantKey(key) {
			continue
		}
		claimed := strings.TrimSpace(value)
		if claimed != "" && claimed != owner {
			return "", ErrDenied
		}
	}
	return owner, nil
}

func isTenantKey(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	for _, candidate := range tenantKeys {
		if normalized == candidate {
			return true
		}
	}
	return false
}
