package config

import "testing"

func TestValidateDemoLab_HostedForbidden(t *testing.T) {
	cfg := Config{DemoLab: true, Hosted: true, DemoFixtureAllowlistRaw: "172.28.0.10:80"}
	if err := cfg.ValidateDemoLab(); err == nil {
		t.Fatal("expected hosted+demo rejection")
	}
}

func TestValidateDemoLab_AllowlistExactOnly(t *testing.T) {
	cfg := Config{DemoLab: true, DemoFixtureAllowlistRaw: "172.28.0.10:80,172.28.0.20:80"}
	if err := cfg.ValidateDemoLab(); err != nil {
		t.Fatalf("valid allowlist: %v", err)
	}
	allow, err := cfg.DemoAllowlist()
	if err != nil || allow == nil {
		t.Fatalf("DemoAllowlist: %v %v", allow, err)
	}
	cfgBad := Config{DemoLab: true, DemoFixtureAllowlistRaw: "172.28.0.0/24"}
	if err := cfgBad.ValidateDemoLab(); err == nil {
		t.Fatal("expected CIDR rejection")
	}
}

func TestValidateDemoLab_AllowlistRequiresFlag(t *testing.T) {
	cfg := Config{DemoLab: false, DemoFixtureAllowlistRaw: "172.28.0.10:80"}
	if err := cfg.ValidateDemoLab(); err == nil {
		t.Fatal("expected allowlist without demo flag rejection")
	}
}

func TestValidateAuthMode_HostedRequiresOIDC(t *testing.T) {
	cfg := Config{Hosted: true, AuthMode: AuthModeNone}
	if err := cfg.ValidateAuthMode(); err == nil {
		t.Fatal("expected hosted without oidc rejection")
	}
}
