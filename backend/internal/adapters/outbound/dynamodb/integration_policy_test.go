package dynamodb

import (
	"testing"
)

func TestIntegrationRequired(t *testing.T) {
	t.Setenv(EnvRequireIntegration, "")
	if IntegrationRequired() {
		t.Fatal("empty env should not require integration")
	}
	t.Setenv(EnvRequireIntegration, "1")
	if !IntegrationRequired() {
		t.Fatal("HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION=1 should require integration")
	}
	t.Setenv(EnvRequireIntegration, "required")
	if !IntegrationRequired() {
		t.Fatal("required should require integration")
	}
}
