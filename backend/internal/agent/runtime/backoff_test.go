package runtime

import (
	"crypto/x509"
	"testing"
	"time"
)

func TestBackoffGrowsAndCaps(t *testing.T) {
	t.Parallel()
	var b Backoff
	var got []time.Duration
	for i := 0; i < 7; i++ {
		got = append(got, b.Next(0.5))
	}
	want := []time.Duration{
		time.Second,
		2 * time.Second,
		4 * time.Second,
		8 * time.Second,
		16 * time.Second,
		30 * time.Second,
		30 * time.Second,
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("step %d = %s want %s", i, got[i], want[i])
		}
	}
}

func TestBackoffStaysInBounds(t *testing.T) {
	t.Parallel()
	var b Backoff
	for _, jitter := range []float64{-1, 0, 0.25, 1, 2} {
		delay := b.Next(jitter)
		if delay < MinBackoff || delay > MaxBackoff {
			t.Fatalf("jitter %v delay %s", jitter, delay)
		}
	}
}

func TestAfterReconnectResetsHealthySession(t *testing.T) {
	t.Parallel()
	var b Backoff
	if d := b.Next(0.5); d != time.Second {
		t.Fatalf("first = %s", d)
	}
	if d := b.Next(0.5); d != 2*time.Second {
		t.Fatalf("second = %s", d)
	}
	if d := AfterReconnect(&b, true, 0.5); d != time.Second {
		t.Fatalf("after healthy = %s", d)
	}
	if d := AfterReconnect(&b, false, 0.5); d != 2*time.Second {
		t.Fatalf("after unhealthy = %s", d)
	}
}

func TestShouldRenewAtThreshold(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cert := &x509.Certificate{NotBefore: start, NotAfter: start.Add(24 * time.Hour)}
	if ShouldRenew(cert, 0.66, start.Add(15*time.Hour)) {
		t.Fatal("15h is before 66 percent of 24h")
	}
	if !ShouldRenew(cert, 0.66, start.Add(16*time.Hour)) {
		t.Fatal("16h is after 66 percent of 24h")
	}
	if ShouldRenew(nil, 0.66, start) {
		t.Fatal("nil certificate")
	}
	expired := &x509.Certificate{NotBefore: start, NotAfter: start}
	if !ShouldRenew(expired, 0.66, start) {
		t.Fatal("zero lifetime renews")
	}
}
