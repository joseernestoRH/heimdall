package http

import (
	"math"
	"testing"
	"time"
)

func TestDurationFromSeconds(t *testing.T) {
	got, err := durationFromSeconds(30, "intervalSeconds")
	if err != nil {
		t.Fatalf("durationFromSeconds: %v", err)
	}
	if got != 30*time.Second {
		t.Fatalf("got %v", got)
	}

	if _, err := durationFromSeconds(-1, "intervalSeconds"); err == nil {
		t.Fatal("expected negative rejection")
	}
	if _, err := durationFromSeconds(math.MaxInt64, "intervalSeconds"); err == nil {
		t.Fatal("expected overflow rejection")
	}
	if _, err := durationFromSeconds(maxDurationSeconds+1, "timeoutSeconds"); err == nil {
		t.Fatal("expected max+1 rejection")
	}
	if _, err := durationFromSeconds(maxDurationSeconds, "timeoutSeconds"); err != nil {
		t.Fatalf("max seconds should be accepted: %v", err)
	}
}
