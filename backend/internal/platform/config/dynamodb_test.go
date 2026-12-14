package config

import "testing"

func TestDynamoDBClientSettingsLocalDefaults(t *testing.T) {
	cfg := Config{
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
	if (Config{}).UsesDynamoDBMonitorStore() {
		t.Fatal("empty config should use memory")
	}
	if !(Config{DynamoDBLocal: true}).UsesDynamoDBMonitorStore() {
		t.Fatal("local mode should use dynamodb")
	}
	if !(Config{DynamoDBEndpoint: "http://127.0.0.1:8000"}).UsesDynamoDBMonitorStore() {
		t.Fatal("endpoint should use dynamodb")
	}
}
