package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

const (
	defaultHTTPAddr        = ":8080"
	defaultLogLevel        = "info"
	defaultShutdownTimeout = 10 * time.Second
	envHTTPAddr            = "HEIMDALL_HTTP_ADDR"
	envLogLevel            = "HEIMDALL_LOG_LEVEL"
	envShutdownTimeout     = "HEIMDALL_SHUTDOWN_TIMEOUT"
)

// Config holds process-level runtime settings loaded from the environment.
type Config struct {
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration
}

// Load reads configuration from process environment variables.
func Load() (Config, error) {
	return LoadFrom(os.Getenv)
}

// LoadFrom reads configuration using the provided lookup function.
func LoadFrom(getenv func(string) string) (Config, error) {
	addr := strings.TrimSpace(getenv(envHTTPAddr))
	if addr == "" {
		addr = defaultHTTPAddr
	}

	levelName := strings.TrimSpace(getenv(envLogLevel))
	if levelName == "" {
		levelName = defaultLogLevel
	}
	level, err := parseLogLevel(levelName)
	if err != nil {
		return Config{}, err
	}

	timeout := defaultShutdownTimeout
	if raw := strings.TrimSpace(getenv(envShutdownTimeout)); raw != "" {
		parsed, parseErr := time.ParseDuration(raw)
		if parseErr != nil {
			return Config{}, fmt.Errorf("invalid %s: %w", envShutdownTimeout, parseErr)
		}
		if parsed <= 0 {
			return Config{}, fmt.Errorf("invalid %s: must be greater than zero", envShutdownTimeout)
		}
		timeout = parsed
	}

	return Config{
		HTTPAddr:        addr,
		LogLevel:        level,
		ShutdownTimeout: timeout,
	}, nil
}

func parseLogLevel(name string) (slog.Level, error) {
	switch strings.ToLower(name) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid %s: %q", envLogLevel, name)
	}
}
