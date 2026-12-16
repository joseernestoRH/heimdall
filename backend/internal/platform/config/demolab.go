package config

import (
	"fmt"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

const (
	envDemoLab              = "HEIMDALL_DEMO_LAB"
	envDemoFixtureAllowlist = "HEIMDALL_DEMO_FIXTURE_ALLOWLIST"
)

// ValidateDemoLab allows exact IP:port fixture exceptions only in the isolated
// local demo profile. Hosted/production always fail closed. The allowlist is
// never a user-controlled CIDR and cannot be activated without DemoLab=true.
func (c Config) ValidateDemoLab() error {
	if !c.DemoLab {
		if strings.TrimSpace(c.DemoFixtureAllowlistRaw) != "" {
			return fmt.Errorf("%s requires %s=true", envDemoFixtureAllowlist, envDemoLab)
		}
		return nil
	}
	if c.Hosted {
		return fmt.Errorf("%s=true is forbidden when %s=true", envDemoLab, envHosted)
	}
	if c.DevFixtures != "" {
		return fmt.Errorf("%s cannot combine with %s (synthetic fixtures never probe)", envDemoLab, envDevFixtures)
	}
	raw := strings.TrimSpace(c.DemoFixtureAllowlistRaw)
	if raw == "" {
		return fmt.Errorf("%s=true requires %s with exact IP:port entries", envDemoLab, envDemoFixtureAllowlist)
	}
	entries := splitCSV(raw)
	if _, err := netpolicy.NewAllowlist(entries...); err != nil {
		return fmt.Errorf("invalid %s: %w", envDemoFixtureAllowlist, err)
	}
	return nil
}

// DemoAllowlist returns the exact fixture allowlist when DemoLab is enabled.
// Production callers receive nil.
func (c Config) DemoAllowlist() (*netpolicy.Allowlist, error) {
	if !c.DemoLab {
		return nil, nil
	}
	entries := splitCSV(c.DemoFixtureAllowlistRaw)
	return netpolicy.NewAllowlist(entries...)
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}
