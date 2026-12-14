package config

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
)

const (
	defaultHTTPAddr              = ":8080"
	defaultLogLevel              = "info"
	defaultShutdownTimeout       = 10 * time.Second
	defaultDynamoDBRegion        = "us-east-1"
	defaultMonitorsTable         = "heimdall-monitors"
	defaultDynamoDBLocalEndpoint = "http://127.0.0.1:8000"

	envHTTPAddr            = "HEIMDALL_HTTP_ADDR"
	envLogLevel            = "HEIMDALL_LOG_LEVEL"
	envShutdownTimeout     = "HEIMDALL_SHUTDOWN_TIMEOUT"
	envDynamoDBLocal       = "HEIMDALL_DYNAMODB_LOCAL"
	envDynamoDBEndpoint    = "HEIMDALL_DYNAMODB_ENDPOINT"
	envDynamoDBRegion      = "HEIMDALL_DYNAMODB_REGION"
	envDynamoDBTable       = "HEIMDALL_DYNAMODB_MONITORS_TABLE"
	envDynamoDBAccessKeyID = "HEIMDALL_DYNAMODB_ACCESS_KEY_ID"
	envDynamoDBSecretKey   = "HEIMDALL_DYNAMODB_SECRET_ACCESS_KEY"
)

// Config holds process-level runtime settings loaded from the environment.
type Config struct {
	HTTPAddr        string
	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	// DynamoDBLocal enables the DynamoDB monitor repository for local development.
	// When true, the composition root may create the monitors table (DynamoDB Local
	// only). Production tables are provisioned outside the process (e.g. Terraform).
	DynamoDBLocal bool
	// DynamoDBEndpoint overrides the AWS API endpoint (e.g. DynamoDB Local URL).
	// Credential selection is independent: Local mode defaults to dummy static
	// credentials; otherwise empty keys use the AWS default credential chain.
	DynamoDBEndpoint        string
	DynamoDBRegion          string
	DynamoDBMonitorsTable   string
	DynamoDBAccessKeyID     string
	DynamoDBSecretAccessKey string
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

	region := strings.TrimSpace(getenv(envDynamoDBRegion))
	if region == "" {
		region = defaultDynamoDBRegion
	}
	table := strings.TrimSpace(getenv(envDynamoDBTable))
	if table == "" {
		table = defaultMonitorsTable
	}

	dynamoEndpoint := strings.TrimSpace(getenv(envDynamoDBEndpoint))
	dynamoLocal := parseBoolEnv(getenv(envDynamoDBLocal))
	accessKey := strings.TrimSpace(getenv(envDynamoDBAccessKeyID))
	secretKey := strings.TrimSpace(getenv(envDynamoDBSecretKey))

	if err := validateDynamoDBCredentials(accessKey, secretKey); err != nil {
		return Config{}, err
	}

	return Config{
		HTTPAddr:                addr,
		LogLevel:                level,
		ShutdownTimeout:         timeout,
		DynamoDBLocal:           dynamoLocal,
		DynamoDBEndpoint:        dynamoEndpoint,
		DynamoDBRegion:          region,
		DynamoDBMonitorsTable:   table,
		DynamoDBAccessKeyID:     accessKey,
		DynamoDBSecretAccessKey: secretKey,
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
