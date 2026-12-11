package config

import (
	"log/slog"
	"testing"
	"time"
)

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
}

func TestLoadFromOverrides(t *testing.T) {
	env := map[string]string{
		envHTTPAddr:        "127.0.0.1:9090",
		envLogLevel:        "debug",
		envShutdownTimeout: "3s",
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
}
