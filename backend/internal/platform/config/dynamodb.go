package config

import (
	"fmt"
	"strings"
)

// UsesDynamoDBMonitorStore reports whether the process should wire the DynamoDB
// monitor repository instead of the in-memory implementation.
func (c Config) UsesDynamoDBMonitorStore() bool {
	return c.DynamoDBLocal || c.DynamoDBEndpoint != ""
}

// DynamoDBClientSettings describes how the composition root should build an AWS
// SDK DynamoDB client. It never contains secrets suitable for logging.
type DynamoDBClientSettings struct {
	Region          string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
}

// DynamoDBClientSettings returns client wiring derived from configuration.
func (c Config) DynamoDBClientSettings() (DynamoDBClientSettings, error) {
	endpoint := strings.TrimSpace(c.DynamoDBEndpoint)
	if c.DynamoDBLocal && endpoint == "" {
		endpoint = defaultDynamoDBLocalEndpoint
	}

	if err := validateDynamoDBCredentials(c.DynamoDBAccessKeyID, c.DynamoDBSecretAccessKey); err != nil {
		return DynamoDBClientSettings{}, err
	}

	accessKey := c.DynamoDBAccessKeyID
	secretKey := c.DynamoDBSecretAccessKey
	if c.DynamoDBLocal && accessKey == "" && secretKey == "" {
		accessKey = "local"
		secretKey = "local"
	}

	return DynamoDBClientSettings{
		Region:          c.DynamoDBRegion,
		Endpoint:        endpoint,
		AccessKeyID:     accessKey,
		SecretAccessKey: secretKey,
	}, nil
}

func validateDynamoDBCredentials(accessKey, secretKey string) error {
	hasAccess := accessKey != ""
	hasSecret := secretKey != ""
	if hasAccess != hasSecret {
		return fmt.Errorf(
			"%s and %s must both be set when providing static DynamoDB credentials",
			envDynamoDBAccessKeyID,
			envDynamoDBSecretKey,
		)
	}
	return nil
}

func parseBoolEnv(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
