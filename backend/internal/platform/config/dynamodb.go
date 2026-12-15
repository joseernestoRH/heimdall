package config

import (
	"fmt"
	"strings"
)

// UsesDynamoDBMonitorStore reports whether the process should wire the DynamoDB
// monitor repository instead of the in-memory implementation.
func (c Config) UsesDynamoDBMonitorStore() bool {
	return c.MonitorStore == MonitorStoreDynamoDB
}

// DynamoDBClientSettings describes how the composition root should build an AWS
// SDK DynamoDB client. Callers must not log AccessKeyID or SecretAccessKey.
type DynamoDBClientSettings struct {
	Region          string
	Endpoint        string
	AccessKeyID     string
	SecretAccessKey string
}

// DynamoDBClientSettings returns client wiring derived from configuration.
// Dummy static credentials are applied only when DynamoDBLocal is true and no
// static keys were provided. Otherwise empty keys preserve the AWS default
// credential provider chain.
func (c Config) DynamoDBClientSettings() (DynamoDBClientSettings, error) {
	if !c.UsesDynamoDBMonitorStore() {
		return DynamoDBClientSettings{}, fmt.Errorf("dynamodb client settings require %s=%s", envMonitorStore, MonitorStoreDynamoDB)
	}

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

func (c Config) validateStoreConsistency() error {
	switch c.MonitorStore {
	case MonitorStoreMemory:
		if c.DynamoDBLocal {
			return fmt.Errorf("%s=%s conflicts with %s=true; set %s=%s for DynamoDB Local",
				envMonitorStore, MonitorStoreMemory, envDynamoDBLocal, envMonitorStore, MonitorStoreDynamoDB)
		}
		if c.DynamoDBEndpoint != "" {
			return fmt.Errorf("%s=%s conflicts with %s; set %s=%s to use DynamoDB",
				envMonitorStore, MonitorStoreMemory, envDynamoDBEndpoint, envMonitorStore, MonitorStoreDynamoDB)
		}
		if c.DynamoDBAccessKeyID != "" || c.DynamoDBSecretAccessKey != "" {
			return fmt.Errorf("%s=%s conflicts with static DynamoDB credentials; set %s=%s or clear credentials",
				envMonitorStore, MonitorStoreMemory, envMonitorStore, MonitorStoreDynamoDB)
		}
	case MonitorStoreDynamoDB:
		// Allowed with or without local/endpoint. Production tables are external.
	default:
		return fmt.Errorf("invalid monitor store %q", c.MonitorStore)
	}
	if c.MembershipStore == MembershipStoreDynamoDB {
		if c.MonitorStore != MonitorStoreDynamoDB {
			return fmt.Errorf("%s=%s requires %s=%s", envMembershipStore, MembershipStoreDynamoDB, envMonitorStore, MonitorStoreDynamoDB)
		}
		if strings.TrimSpace(c.DynamoDBMembershipsTable) == "" {
			return fmt.Errorf("%s=%s requires %s", envMembershipStore, MembershipStoreDynamoDB, envDynamoDBMembershipsTable)
		}
	}
	return nil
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

func parseBoolEnv(name, raw string) (bool, error) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch value {
	case "", "0", "false", "no", "off":
		return false, nil
	case "1", "true", "yes", "on":
		return true, nil
	default:
		return false, fmt.Errorf("invalid %s: %q (supported: true/false, 1/0, yes/no, on/off)", name, raw)
	}
}

func parseBoolEnvDefault(name, raw string, defaultValue bool) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return defaultValue, nil
	}
	return parseBoolEnv(name, raw)
}
