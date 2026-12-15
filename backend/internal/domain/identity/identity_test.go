package identity_test

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

func TestRoleAllows(t *testing.T) {
	t.Parallel()
	cases := []struct {
		role   identity.Role
		action identity.Action
		want   bool
	}{
		{identity.RoleViewer, identity.ActionRead, true},
		{identity.RoleViewer, identity.ActionWriteMonitor, false},
		{identity.RoleOperator, identity.ActionWriteMonitor, true},
		{identity.RoleOperator, identity.ActionDeleteMonitor, false},
		{identity.RoleAdmin, identity.ActionDeleteMonitor, true},
		{identity.RoleAdmin, identity.ActionManageMembers, true},
	}
	for _, tc := range cases {
		if got := tc.role.Allows(tc.action); got != tc.want {
			t.Fatalf("%s/%s = %v want %v", tc.role, tc.action, got, tc.want)
		}
	}
}
