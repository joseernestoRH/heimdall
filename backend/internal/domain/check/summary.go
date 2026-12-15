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

// LatencyStats summarizes probe durations in milliseconds.
type LatencyStats struct {
	MinMs int64
	AvgMs float64
	P50Ms int64
	P95Ms int64
	MaxMs int64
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
	durations := make([]int64, 0, len(records))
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
			durations = append(durations, r.Duration.Milliseconds())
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

// CurrentStatus derives status from enablement and newest-first records.
// Disabled monitors are paused regardless of history; otherwise the newest
// eligible record decides; no eligible record means pending.
func CurrentStatus(enabled bool, newestFirst []Record) (Status, *Record) {
	var latest *Record
	for i := range newestFirst {
		if IsEligible(newestFirst[i]) {
			r := newestFirst[i]
			latest = &r
			break
		}
	}
	if !enabled {
		return StatusPaused, latest
	}
	if latest == nil {
		return StatusPending, nil
	}
	if latest.Outcome == OutcomeHealthy {
		return StatusHealthy, latest
	}
	return StatusUnhealthy, latest
}

func latencyStats(ms []int64) *LatencyStats {
	sorted := append([]int64(nil), ms...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	var sum int64
	for _, v := range sorted {
		sum += v
	}
	return &LatencyStats{
		MinMs: sorted[0],
		AvgMs: float64(sum) / float64(len(sorted)),
		P50Ms: nearestRank(sorted, 50),
		P95Ms: nearestRank(sorted, 95),
		MaxMs: sorted[len(sorted)-1],
	}
}

// nearestRank returns the p-th percentile of an ascending slice (nearest-rank method).
func nearestRank(sorted []int64, p float64) int64 {
	rank := int(math.Ceil(p / 100 * float64(len(sorted))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(sorted) {
		rank = len(sorted)
	}
	return sorted[rank-1]
}
