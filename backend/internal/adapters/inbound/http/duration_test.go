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

func TestNestedTimeoutRejectsOverflowAndHonorsBudget(t *testing.T) {
	if _, err := nestedTimeout(-1, 5*time.Second, "probe.tcp.timeoutSeconds"); err == nil {
		t.Fatal("expected negative nested timeout rejection")
	}
	if _, err := nestedTimeout(maxDurationSeconds+1, 5*time.Second, "probe.tcp.timeoutSeconds"); err == nil {
		t.Fatal("expected overflow nested timeout rejection")
	}
	if _, err := nestedTimeout(6, 5*time.Second, "probe.tcp.timeoutSeconds"); err == nil {
		t.Fatal("expected nested timeout above monitor budget rejection")
	}
	got, err := nestedTimeout(0, 7*time.Second, "probe.tcp.timeoutSeconds")
	if err != nil || got != 7*time.Second {
		t.Fatalf("omitted nested timeout=%v err=%v", got, err)
	}
}
