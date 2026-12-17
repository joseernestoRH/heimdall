package check_test

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

var base = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func rec(t *testing.T, offset time.Duration, res check.Result) check.Record {
	t.Helper()
	r, err := check.NewRecord("m1", base.Add(offset), res, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func healthy(ms int) check.Result {
	return check.Healthy(200, time.Duration(ms)*time.Millisecond, base)
}

func unhealthy(reason check.FailureReason) check.Result {
	return check.Unhealthy(reason, nil, 10*time.Millisecond, base)
}

func window() check.Window {
	return check.Window{From: base, To: base.Add(time.Hour)}
}

func TestSummarize_EmptyIsUndefinedNotHundredPercent(t *testing.T) {
	s := check.Summarize(nil, window())
	if s.UptimeRatio != nil {
		t.Fatalf("uptime=%v want nil", *s.UptimeRatio)
	}
	if s.Latency != nil {
		t.Fatalf("latency=%+v want nil", s.Latency)
	}
	if s.Eligible != 0 || s.Excluded != 0 {
		t.Fatalf("counts=%+v", s)
	}
}

func TestSummarize_OnlyCanceledIsUndefined(t *testing.T) {
	recs := []check.Record{
		rec(t, time.Minute, unhealthy(check.ReasonCanceled)),
		rec(t, 2*time.Minute, unhealthy(check.ReasonCanceled)),
	}
	s := check.Summarize(recs, window())
	if s.UptimeRatio != nil {
		t.Fatalf("uptime=%v want nil", *s.UptimeRatio)
	}
	if s.Excluded != 2 || s.Eligible != 0 {
		t.Fatalf("counts=%+v", s)
	}
}

func TestSummarize_OnlyMissingObservationsIsUndefined(t *testing.T) {
	missing := rec(t, time.Minute, check.Result{
		Outcome: check.OutcomeUnknown, FailureReason: check.ReasonLeaseExpired, CheckedAt: base,
	})
	s := check.Summarize([]check.Record{missing}, window())
	if s.Eligible != 0 || s.Excluded != 1 || s.UptimeRatio != nil || s.Latency != nil {
		t.Fatalf("missing observation contributed health data: %+v", s)
	}
}

func TestSummarize_DenominatorOnlyEligibleSamples(t *testing.T) {
	// Gap between 10m and 50m (paused/missing) contributes nothing.
	recs := []check.Record{
		rec(t, 0, healthy(100)),
		rec(t, 5*time.Minute, healthy(300)),
		rec(t, 10*time.Minute, unhealthy(check.ReasonTimeout)),
		rec(t, 50*time.Minute, unhealthy(check.ReasonCanceled)),
		rec(t, 55*time.Minute, healthy(200)),
		rec(t, 2*time.Hour, unhealthy(check.ReasonHTTP5xx)), // outside window
		rec(t, -time.Minute, healthy(1)),                    // outside window
	}
	s := check.Summarize(recs, window())
	if s.Eligible != 4 || s.Healthy != 3 || s.Unhealthy != 1 || s.Excluded != 1 {
		t.Fatalf("counts=%+v", s)
	}
	if s.UptimeRatio == nil || *s.UptimeRatio != 0.75 {
		t.Fatalf("uptime=%v want 0.75", s.UptimeRatio)
	}
	if s.Latency == nil {
		t.Fatal("latency nil")
	}
	l := *s.Latency
	ms := time.Millisecond
	if l.Min != 100*ms || l.Max != 300*ms || l.P50 != 200*ms || l.P95 != 300*ms || l.P99 != 300*ms || l.Avg != 200*ms {
		t.Fatalf("latency=%+v", l)
	}
}

func TestSummarize_WindowBoundsInclusive(t *testing.T) {
	recs := []check.Record{
		rec(t, 0, healthy(10)),
		rec(t, time.Hour, unhealthy(check.ReasonDNS)),
	}
	s := check.Summarize(recs, window())
	if s.Eligible != 2 {
		t.Fatalf("eligible=%d want 2 (inclusive bounds)", s.Eligible)
	}
}

func TestSummarize_AllUnhealthyHasNoLatency(t *testing.T) {
	recs := []check.Record{rec(t, 0, unhealthy(check.ReasonConnect))}
	s := check.Summarize(recs, window())
	if s.UptimeRatio == nil || *s.UptimeRatio != 0 {
		t.Fatalf("uptime=%v want 0", s.UptimeRatio)
	}
	if s.Latency != nil {
		t.Fatalf("latency=%+v want nil", s.Latency)
	}
}

func TestNearestRankPercentiles(t *testing.T) {
	var recs []check.Record
	for i := 1; i <= 20; i++ {
		recs = append(recs, rec(t, time.Duration(i)*time.Second, healthy(i*10)))
	}
	s := check.Summarize(recs, window())
	if s.Latency.P50 != 100*time.Millisecond || s.Latency.P95 != 190*time.Millisecond || s.Latency.P99 != 200*time.Millisecond {
		t.Fatalf("p50=%v p95=%v p99=%v", s.Latency.P50, s.Latency.P95, s.Latency.P99)
	}
}

func TestNearestRankP99Accuracy(t *testing.T) {
	// 1..1000 ms (shuffled insertion order): nearest-rank p99 = ceil(0.99*1000) = 990th.
	var recs []check.Record
	for i := 0; i < 1000; i++ {
		ms := (i*37)%1000 + 1
		recs = append(recs, rec(t, time.Duration(i)*time.Millisecond, healthy(ms)))
	}
	s := check.Summarize(recs, check.Window{From: base, To: base.Add(time.Minute)})
	l := s.Latency
	if l.P50 != 500*time.Millisecond || l.P95 != 950*time.Millisecond || l.P99 != 990*time.Millisecond {
		t.Fatalf("p50=%v p95=%v p99=%v", l.P50, l.P95, l.P99)
	}
	if l.Min != time.Millisecond || l.Max != 1000*time.Millisecond || l.Avg != 500500*time.Microsecond {
		t.Fatalf("min=%v max=%v avg=%v", l.Min, l.Max, l.Avg)
	}
}

func TestLatencyKeepsSubMillisecondPrecision(t *testing.T) {
	recs := []check.Record{
		rec(t, 0, check.Healthy(200, 1500*time.Microsecond, base)),
		rec(t, time.Second, check.Healthy(200, 2*time.Millisecond, base)),
	}
	l := check.Summarize(recs, window()).Latency
	if l.Min != 1500*time.Microsecond || l.Avg != 1750*time.Microsecond || l.P99 != 2*time.Millisecond {
		t.Fatalf("latency=%+v", l)
	}
}

func TestResolveStatus(t *testing.T) {
	h := rec(t, time.Minute, healthy(5))
	u := rec(t, time.Minute, unhealthy(check.ReasonTimeout))
	gap := rec(t, time.Minute, check.Result{Outcome: check.OutcomeUnknown, FailureReason: check.ReasonAgentOffline, CheckedAt: base})
	tests := []struct {
		name     string
		enabled  bool
		latest   *check.Record
		complete bool
		want     check.Status
	}{
		{"pending only after complete search", true, nil, true, check.StatusPending},
		{"unknown when search incomplete", true, nil, false, check.StatusUnknown},
		{"healthy", true, &h, false, check.StatusHealthy},
		{"unhealthy", true, &u, true, check.StatusUnhealthy},
		{"missing observation", true, &gap, true, check.StatusUnknown},
		{"paused overrides missing observation", false, &gap, false, check.StatusPaused},
		{"paused overrides history", false, &u, true, check.StatusPaused},
		{"paused overrides incomplete search", false, nil, false, check.StatusPaused},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := check.ResolveStatus(tc.enabled, tc.latest, tc.complete); got != tc.want {
				t.Fatalf("status=%q want %q", got, tc.want)
			}
		})
	}
}
