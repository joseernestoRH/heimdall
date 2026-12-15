package config

import (
	"strings"
	"testing"
)

func TestDevFixturesGating(t *testing.T) {
	base := map[string]string{
		envDevFixtures:      DevFixturesMixed,
		envDevOwnerAuth:     "true",
		envHTTPAddr:         "127.0.0.1:8080",
		envSchedulerEnabled: "false",
	}
	load := func(overrides map[string]string) (Config, error) {
		env := map[string]string{}
		for k, v := range base {
			env[k] = v
		}
		for k, v := range overrides {
			env[k] = v
		}
		return LoadFrom(func(key string) string { return env[key] })
	}

	cfg, err := load(nil)
	if err != nil || cfg.DevFixtures != DevFixturesMixed {
		t.Fatalf("valid profile: cfg=%q err=%v", cfg.DevFixtures, err)
	}
	if cfg, err := load(map[string]string{envDevFixtures: DevFixturesEmpty}); err != nil || cfg.DevFixtures != DevFixturesEmpty {
		t.Fatalf("empty scenario err=%v", err)
	}
	if cfg, err := load(map[string]string{envDevFixtures: ""}); err != nil || cfg.DevFixtures != "" {
		t.Fatalf("disabled err=%v", err)
	}

	for name, tc := range map[string]struct {
		overrides map[string]string
		want      string
	}{
		"unknown scenario":  {map[string]string{envDevFixtures: "prod-copy"}, "invalid " + envDevFixtures},
		"hosted":            {map[string]string{envHosted: "true"}, envHosted},
		"no dev auth":       {map[string]string{envDevOwnerAuth: "false"}, envDevOwnerAuth},
		"dynamodb store":    {map[string]string{envMonitorStore: MonitorStoreDynamoDB}, envMonitorStore},
		"scheduler on":      {map[string]string{envSchedulerEnabled: "true"}, envSchedulerEnabled},
		"scheduler default": {map[string]string{envSchedulerEnabled: ""}, envSchedulerEnabled},
		"public bind":       {map[string]string{envHTTPAddr: "0.0.0.0:8080"}, "loopback"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(tc.overrides)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err=%v want mention of %q", err, tc.want)
			}
		})
	}
}
