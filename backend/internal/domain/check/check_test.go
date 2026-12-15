package check_test

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

func TestHealthyAndUnhealthyHelpers(t *testing.T) {
	at := time.Date(2026, 12, 14, 20, 0, 0, 0, time.UTC)
	h := check.Healthy(200, time.Millisecond, at)
	if h.Outcome != check.OutcomeHealthy || h.FailureReason != "" || h.StatusCode == nil || *h.StatusCode != 200 {
		t.Fatalf("healthy = %#v", h)
	}

	code := 500
	u := check.Unhealthy(check.ReasonHTTP5xx, &code, 2*time.Millisecond, at)
	if u.Outcome != check.OutcomeUnhealthy || u.FailureReason != check.ReasonHTTP5xx {
		t.Fatalf("unhealthy = %#v", u)
	}
}
