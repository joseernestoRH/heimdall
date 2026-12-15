package check

import (
	"math"
	"sort"
	"time"
)

// Status is the derived current state of a monitor.
type Status string

const (
	StatusPending   Status = "pending"
	StatusPaused    Status = "paused"
	StatusHealthy   Status = "healthy"
	StatusUnhealthy Status = "unhealthy"
	// StatusUnknown means the bounded status search ended before finding an
	// eligible check or confirming that none exists.
	StatusUnknown Status = "unknown"
)

// Window is an inclusive UTC interval over ScheduledAt.
type Window struct {
	From time.Time
	To   time.Time
}

// Contains reports whether t falls within the inclusive window.
func (w Window) Contains(t time.Time) bool {
	return !t.Before(w.From) && !t.After(w.To)
}

// LatencyStats summarizes probe durations at full stored precision.
// Percentiles use the nearest-rank method (always an observed sample).
type LatencyStats struct {
	Min time.Duration
	Avg time.Duration
	P50 time.Duration
	P95 time.Duration
	P99 time.Duration
	Max time.Duration
}

// Summary is the windowed uptime/latency calculation over persisted checks.
//
// Eligible samples are completed checks in the window excluding canceled ones
// (process shutdown, not target health). Paused or missing intervals produce no
// samples and are therefore never part of the denominator. UptimeRatio and
// Latency are nil when there is nothing to compute from — never a default 100%.
type Summary struct {
	Window      Window
	Eligible    int
	Healthy     int
	Unhealthy   int
	Excluded    int
	UptimeRatio *float64
	Latency     *LatencyStats // healthy samples only
}

// IsEligible reports whether a record counts toward uptime and status.
func IsEligible(r Record) bool {
	if r.FailureReason == ReasonCanceled {
		return false
	}
	return r.Outcome == OutcomeHealthy || r.Outcome == OutcomeUnhealthy
}

// Summarize computes uptime and latency for records within w.
// Records outside w are ignored; input order does not matter.
func Summarize(records []Record, w Window) Summary {
	s := Summary{Window: Window{From: w.From.UTC(), To: w.To.UTC()}}
	durations := make([]time.Duration, 0, len(records))
	for _, r := range records {
		if !s.Window.Contains(r.ScheduledAt.UTC()) {
			continue
		}
		if !IsEligible(r) {
			s.Excluded++
			continue
		}
		s.Eligible++
		if r.Outcome == OutcomeHealthy {
			s.Healthy++
			durations = append(durations, r.Duration)
		} else {
			s.Unhealthy++
		}
	}
	if s.Eligible > 0 {
		ratio := float64(s.Healthy) / float64(s.Eligible)
		s.UptimeRatio = &ratio
	}
	if len(durations) > 0 {
		s.Latency = latencyStats(durations)
	}
	return s
}

// ResolveStatus derives the current status.
//
// latestEligible is the newest eligible record found by a newest-first search
// (nil if none was found); searchComplete reports whether that search covered
// the whole retained history. Disabled monitors are paused regardless of
// history. A found record decides healthy/unhealthy. Pending requires a
// complete search with no eligible record; an incomplete search with nothing
// found is unknown — never pending merely because a budget ran out.
func ResolveStatus(enabled bool, latestEligible *Record, searchComplete bool) Status {
	switch {
	case !enabled:
		return StatusPaused
	case latestEligible != nil && latestEligible.Outcome == OutcomeHealthy:
		return StatusHealthy
	case latestEligible != nil:
		return StatusUnhealthy
	case searchComplete:
		return StatusPending
	default:
		return StatusUnknown
	}
}

func latencyStats(durations []time.Duration) *LatencyStats {
	sorted := append([]time.Duration(nil), durations...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var sum time.Duration
	for _, v := range sorted {
		sum += v
	}
	return &LatencyStats{
		Min: sorted[0],
		Avg: sum / time.Duration(len(sorted)),
		P50: nearestRank(sorted, 50),
		P95: nearestRank(sorted, 95),
		P99: nearestRank(sorted, 99),
		Max: sorted[len(sorted)-1],
	}
}

// nearestRank returns the p-th percentile of an ascending slice (nearest-rank method).
func nearestRank(sorted []time.Duration, p float64) time.Duration {
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}
