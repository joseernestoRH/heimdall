package dynamodb

import (
	"fmt"
	"os"
	"strings"
)

const (
	// EnvRequireIntegration forces DynamoDB Local / Testcontainers failures to
	// fail the test suite instead of skipping. CI sets this to "1".
	EnvRequireIntegration = "HEIMDALL_REQUIRE_DYNAMODB_INTEGRATION"
)

// IntegrationRequired reports whether DynamoDB integration tests must run.
func IntegrationRequired() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvRequireIntegration))) {
	case "1", "true", "yes", "on", "required":
		return true
	default:
		return false
	}
}

// FailOrSkip reports a container/setup failure according to IntegrationRequired.
func FailOrSkip(t interface {
	Helper()
	Fatalf(string, ...any)
	Skipf(string, ...any)
}, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	if IntegrationRequired() {
		t.Fatalf("required DynamoDB integration unavailable: %s", msg)
	}
	t.Skipf("DynamoDB Local via Testcontainers unavailable (set %s=1 to require): %s", EnvRequireIntegration, msg)
}
