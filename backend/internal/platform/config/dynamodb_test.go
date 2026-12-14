package config

import "testing"

func TestDynamoDBClientSettingsLocalDefaults(t *testing.T) {
	cfg := Config{
		MonitorStore:          MonitorStoreDynamoDB,
		DynamoDBLocal:         true,
		DynamoDBRegion:        "us-east-1",
		DynamoDBMonitorsTable: defaultMonitorsTable,
	}
	got, err := cfg.DynamoDBClientSettings()
	if err != nil {
		t.Fatalf("DynamoDBClientSettings: %v", err)
	}
	if got.Endpoint != defaultDynamoDBLocalEndpoint {
		t.Fatalf("Endpoint = %q, want %q", got.Endpoint, defaultDynamoDBLocalEndpoint)
	}
	if got.AccessKeyID != "local" || got.SecretAccessKey != "local" {
		t.Fatalf("credentials = %q/%q, want local/local", got.AccessKeyID, got.SecretAccessKey)
	}
}

func TestDynamoDBClientSettingsDefaultCredentialChain(t *testing.T) {
	cfg := Config{
		MonitorStore:          MonitorStoreDynamoDB,
		DynamoDBRegion:        "us-east-1",
		DynamoDBMonitorsTable: defaultMonitorsTable,
	}
	got, err := cfg.DynamoDBClientSettings()
	if err != nil {
		t.Fatalf("DynamoDBClientSettings: %v", err)
	}
	if got.Endpoint != "" {
		t.Fatalf("Endpoint = %q, want empty for real AWS", got.Endpoint)
	}
	if got.AccessKeyID != "" || got.SecretAccessKey != "" {
		t.Fatalf("expected empty static credentials, got %q/%q", got.AccessKeyID, got.SecretAccessKey)
	}
}

func TestDynamoDBClientSettingsCustomEndpointPreservesCredentialChain(t *testing.T) {
	cfg := Config{
		MonitorStore:          MonitorStoreDynamoDB,
		DynamoDBEndpoint:      "https://dynamodb.us-east-1.amazonaws.com",
		DynamoDBRegion:        "us-east-1",
		DynamoDBMonitorsTable: defaultMonitorsTable,
	}
	got, err := cfg.DynamoDBClientSettings()
	if err != nil {
		t.Fatalf("DynamoDBClientSettings: %v", err)
	}
	if got.AccessKeyID != "" || got.SecretAccessKey != "" {
		t.Fatalf("expected empty static credentials, got %q/%q", got.AccessKeyID, got.SecretAccessKey)
	}
}

func TestLoadFromPartialDynamoDBCredentialsRejected(t *testing.T) {
	_, err := LoadFrom(func(key string) string {
		switch key {
		case envMonitorStore:
			return MonitorStoreDynamoDB
		case envDynamoDBAccessKeyID:
			return "only-access"
		default:
			return ""
		}
	})
	if err == nil {
		t.Fatal("expected error for partial credentials")
	}
}

func TestUsesDynamoDBMonitorStore(t *testing.T) {
	if (Config{MonitorStore: MonitorStoreMemory}).UsesDynamoDBMonitorStore() {
		t.Fatal("memory store should not use dynamodb")
	}
	if !(Config{MonitorStore: MonitorStoreDynamoDB}).UsesDynamoDBMonitorStore() {
		t.Fatal("dynamodb store should use dynamodb")
	}
	if (Config{MonitorStore: MonitorStoreMemory, DynamoDBLocal: true}).UsesDynamoDBMonitorStore() {
		t.Fatal("local flag must not select store without MONITOR_STORE=dynamodb")
	}
}

func TestDynamoDBClientSettingsRequiresDynamoStore(t *testing.T) {
	_, err := (Config{MonitorStore: MonitorStoreMemory}).DynamoDBClientSettings()
	if err == nil {
		t.Fatal("expected error when store is memory")
	}
}
