package config

import (
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestValidateProbeTLS(t *testing.T) {
	if err := (Config{Hosted: true, ProbeTLSInsecure: true}).ValidateProbeTLS(); err == nil {
		t.Fatal("expected hosted+insecure rejection")
	}
	if err := (Config{Hosted: true, ProbeTLSInsecure: false}).ValidateProbeTLS(); err != nil {
		t.Fatalf("hosted secure: %v", err)
	}
	if err := (Config{Hosted: false, ProbeTLSInsecure: true}).ValidateProbeTLS(); err != nil {
		t.Fatalf("non-hosted insecure allowed: %v", err)
	}
}

func TestLoadFromDefaults(t *testing.T) {
	cfg, err := LoadFrom(func(string) string { return "" })
	if err != nil {
		t.Fatalf("LoadFrom defaults: %v", err)
	}
	if cfg.HTTPAddr != defaultHTTPAddr {
		t.Fatalf("HTTPAddr = %q, want %q", cfg.HTTPAddr, defaultHTTPAddr)
	}
	if cfg.LogLevel != slog.LevelInfo {
		t.Fatalf("LogLevel = %v, want info", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != defaultShutdownTimeout {
		t.Fatalf("ShutdownTimeout = %v, want %v", cfg.ShutdownTimeout, defaultShutdownTimeout)
	}
	if cfg.MonitorStore != MonitorStoreMemory {
		t.Fatalf("MonitorStore = %q, want %q", cfg.MonitorStore, MonitorStoreMemory)
	}
	if cfg.DevOwnerAuth {
		t.Fatalf("DevOwnerAuth = true, want false")
	}
	if cfg.DynamoDBLocal {
		t.Fatalf("DynamoDBLocal = true, want false")
	}
	if cfg.DynamoDBEndpoint != "" {
		t.Fatalf("DynamoDBEndpoint = %q, want empty", cfg.DynamoDBEndpoint)
	}
	if cfg.DynamoDBRegion != defaultDynamoDBRegion {
		t.Fatalf("DynamoDBRegion = %q, want %q", cfg.DynamoDBRegion, defaultDynamoDBRegion)
	}
	if cfg.DynamoDBMonitorsTable != defaultMonitorsTable {
		t.Fatalf("DynamoDBMonitorsTable = %q, want %q", cfg.DynamoDBMonitorsTable, defaultMonitorsTable)
	}
}

func TestLoadFromOverrides(t *testing.T) {
	env := map[string]string{
		envHTTPAddr:            "127.0.0.1:9090",
		envLogLevel:            "debug",
		envShutdownTimeout:     "3s",
		envDevOwnerAuth:        "true",
		envMonitorStore:        MonitorStoreDynamoDB,
		envDynamoDBLocal:       "true",
		envDynamoDBEndpoint:    "http://127.0.0.1:8000",
		envDynamoDBRegion:      "eu-west-1",
		envDynamoDBTable:       "custom-monitors",
		envDynamoDBAccessKeyID: "local",
		envDynamoDBSecretKey:   "local",
	}
	cfg, err := LoadFrom(func(key string) string { return env[key] })
	if err != nil {
		t.Fatalf("LoadFrom overrides: %v", err)
	}
	if cfg.HTTPAddr != "127.0.0.1:9090" {
		t.Fatalf("HTTPAddr = %q", cfg.HTTPAddr)
	}
	if cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("LogLevel = %v, want debug", cfg.LogLevel)
	}
	if cfg.ShutdownTimeout != 3*time.Second {
		t.Fatalf("ShutdownTimeout = %v, want 3s", cfg.ShutdownTimeout)
	}
	if cfg.MonitorStore != MonitorStoreDynamoDB {
		t.Fatalf("MonitorStore = %q", cfg.MonitorStore)
	}
	if !cfg.DevOwnerAuth {
		t.Fatalf("DevOwnerAuth = false, want true")
	}
	if !cfg.DynamoDBLocal {
		t.Fatalf("DynamoDBLocal = false, want true")
	}
	if cfg.DynamoDBEndpoint != "http://127.0.0.1:8000" {
		t.Fatalf("DynamoDBEndpoint = %q", cfg.DynamoDBEndpoint)
	}
	if cfg.DynamoDBRegion != "eu-west-1" || cfg.DynamoDBMonitorsTable != "custom-monitors" {
		t.Fatalf("dynamodb region/table = %q/%q", cfg.DynamoDBRegion, cfg.DynamoDBMonitorsTable)
	}
}

func TestLoadFromInvalidValues(t *testing.T) {
	t.Run("log level", func(t *testing.T) {
		_, err := LoadFrom(func(key string) string {
			if key == envLogLevel {
				return "verbose"
			}
			return ""
		})
		if err == nil {
			t.Fatal("expected error for invalid log level")
		}
	})

	t.Run("shutdown timeout parse", func(t *testing.T) {
		_, err := LoadFrom(func(key string) string {
			if key == envShutdownTimeout {
				return "soon"
			}
			return ""
		})
		if err == nil {
			t.Fatal("expected error for invalid shutdown timeout")
		}
	})

	t.Run("shutdown timeout non positive", func(t *testing.T) {
		_, err := LoadFrom(func(key string) string {
			if key == envShutdownTimeout {
				return "0s"
			}
			return ""
		})
		if err == nil {
			t.Fatal("expected error for non-positive shutdown timeout")
		}
	})

	t.Run("monitor store", func(t *testing.T) {
		_, err := LoadFrom(func(key string) string {
			if key == envMonitorStore {
				return "postgres"
			}
			return ""
		})
		if err == nil || !strings.Contains(err.Error(), envMonitorStore) {
			t.Fatalf("expected monitor store error, got %v", err)
		}
	})

	t.Run("malformed dynamodb local bool", func(t *testing.T) {
		_, err := LoadFrom(func(key string) string {
			if key == envDynamoDBLocal {
				return "maybe"
			}
			return ""
		})
		if err == nil || !strings.Contains(err.Error(), envDynamoDBLocal) {
			t.Fatalf("expected bool parse error, got %v", err)
		}
	})
}

func TestLoadFromIncidentReconcile(t *testing.T) {
	cfg, err := LoadFrom(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.IncidentReconcileInterval != defaultReconcileInterval || cfg.IncidentReconcileBatch != defaultReconcileBatch {
		t.Fatalf("defaults interval=%v batch=%d", cfg.IncidentReconcileInterval, cfg.IncidentReconcileBatch)
	}
	env := map[string]string{envReconcileInterval: "30s", envReconcileBatch: "250"}
	cfg, err = LoadFrom(func(k string) string { return env[k] })
	if err != nil || cfg.IncidentReconcileInterval != 30*time.Second || cfg.IncidentReconcileBatch != 250 {
		t.Fatalf("cfg=%+v err=%v", cfg, err)
	}
	for _, bad := range []map[string]string{
		{envReconcileInterval: "500ms"},
		{envReconcileInterval: "2h"},
		{envReconcileInterval: "soon"},
		{envReconcileBatch: "0"},
		{envReconcileBatch: "1001"},
	} {
		if _, err := LoadFrom(func(k string) string { return bad[k] }); err == nil {
			t.Fatalf("expected error for %v", bad)
		}
	}
}

func TestLoadFromContradictoryStoreConfig(t *testing.T) {
	t.Run("memory with local", func(t *testing.T) {
		_, err := LoadFrom(func(key string) string {
			switch key {
			case envMonitorStore:
				return MonitorStoreMemory
			case envDynamoDBLocal:
				return "true"
			default:
				return ""
			}
		})
		if err == nil {
			t.Fatal("expected conflict error")
		}
	})

	t.Run("memory with endpoint", func(t *testing.T) {
		_, err := LoadFrom(func(key string) string {
			switch key {
			case envMonitorStore:
				return MonitorStoreMemory
			case envDynamoDBEndpoint:
				return "http://127.0.0.1:8000"
			default:
				return ""
			}
		})
		if err == nil {
			t.Fatal("expected conflict error")
		}
	})

	t.Run("empty store with local alone rejected for silent selection", func(t *testing.T) {
		// Backward-compat break: DYNAMODB_LOCAL alone no longer selects DynamoDB.
		_, err := LoadFrom(func(key string) string {
			if key == envDynamoDBLocal {
				return "true"
			}
			return ""
		})
		if err == nil {
			t.Fatal("expected conflict: local without MONITOR_STORE=dynamodb")
		}
	})
}

func TestLoadMigrationGate(t *testing.T) {
	cfg, err := LoadFrom(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MigrationRequired || cfg.MigrationCompleted || cfg.MigrationMarkerPath != "" || cfg.MigrateCheckpointURI != "" {
		t.Fatalf("migration defaults should be closed/empty: %+v", cfg)
	}
	cfg, err = LoadFrom(func(key string) string {
		switch key {
		case envMigrationRequired:
			return "true"
		case envMigrationCompleted:
			return "false"
		case envMigrationMarkerPath:
			return "/tmp/heimdall-migration-complete"
		case envMigrateCheckpointURI:
			return "file:///var/lib/heimdall/owner-checkpoint.json"
		default:
			return ""
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.MigrationRequired || cfg.MigrationCompleted {
		t.Fatalf("flags required=%v completed=%v", cfg.MigrationRequired, cfg.MigrationCompleted)
	}
	if cfg.MigrationMarkerPath != "/tmp/heimdall-migration-complete" {
		t.Fatalf("marker path %q", cfg.MigrationMarkerPath)
	}
	if cfg.MigrateCheckpointURI != "file:///var/lib/heimdall/owner-checkpoint.json" {
		t.Fatalf("checkpoint uri %q", cfg.MigrateCheckpointURI)
	}
	if _, err := LoadFrom(func(key string) string {
		if key == envMigrationRequired {
			return "maybe"
		}
		return ""
	}); err == nil {
		t.Fatal("expected invalid migration flag")
	}
}

func TestLoadFromOwnerQuotaAndRateLimit(t *testing.T) {
	cfg, err := LoadFrom(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OwnerMonitorQuota != defaultOwnerMonitorQuota {
		t.Fatalf("OwnerMonitorQuota=%d want %d", cfg.OwnerMonitorQuota, defaultOwnerMonitorQuota)
	}
	if cfg.RateLimitRPS != float64(defaultRateLimitRPS) || cfg.RateLimitBurst != defaultRateLimitBurst {
		t.Fatalf("rate=%v burst=%d", cfg.RateLimitRPS, cfg.RateLimitBurst)
	}

	env := map[string]string{
		envOwnerMonitorQuota: "25",
		envRateLimitRPS:      "12.5",
		envRateLimitBurst:    "7",
	}
	cfg, err = LoadFrom(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OwnerMonitorQuota != 25 || cfg.RateLimitRPS != 12.5 || cfg.RateLimitBurst != 7 {
		t.Fatalf("quota=%d rate=%v burst=%d", cfg.OwnerMonitorQuota, cfg.RateLimitRPS, cfg.RateLimitBurst)
	}

	for _, raw := range []string{"0", "-1", "10001", "nope"} {
		_, err := LoadFrom(func(k string) string {
			if k == envOwnerMonitorQuota {
				return raw
			}
			return ""
		})
		if err == nil {
			t.Fatalf("quota %q accepted", raw)
		}
	}
	if _, err := LoadFrom(func(k string) string {
		if k == envRateLimitRPS {
			return "NaN"
		}
		return ""
	}); err == nil {
		t.Fatal("NaN rate accepted")
	}
}

func TestLoadFromTelemetryDefaultsAndLoopback(t *testing.T) {
	cfg, err := LoadFrom(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.OTLPHTTPAddr != defaultOTLPHTTPAddr || cfg.OTLPGRPCAddr != defaultOTLPGRPCAddr {
		t.Fatalf("otlp http=%s grpc=%s", cfg.OTLPHTTPAddr, cfg.OTLPGRPCAddr)
	}
	if cfg.TelemetryMaxPayloadBytes != defaultTelemetryMaxPayload || cfg.TelemetryRetentionDays != defaultTelemetryRetentionDays {
		t.Fatalf("payload=%d retention=%d", cfg.TelemetryMaxPayloadBytes, cfg.TelemetryRetentionDays)
	}
	if cfg.TelemetryRateRPS != float64(defaultTelemetryRateRPS) || cfg.TelemetryQueue != defaultTelemetryQueue {
		t.Fatalf("rate=%v queue=%d", cfg.TelemetryRateRPS, cfg.TelemetryQueue)
	}
	if _, err := LoadFrom(func(k string) string {
		if k == envOTLPHTTPAddr {
			return "0.0.0.0:4318"
		}
		return ""
	}); err == nil {
		t.Fatal("non-loopback ingest addr accepted")
	}
}
