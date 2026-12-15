package config

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

func TestParseMemberships(t *testing.T) {
	grants, err := ParseMemberships("sub-a:owner-a:admin,sub-b:owner-b:viewer")
	if err != nil {
		t.Fatal(err)
	}
	if len(grants) != 2 || grants[0].Role != identity.RoleAdmin || grants[1].OwnerID != "owner-b" {
		t.Fatalf("unexpected grants: %+v", grants)
	}
	if _, err := ParseMemberships("bad"); err == nil {
		t.Fatal("expected parse error")
	}
}

func TestLoadFrom_DemoLabRequiresAllowlist(t *testing.T) {
	env := map[string]string{
		envDemoLab: "true",
	}
	if _, err := LoadFrom(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected demo without allowlist to fail")
	}
}

func TestLoadFrom_HostedRejectsDemo(t *testing.T) {
	env := map[string]string{
		envHosted:               "true",
		envAuthMode:             AuthModeOIDC,
		envOIDCIssuer:           "https://issuer.example/realms/x",
		envOIDCAudience:         "heimdall-api",
		envOIDCJWKSURL:          "https://issuer.example/certs",
		envDemoLab:              "true",
		envDemoFixtureAllowlist: "172.28.0.10:80",
	}
	if _, err := LoadFrom(func(k string) string { return env[k] }); err == nil {
		t.Fatal("expected hosted+demo rejection")
	}
}
