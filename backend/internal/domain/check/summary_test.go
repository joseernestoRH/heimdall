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
	if l.MinMs != 100 || l.MaxMs != 300 || l.P50Ms != 200 || l.P95Ms != 300 || l.AvgMs != 200 {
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
	if s.Latency.P50Ms != 100 || s.Latency.P95Ms != 190 {
		t.Fatalf("p50=%d p95=%d", s.Latency.P50Ms, s.Latency.P95Ms)
	}
}

func TestCurrentStatus(t *testing.T) {
	newestFirst := []check.Record{
		rec(t, 3*time.Minute, unhealthy(check.ReasonCanceled)),
		rec(t, 2*time.Minute, unhealthy(check.ReasonTimeout)),
		rec(t, time.Minute, healthy(5)),
	}
	tests := []struct {
		name    string
		enabled bool
		recs    []check.Record
		want    check.Status
		latest  bool
	}{
		{"pending when no checks", true, nil, check.StatusPending, false},
		{"pending when only canceled", true, newestFirst[:1], check.StatusPending, false},
		{"latest eligible skips canceled", true, newestFirst, check.StatusUnhealthy, true},
		{"healthy", true, newestFirst[2:], check.StatusHealthy, true},
		{"paused overrides history", false, newestFirst, check.StatusPaused, true},
		{"paused without history", false, nil, check.StatusPaused, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, latest := check.CurrentStatus(tc.enabled, tc.recs)
			if got != tc.want {
				t.Fatalf("status=%q want %q", got, tc.want)
			}
			if (latest != nil) != tc.latest {
				t.Fatalf("latest=%v want present=%v", latest, tc.latest)
			}
		})
	}
}
