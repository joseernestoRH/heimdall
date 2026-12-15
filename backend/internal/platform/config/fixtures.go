package config

import "fmt"

// Dev fixture scenarios accepted by HEIMDALL_DEV_FIXTURES.
const (
	DevFixturesMixed = "mixed"
	DevFixturesEmpty = "empty"
)

// ValidateDevFixtures allows synthetic seed data only in an isolated local
// profile: dev owner auth on a loopback bind, not hosted, in-memory store
// (nothing persists) and the scheduler off (fixture URLs are never probed).
func (c Config) ValidateDevFixtures() error {
	if c.DevFixtures == "" {
		return nil
	}
	if c.DevFixtures != DevFixturesMixed && c.DevFixtures != DevFixturesEmpty {
		return fmt.Errorf("invalid %s: %q (want %s or %s)", envDevFixtures, c.DevFixtures, DevFixturesMixed, DevFixturesEmpty)
	}
	switch {
	case c.Hosted:
		return fmt.Errorf("%s is forbidden when %s=true", envDevFixtures, envHosted)
	case !c.DevOwnerAuth:
		return fmt.Errorf("%s requires %s=true", envDevFixtures, envDevOwnerAuth)
	case c.MonitorStore != MonitorStoreMemory:
		return fmt.Errorf("%s requires %s=%s", envDevFixtures, envMonitorStore, MonitorStoreMemory)
	case c.SchedulerEnabled:
		return fmt.Errorf("%s requires %s=false", envDevFixtures, envSchedulerEnabled)
	}
	return c.ValidateDevOwnerAuthBinding()
}
