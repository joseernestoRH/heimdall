package telemetry

import "testing"

func TestBindOwnerUsesCredentialTenant(t *testing.T) {
	owner, err := BindOwner("owner-a", map[string]string{"service.name": "checkout"})
	if err != nil {
		t.Fatal(err)
	}
	if owner != "owner-a" {
		t.Fatalf("owner=%q", owner)
	}
}

func TestBindOwnerRejectsSpoofedTenantAttributes(t *testing.T) {
	cases := []map[string]string{
		{"heimdall.owner_id": "owner-b"},
		{"tenant.id": "owner-b"},
		{"ownerId": "owner-b"},
		{"owner_id": "owner-b"},
	}
	for _, attrs := range cases {
		if _, err := BindOwner("owner-a", attrs); err == nil {
			t.Fatalf("expected spoof rejection for %#v", attrs)
		}
	}
}

func TestBindOwnerAllowsMatchingTenantAttribute(t *testing.T) {
	owner, err := BindOwner("owner-a", map[string]string{"ownerId": "owner-a"})
	if err != nil {
		t.Fatal(err)
	}
	if owner != "owner-a" {
		t.Fatalf("owner=%q", owner)
	}
}

func TestBindOwnerRejectsEmptyCredentialOwner(t *testing.T) {
	if _, err := BindOwner("", nil); err == nil {
		t.Fatal("expected fail closed")
	}
}
