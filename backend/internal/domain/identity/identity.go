// Package identity models authenticated subjects, roles and owner membership.
package identity

import (
	"fmt"
	"strings"
)

// Role is a coarse RBAC level within one owner (tenant).
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleAdmin    Role = "admin"
)

// ParseRole validates a role string.
func ParseRole(raw string) (Role, error) {
	switch Role(strings.TrimSpace(raw)) {
	case RoleViewer:
		return RoleViewer, nil
	case RoleOperator:
		return RoleOperator, nil
	case RoleAdmin:
		return RoleAdmin, nil
	default:
		return "", fmt.Errorf("unknown role %q", raw)
	}
}

// Action is an authorization verb checked against a role.
type Action string

const (
	ActionRead           Action = "read"
	ActionWriteMonitor   Action = "write_monitor"
	ActionDeleteMonitor  Action = "delete_monitor"
	ActionManageMembers  Action = "manage_members"
)

// Allows reports whether role may perform action (deny by default).
func (r Role) Allows(action Action) bool {
	switch action {
	case ActionRead:
		return r == RoleViewer || r == RoleOperator || r == RoleAdmin
	case ActionWriteMonitor:
		return r == RoleOperator || r == RoleAdmin
	case ActionDeleteMonitor, ActionManageMembers:
		return r == RoleAdmin
	default:
		return false
	}
}

// Membership binds a subject (IdP sub) to an owner with a role.
type Membership struct {
	Subject string
	OwnerID string
	Role    Role
}

// Principal is the authenticated caller after token verification.
type Principal struct {
	Subject string
	// Email is optional display metadata; never used as an authorization key.
	Email string
}
