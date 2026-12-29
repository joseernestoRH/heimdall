package apm

import (
	"cmp"
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"
)

var (
	t0     = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	window = Window{From: t0, To: t0.Add(time.Minute)}
	bounds = []float64{0.1, 0.2, 0.5, 1}
)

func at(seconds int) time.Time { return t0.Add(time.Duration(seconds) * time.Second) }

func series(id, status string) Series {
	return Series{
		ID: id, SourceID: id, Metric: "http.server.request.duration", Type: TypeHistogram, Unit: "s", Points: 1,
		Service:    Service{Name: "checkout"},
		Attributes: map[string]string{"http.request.method": "GET", "http.route": "/a", "http.response.status_code": status},
	}
}

func point(id string, temporality Temporality, start, end int, counts ...uint64) Point {
	var total uint64
	for _, c := range counts {
		total += c
	}
	return Point{SeriesID: id, Start: at(start), Time: at(end), Temporality: temporality, Count: total, Bounds: bounds, Counts: counts, State: PointOK}
}

func run(w Window, list []Series, points ...Point) *Accumulator {
	acc := NewAccumulator(w, list, func(Series) (string, bool) { return "", true })
	for _, p := range points {
		acc.Add(p)
	}
	acc.Close()
	return acc
}

func summaryOf(list []Series, points ...Point) Summary {
	return run(window, list, points...).Summary("")
}

func want(t *testing.T, name string, got Value, status Status, value float64, reason string) {
	t.Helper()
	if got.Status != status || got.Reason != reason {
		t.Fatalf("%s=%+v want status=%s reason=%q", name, got, status, reason)
	}
	if status == StatusUnknown {
		if got.Value != nil {
			t.Fatalf("%s: unknown must carry no value, got %v", name, *got.Value)
		}
		return
	}
	if got.Value == nil || math.Abs(*got.Value-value) > 1e-9 {
		t.Fatalf("%s=%v want %v", name, got.Value, value)
	}
}

// US1.1
func TestAccumulatorREDAcrossTwoInstances(t *testing.T) {
	list := []Series{series("a200", "200"), series("a500", "500"), series("b200", "200"), series("b500", "500")}
	got := summaryOf(list,
		point("a200", Delta, 0, 30, 85, 43, 10, 5, 0),
		point("a500", Delta, 0, 30, 5, 2, 0, 0, 0),
		point("b200", Delta, 0, 30, 57, 43, 28, 10, 4),
		point("b500", Delta, 0, 30, 3, 2, 2, 0, 1),
	)
	want(t, "requests", got.Requests, StatusOK, 300, "")
	want(t, "errors", got.Errors, StatusOK, 15, "")
	want(t, "rate", got.Rate, StatusOK, 5, "")
	want(t, "errorRatio", got.ErrorRatio, StatusOK, 0.05, "")
	want(t, "p50", got.P50, StatusOK, 0.1, "")
	want(t, "p95", got.P95, StatusOK, 0.5+0.5*5.0/15.0, "")
	want(t, "p99", got.P99, StatusOK, 1, "")
	if !got.P99.AtLeast || got.P95.AtLeast {
		t.Fatalf("only the overflow bucket is at least: p95=%+v p99=%+v", got.P95, got.P99)
	}
}

// US1.2: the combined p95 is not the average of the instance p95 values.
func TestAccumulatorPercentileUsesCombinedDistribution(t *testing.T) {
	list := []Series{series("a", "200"), series("b", "200")}
	got := summaryOf(list, point("a", Delta, 0, 30, 100, 0, 0, 0, 0), point("b", Delta, 0, 30, 0, 0, 0, 100, 0))
	want(t, "p95", got.P95, StatusOK, 0.95, "")
}

// US1.3
func TestAccumulatorIncompatibleBoundariesKeepRate(t *testing.T) {
	list := []Series{series("a", "200"), series("b", "200")}
	other := point("b", Delta, 0, 30, 10, 0)
	other.Bounds = []float64{5}
	got := summaryOf(list, point("a", Delta, 0, 30, 10, 0, 0, 0, 0), other)
	want(t, "p95", got.P95, StatusUnknown, 0, ReasonIncompatibleBuckets)
	want(t, "rate", got.Rate, StatusOK, 20.0/60.0, "")
}

// US1.4
func TestAccumulatorEmptyWindowIsUnknown(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")}, point("a", Delta, -120, -90, 10, 0, 0, 0, 0))
	for name, v := range map[string]Value{"requests": got.Requests, "rate": got.Rate, "errorRatio": got.ErrorRatio, "p95": got.P95} {
		want(t, name, v, StatusUnknown, 0, ReasonNoData)
	}
}

// US1.5
func TestAccumulatorIdleSeriesHasZeroRate(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, 0, 10, 0, 0, 0, 0),
		point("a", Cumulative, -600, 30, 10, 0, 0, 0, 0))
	want(t, "rate", got.Rate, StatusOK, 0, "")
	want(t, "errorRatio", got.ErrorRatio, StatusUnknown, 0, ReasonNoRequests)
	want(t, "p95", got.P95, StatusUnknown, 0, ReasonNoRequests)
}

// US1.6
func TestAccumulatorCumulativeResetAddsNothingNegativeOrTwice(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, -10, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 20, 130, 0, 0, 0, 0),
		point("a", Cumulative, 25, 40, 7, 0, 0, 0, 0),
		point("a", Cumulative, 25, 55, 12, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 42, "")
}

func TestAccumulatorCumulativeWithoutBaselineIsUnknown(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")}, point("a", Cumulative, -600, 30, 500, 0, 0, 0, 0))
	want(t, "rate", got.Rate, StatusUnknown, 0, ReasonMissingBaseline)
	got = summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, 20, 500, 0, 0, 0, 0),
		point("a", Cumulative, -600, 50, 530, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusPartial, 30, ReasonMissingBaseline)
}

func TestAccumulatorBaselineOlderThanLookbackIsIgnored(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -900, -600, 100, 0, 0, 0, 0),
		point("a", Cumulative, -900, 30, 160, 0, 0, 0, 0))
	want(t, "rate", got.Rate, StatusUnknown, 0, ReasonMissingBaseline)
}

// US1.7
func TestAccumulatorDuplicatePointsCountOnce(t *testing.T) {
	delta := point("a", Delta, 0, 30, 10, 0, 0, 0, 0)
	got := summaryOf([]Series{series("a", "200")}, delta, delta)
	want(t, "requests", got.Requests, StatusOK, 10, "")

	got = summaryOf([]Series{series("a", "200")}, delta, point("a", Delta, 0, 30, 12, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusPartial, 12, ReasonAmbiguousSeries)
}

func TestAccumulatorOverlappingDeltaIsPartial(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Delta, 0, 30, 10, 0, 0, 0, 0),
		point("a", Delta, 10, 40, 10, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusPartial, 20, ReasonAmbiguousSeries)
}

// US1.15: replicas without an instance id share one series.
func TestAccumulatorInterleavedReplicasNeverOvercount(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, -5, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 10, 10, 0, 0, 0, 0),
		point("a", Cumulative, -600, 20, 110, 0, 0, 0, 0),
		point("a", Cumulative, -600, 30, 20, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusPartial, 100, ReasonAmbiguousSeries)

	// Different start times separate the streams, so both are counted.
	got = summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, 1, 10, 10, 0, 0, 0, 0),
		point("a", Cumulative, 1, 30, 15, 0, 0, 0, 0),
		point("a", Cumulative, 2, 11, 100, 0, 0, 0, 0),
		point("a", Cumulative, 2, 31, 110, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 125, "")
}

// US1.17: a drop before the window does not discard later increases.
func TestAccumulatorDropBeforeWindowKeepsLaterIncrease(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, -30, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, -5, 10, 0, 0, 0, 0),
		point("a", Cumulative, -600, 30, 40, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 30, "")
}

// US1.15 and US1.17: the drop interval adds nothing and a later increase recovers.
func TestAccumulatorDropIntervalIsUnknownAndLaterIncreaseRecovers(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, -10, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 20, 120, 0, 0, 0, 0),
		point("a", Cumulative, -600, 40, 5, 0, 0, 0, 0),
		point("a", Cumulative, -600, 50, 15, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusPartial, 30, ReasonAmbiguousSeries)
	if got.Rate.Value == nil || *got.Rate.Value < 0 {
		t.Fatalf("rate=%+v", got.Rate)
	}

	w := Window{From: t0, To: at(60), Step: 30 * time.Second}
	steps := run(w, []Series{series("a", "200")},
		point("a", Cumulative, -600, -10, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 20, 120, 0, 0, 0, 0),
		point("a", Cumulative, -600, 40, 5, 0, 0, 0, 0),
		point("a", Cumulative, -600, 50, 15, 0, 0, 0, 0)).Steps("")
	if len(steps) != 2 {
		t.Fatalf("steps=%d", len(steps))
	}
	want(t, "first step", steps[0].Rate, StatusOK, 20.0/30.0, "")
	want(t, "drop step", steps[1].Rate, StatusPartial, 10.0/30.0, ReasonAmbiguousSeries)
}

func TestAccumulatorDropWithoutRecoveryIsUnknown(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, -10, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 30, 10, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusUnknown, 0, ReasonAmbiguousSeries)
}

// A later point with the same count does not turn an uncounted drop into a zero rate.
func TestAccumulatorDropThenEqualCountStaysUnknown(t *testing.T) {
	points := []Point{
		point("a", Cumulative, -600, -10, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 20, 10, 0, 0, 0, 0),
		point("a", Cumulative, -600, 50, 10, 0, 0, 0, 0),
	}
	got := summaryOf([]Series{series("a", "200")}, points...)
	want(t, "requests", got.Requests, StatusUnknown, 0, ReasonAmbiguousSeries)
	want(t, "rate", got.Rate, StatusUnknown, 0, ReasonAmbiguousSeries)

	w := Window{From: t0, To: at(60), Step: 30 * time.Second}
	steps := run(w, []Series{series("a", "200")}, points...).Steps("")
	if len(steps) != 2 {
		t.Fatalf("steps=%d", len(steps))
	}
	want(t, "drop step", steps[0].Rate, StatusUnknown, 0, ReasonAmbiguousSeries)
	want(t, "equal step", steps[1].Rate, StatusUnknown, 0, ReasonAmbiguousSeries)
}

// A verified idle series is a zero rate, not an unknown window.
func TestAccumulatorVerifiedIdleIsNotUnknown(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, 0, 10, 0, 0, 0, 0),
		point("a", Cumulative, -600, 30, 10, 0, 0, 0, 0))
	want(t, "rate", got.Rate, StatusOK, 0, "")
	want(t, "errorRatio", got.ErrorRatio, StatusUnknown, 0, ReasonNoRequests)
}

func TestAccumulatorBucketDropKeepsRequestsAndUnknownLatency(t *testing.T) {
	prev := point("a", Cumulative, -600, -10, 10, 0, 0, 0, 0)
	next := point("a", Cumulative, -600, 30, 4, 8, 0, 0, 0)
	got := summaryOf([]Series{series("a", "200")}, prev, next)
	want(t, "requests", got.Requests, StatusOK, 2, "")
	want(t, "p95", got.P95, StatusUnknown, 0, ReasonIncompatibleBuckets)
}

func TestAccumulatorCumulativeWithoutStartTimeIsPartial(t *testing.T) {
	first := point("a", Cumulative, 0, -5, 10, 0, 0, 0, 0)
	second := point("a", Cumulative, 0, 30, 15, 0, 0, 0, 0)
	first.Start, second.Start = time.Time{}, time.Time{}
	got := summaryOf([]Series{series("a", "200")}, first, second)
	want(t, "requests", got.Requests, StatusPartial, 5, ReasonAmbiguousSeries)
}

// US1.8
func TestAccumulatorInvalidDistributionKeepsCount(t *testing.T) {
	bad := point("a", Delta, 0, 30, 10, 0, 0, 0, 0)
	bad.State, bad.Bounds, bad.Counts = PointInvalid, nil, nil
	got := summaryOf([]Series{series("a", "200")}, bad)
	want(t, "requests", got.Requests, StatusPartial, 10, ReasonInvalidPoints)
	want(t, "p95", got.P95, StatusUnknown, 0, ReasonInvalidPoints)

	got = summaryOf([]Series{series("a", "200"), series("b", "200")}, bad, point("b", Delta, 0, 30, 10, 0, 0, 0, 0))
	want(t, "p95", got.P95, StatusPartial, 0.095, ReasonInvalidPoints)
}

func TestAccumulatorUnsupportedTypeAndUnit(t *testing.T) {
	exponential := series("a", "200")
	exponential.Type = TypeExponentialHistogram
	got := summaryOf([]Series{exponential})
	want(t, "rate", got.Rate, StatusUnknown, 0, ReasonUnsupportedType)

	odd := series("a", "200")
	odd.Unit = "min"
	got = summaryOf([]Series{odd}, point("a", Delta, 0, 30, 10, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 10, "")
	want(t, "p95", got.P95, StatusUnknown, 0, ReasonUnsupportedUnit)
}

func TestAccumulatorMissingStatusMakesRatioPartial(t *testing.T) {
	s := series("a", "200")
	delete(s.Attributes, "http.response.status_code")
	got := summaryOf([]Series{s}, point("a", Delta, 0, 30, 10, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 10, "")
	want(t, "errorRatio", got.ErrorRatio, StatusPartial, 0, ReasonMissingStatus)
}

// US1.13: old and stable names describe the same requests.
func TestAccumulatorStableNameWinsPerInstanceAndProtocol(t *testing.T) {
	stable := series("new", "200")
	old := series("old", "200")
	old.Metric, old.Unit, old.SourceID = "http.server.duration", "ms", "new"
	otherOld := series("other", "200")
	otherOld.Metric, otherOld.Unit = "http.server.duration", "ms"
	ms := func(p Point) Point { p.Bounds = []float64{100, 200, 500, 1000}; return p }

	got := summaryOf([]Series{stable, old, otherOld},
		point("new", Delta, 0, 30, 10, 0, 0, 0, 0),
		ms(point("old", Delta, 0, 30, 10, 0, 0, 0, 0)),
		ms(point("other", Delta, 0, 30, 5, 0, 0, 0, 0)))
	want(t, "requests", got.Requests, StatusOK, 15, "")
	// Milliseconds are converted, so identical boundaries stay compatible.
	want(t, "p50", got.P50, StatusOK, 0.05, "")
}

func TestAccumulatorSteps(t *testing.T) {
	w := Window{From: t0, To: at(60), Step: 30 * time.Second}
	acc := run(w, []Series{series("a", "500")}, point("a", Delta, 0, 30, 60, 0, 0, 0, 0))
	steps := acc.Steps("")
	if len(steps) != 2 || !steps[0].At.Equal(at(30)) || !steps[1].At.Equal(at(60)) {
		t.Fatalf("steps=%+v", steps)
	}
	want(t, "rate", steps[0].Rate, StatusOK, 2, "")
	want(t, "errorRatio", steps[0].ErrorRatio, StatusOK, 1, "")
	want(t, "empty step", steps[1].Rate, StatusUnknown, 0, ReasonNoData)
	if !acc.LastSample().Equal(at(30)) {
		t.Fatalf("last sample=%s", acc.LastSample())
	}
}

// FR-003: a step shorter than the export interval would double the rate.
func TestAccumulatorStepsAreNotShorterThanTheExportInterval(t *testing.T) {
	w := Window{From: t0, To: at(600), Step: 30 * time.Second}
	list := []Series{series("a", "200"), series("b", "200")}
	for _, temporality := range []Temporality{Delta, Cumulative} {
		var points []Point
		// Two instances export every 60 s, half an interval apart, with jitter.
		for i, id := range []string{"a", "b"} {
			for n := -1; n < 10; n++ {
				end := 15 + 30*i + 60*n
				p := point(id, temporality, end-60, end, 300, 0, 0, 0, 0)
				if temporality == Cumulative {
					p = point(id, temporality, -600, end, uint64(300*(n+2)), 0, 0, 0, 0)
				}
				jitter := func(n int) time.Duration { return time.Duration(n&1) * 2 * time.Millisecond }
				p.Time = p.Time.Add(jitter(n))
				if temporality == Delta {
					p.Start = p.Start.Add(jitter(n - 1))
				}
				points = append(points, p)
			}
		}
		steps := run(w, list, points...).Steps("")
		if len(steps) != 10 || !steps[0].At.Equal(at(60)) || !steps[9].At.Equal(at(600)) {
			t.Fatalf("%s steps=%d first=%v", temporality, len(steps), steps[0].At)
		}
		for _, step := range steps {
			want(t, string(temporality)+" rate", step.Rate, StatusOK, 10, "")
		}
	}
}

// A single short flush must not cancel the widening of a slow exporter.
func TestAccumulatorOneFlushKeepsTheExportInterval(t *testing.T) {
	w := Window{From: t0, To: at(600), Step: 30 * time.Second}
	var points []Point
	for end := 15; end <= 600; end += 60 {
		points = append(points, point("a", Delta, end-60, end, 600, 0, 0, 0, 0))
		if end == 255 {
			points = append(points, point("a", Delta, 255, 260, 50, 0, 0, 0, 0))
			points = append(points, point("a", Delta, 260, 315, 550, 0, 0, 0, 0))
			end += 60
		}
	}
	steps := run(w, []Series{series("a", "200")}, points...).Steps("")
	if len(steps) != 10 {
		t.Fatalf("steps=%d", len(steps))
	}
	for _, step := range steps {
		if step.Rate.Status == StatusUnknown {
			continue
		}
		if step.Rate.Value == nil || *step.Rate.Value > 12 {
			t.Fatalf("at=%s rate=%v status=%s", step.At, step.Rate.Value, step.Rate.Status)
		}
	}
}

// A delta point without a start time still has an export interval.
func TestAccumulatorDeltaWithoutStartUsesPointGaps(t *testing.T) {
	w := Window{From: t0, To: at(600), Step: 30 * time.Second}
	var points []Point
	for end := 15; end <= 600; end += 60 {
		p := point("a", Delta, end-60, end, 600, 0, 0, 0, 0)
		p.Start = time.Time{}
		points = append(points, p)
	}
	steps := run(w, []Series{series("a", "200")}, points...).Steps("")
	if len(steps) != 10 {
		t.Fatalf("steps=%d", len(steps))
	}
	for _, step := range steps {
		if step.Rate.Value != nil && *step.Rate.Value > 10 {
			t.Fatalf("rate=%v", *step.Rate.Value)
		}
	}
}

func stepRequests(w Window, steps []Step) float64 {
	var total float64
	prev := w.From
	for _, step := range steps {
		if step.Rate.Value != nil {
			total += *step.Rate.Value * step.At.Sub(prev).Seconds()
		}
		prev = step.At
	}
	return total
}

// A delta series without start times takes its interval from the gaps between points.
func TestAccumulatorDeltaSeriesWithoutStartKeepsChartRates(t *testing.T) {
	w := Window{From: t0, To: at(600), Step: 30 * time.Second}
	var points []Point
	for end := 60; end <= 600; end += 60 {
		p := point("a", Delta, 0, end, 600, 0, 0, 0, 0)
		p.Start = time.Time{}
		points = append(points, p)
	}
	steps := run(w, []Series{series("a", "200")}, points...).Steps("")
	if len(steps) != 10 {
		t.Fatalf("steps=%d", len(steps))
	}
	for _, step := range steps {
		want(t, "rate", step.Rate, StatusOK, 10, "")
	}

	// Another series with a known interval does not supply one.
	steps = run(w, []Series{series("a", "200"), series("b", "200")},
		points[0], point("b", Delta, 60, 120, 60, 0, 0, 0, 0)).Steps("")
	want(t, "lone point", steps[0].Rate, StatusUnknown, 0, ReasonMissingBaseline)
	want(t, "known interval", steps[1].Rate, StatusOK, 1, "")
}

// A first cumulative point that is only a baseline covers no counted interval.
func TestAccumulatorUncountedFirstPointKeepsChartSteps(t *testing.T) {
	w := Window{From: t0, To: at(3600), Step: 30 * time.Second}
	const day = -86400
	var healthy []Point
	for i, end := 0, 0; end <= 3600; i, end = i+1, end+60 {
		healthy = append(healthy, point("a", Cumulative, day, end, uint64(60*i), 0, 0, 0, 0))
	}
	for _, c := range []struct {
		name  string
		extra []Point
	}{
		{"one point", []Point{point("b", Cumulative, day, 1800, 5, 0, 0, 0, 0)}},
		{"two points", []Point{point("b", Cumulative, day, 1800, 5, 0, 0, 0, 0), point("b", Cumulative, day, 1860, 5, 0, 0, 0, 0)}},
		{"lookback", []Point{point("b", Cumulative, day, -60, 5, 0, 0, 0, 0), point("b", Cumulative, day, 0, 5, 0, 0, 0, 0)}},
	} {
		points := append(append([]Point{}, healthy...), c.extra...)
		steps := run(w, []Series{series("a", "200"), series("b", "500")}, points...).Steps("")
		if len(steps) != 60 {
			t.Fatalf("%s: steps=%d", c.name, len(steps))
		}
		want(t, c.name, steps[0].Rate, StatusOK, 1, "")
	}
}

// Chart rates follow the accumulation interval, including one sample and a long delta.
func TestAccumulatorChartRatesFollowTheAccumulationInterval(t *testing.T) {
	cumulative := Window{From: t0, To: at(60), Step: 30 * time.Second}
	acc := run(cumulative, []Series{series("a", "200")}, point("a", Cumulative, 0, 60, 300, 0, 0, 0, 0))
	want(t, "cumulative summary", acc.Summary("").Rate, StatusOK, 5, "")
	steps := acc.Steps("")
	if len(steps) != 1 {
		t.Fatalf("cumulative steps=%d", len(steps))
	}
	want(t, "cumulative step", steps[0].Rate, StatusOK, 5, "")
	if got := stepRequests(cumulative, steps); got != 300 {
		t.Fatalf("cumulative chart requests=%v", got)
	}

	long := Window{From: t0, To: at(360), Step: 30 * time.Second}
	acc = run(long, []Series{series("a", "200")}, point("a", Delta, 0, 360, 360, 0, 0, 0, 0))
	want(t, "long summary", acc.Summary("").Rate, StatusOK, 1, "")
	steps = acc.Steps("")
	if len(steps) != 1 {
		t.Fatalf("long steps=%d", len(steps))
	}
	want(t, "long step", steps[0].Rate, StatusOK, 1, "")
	if got := stepRequests(long, steps); got != 360 {
		t.Fatalf("long chart requests=%v", got)
	}

	missing := point("a", Delta, 0, 60, 300, 0, 0, 0, 0)
	missing.Start = time.Time{}
	acc = run(cumulative, []Series{series("a", "200")}, missing)
	want(t, "unknown interval summary", acc.Summary("").Rate, StatusOK, 5, "")
	steps = acc.Steps("")
	for _, step := range steps {
		if step.Rate.Status == StatusOK {
			t.Fatalf("unknown interval invented a step rate: %+v", step.Rate)
		}
	}

	intersect := run(Window{From: t0, To: at(60), Step: 30 * time.Second}, []Series{series("a", "200")},
		point("a", Cumulative, -600, -30, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 30, 160, 0, 0, 0, 0))
	want(t, "intersect summary", intersect.Summary("").Rate, StatusOK, 1, "")
	want(t, "intersect step", intersect.Steps("")[0].Rate, StatusOK, 1, "")

	restart := run(cumulative, []Series{series("a", "200")},
		point("a", Cumulative, -600, -10, 100, 0, 0, 0, 0),
		point("a", Cumulative, -600, 20, 130, 0, 0, 0, 0),
		point("a", Cumulative, 25, 40, 7, 0, 0, 0, 0),
		point("a", Cumulative, 25, 55, 12, 0, 0, 0, 0))
	want(t, "restart requests", restart.Summary("").Requests, StatusOK, 42, "")
	if got := stepRequests(cumulative, restart.Steps("")); got != 42 {
		t.Fatalf("restart chart requests=%v", got)
	}

	empty := summaryOf([]Series{series("a", "200")}, point("a", Delta, -120, -90, 10, 0, 0, 0, 0))
	want(t, "no data", empty.Rate, StatusUnknown, 0, ReasonNoData)
	idle := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, -600, 0, 10, 0, 0, 0, 0),
		point("a", Cumulative, -600, 30, 10, 0, 0, 0, 0))
	want(t, "verified zero", idle.Rate, StatusOK, 0, "")
}

// The last step of a widened chart must not be shorter than the export interval.
func TestAccumulatorLastStepIsNotShorterThanTheExportInterval(t *testing.T) {
	w := Window{From: t0, To: at(3600), Step: 30 * time.Second}
	var points []Point
	for end := 3590 % 210; end <= 3590; end += 210 {
		points = append(points, point("a", Delta, end-210, end, 2100, 0, 0, 0, 0))
	}
	steps := run(w, []Series{series("a", "200")}, points...).Steps("")
	last := steps[len(steps)-1]
	if last.Rate.Value != nil && *last.Rate.Value >= 70 {
		t.Fatalf("last rate=%v steps=%d", *last.Rate.Value, len(steps))
	}
}

// Spec edge case: a duration without a unit is not guessed.
func TestAccumulatorMissingUnitHasNoLatency(t *testing.T) {
	s := series("a", "200")
	s.Unit = ""
	got := summaryOf([]Series{s}, point("a", Delta, 0, 30, 10, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 10, "")
	want(t, "p95", got.P95, StatusUnknown, 0, ReasonUnsupportedUnit)
}

func TestAccumulatorIgnoresSeriesWithoutPointsInTheWindow(t *testing.T) {
	live := series("live", "200")
	live.Latest = at(30)
	gone := series("gone", "200")
	gone.Type, gone.Latest = TypeExponentialHistogram, at(-60)
	old := series("old", "200")
	old.Attributes = map[string]string{"http.route": "/gone"}
	old.Latest = at(-60)
	acc := NewAccumulator(window, []Series{live, gone, old}, func(s Series) (string, bool) { return s.Attributes["http.route"], true })
	acc.Add(point("live", Delta, 0, 30, 10, 0, 0, 0, 0))
	acc.Add(point("old", Delta, -90, -60, 10, 0, 0, 0, 0))
	acc.Close()
	if keys := acc.Keys(); len(keys) != 1 || keys[0] != "/a" {
		t.Fatalf("keys=%v", keys)
	}
	want(t, "p95", acc.Summary("/a").P95, StatusOK, 0.095, "")
}

// Percentiles of cumulative streams come from the increase, not the totals.
func TestAccumulatorCumulativePercentilesUseTheIncrease(t *testing.T) {
	got := summaryOf([]Series{series("ok", "200"), series("failed", "500")},
		point("failed", Cumulative, -600, -10, 0, 0, 0, 0, 0),
		point("failed", Cumulative, -600, 30, 0, 0, 10, 0, 0),
		point("ok", Cumulative, -600, -10, 1000, 0, 0, 0, 0),
		point("ok", Cumulative, -600, 30, 1000, 0, 90, 0, 0))
	want(t, "p50", got.P50, StatusOK, 0.35, "")
	want(t, "p95", got.P95, StatusOK, 0.485, "")
	want(t, "errorRatio", got.ErrorRatio, StatusOK, 0.1, "")
}

// US1.13: the stable name wins only within one instance and protocol.
func TestAccumulatorStableNameDoesNotHideOtherInstancesOrProtocols(t *testing.T) {
	of := func(id, metric, instance string) Series {
		s := series(id, "200")
		s.Metric, s.SourceID = metric, "same-source"
		s.Attributes["service.instance.id"] = instance
		s.Attributes["rpc.response.status_code"] = "OK"
		return s
	}
	got := summaryOf([]Series{
		of("new", "http.server.request.duration", "pod-1"),
		of("other-instance", "http.server.duration", "pod-2"),
		of("other-protocol", "rpc.server.duration", "pod-1"),
	},
		point("new", Delta, 0, 30, 10, 0, 0, 0, 0),
		point("other-instance", Delta, 0, 30, 5, 0, 0, 0, 0),
		point("other-protocol", Delta, 0, 30, 3, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusOK, 18, "")
}

func TestAccumulatorUnknownGroup(t *testing.T) {
	want(t, "rate", run(window, nil).Summary("missing").Rate, StatusUnknown, 0, ReasonNoData)
}

// OTLP writes a start equal to the time when the real start is unknown.
func TestAccumulatorUnknownStartDoesNotCountTheTotal(t *testing.T) {
	got := summaryOf([]Series{series("a", "200")},
		point("a", Cumulative, 10, 10, 1_000_000, 0, 0, 0, 0),
		point("a", Cumulative, 10, 40, 1_000_005, 0, 0, 0, 0))
	want(t, "requests", got.Requests, StatusPartial, 5, ReasonMissingBaseline)
}

func TestAccumulatorTiedDuplicatesDoNotDependOnOrder(t *testing.T) {
	low, high := point("a", Delta, 0, 30, 10, 0, 0, 0, 0), point("a", Delta, 0, 30, 0, 0, 0, 10, 0)
	first := summaryOf([]Series{series("a", "200")}, low, high)
	second := summaryOf([]Series{series("a", "200")}, high, low)
	if *first.P95.Value != *second.P95.Value {
		t.Fatalf("p95 depends on order: %v %v", *first.P95.Value, *second.P95.Value)
	}
	wide := low
	wide.Bounds = []float64{1, 2, 3, 4}
	first = summaryOf([]Series{series("a", "200")}, low, wide)
	second = summaryOf([]Series{series("a", "200")}, wide, low)
	if *first.P95.Value != *second.P95.Value || first.P95.Status != StatusPartial {
		t.Fatalf("p95 depends on order of bounds: %+v %+v", first.P95, second.P95)
	}
}

// NFR-002: memory must not grow with the number of points of a stream.
func TestAccumulatorMemoryDoesNotGrowWithPoints(t *testing.T) {
	bounds := make([]float64, MaxBounds)
	for i := range bounds {
		bounds[i] = float64(i)
	}
	acc := NewAccumulator(Window{From: t0, To: t0.Add(time.Hour), Step: time.Minute}, []Series{series("a", "200")},
		func(Series) (string, bool) { return "", true })
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	const points = 50_000
	for i := 1; i <= points; i++ {
		counts := make([]uint64, MaxBounds+1)
		counts[0] = uint64(i)
		acc.Add(Point{SeriesID: "a", Start: t0, Time: t0.Add(time.Duration(i) * 50 * time.Millisecond),
			Temporality: Cumulative, Count: uint64(i), Bounds: bounds, Counts: counts, State: PointOK})
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if grown := int64(after.HeapAlloc) - int64(before.HeapAlloc); grown > 8<<20 {
		t.Fatalf("retained %d bytes", grown)
	}
	acc.Close()
	want(t, "requests", acc.Summary("").Requests, StatusOK, points, "")
}

// Helpers for the table and property tests below.

func cum(id string, start, end int, n uint64) Point {
	return point(id, Cumulative, start, end, n, 0, 0, 0, 0)
}

func dlt(id string, start, end int, n uint64) Point {
	return point(id, Delta, start, end, n, 0, 0, 0, 0)
}

func startless(p Point) Point {
	p.Start = time.Time{}
	return p
}

func fromProducer(producer string, list ...Series) []Series {
	for i := range list {
		list[i].SourceID = producer
	}
	return list
}

// inStoreOrder returns the points as the stores stream them.
func inStoreOrder(points []Point) []Point {
	out := slices.Clone(points)
	slices.SortStableFunc(out, func(a, b Point) int {
		return cmp.Or(cmp.Compare(a.SeriesID, b.SeriesID), a.Start.Compare(b.Start), a.Time.Compare(b.Time))
	})
	return out
}

// exports emits one series every interval seconds in [first, last], with n requests each.
func exports(id string, temporality Temporality, start, first, last, interval int, n uint64) []Point {
	var out []Point
	var total uint64
	for end := first; end <= last; end += interval {
		total += n
		if temporality == Cumulative {
			out = append(out, cum(id, start, end, total))
		} else {
			out = append(out, dlt(id, end-interval, end, n))
		}
	}
	return out
}

func chart(length, step int) Window {
	return Window{From: t0, To: at(length), Step: time.Duration(step) * time.Second}
}

// checkChart asserts the invariants every chart keeps against its summary.
func checkChart(t *testing.T, w Window, acc *Accumulator, key string) {
	t.Helper()
	summary, steps := acc.Summary(key), acc.Steps(key)
	if len(steps) == 0 || len(steps) > w.steps() {
		t.Fatalf("steps=%d, requested %d", len(steps), w.steps())
	}
	if !steps[len(steps)-1].At.Equal(w.To) {
		t.Fatalf("chart ends at %s, window at %s", steps[len(steps)-1].At, w.To)
	}
	prev := w.From
	var errorsSeen float64
	hidden := false
	for i, step := range steps {
		length := step.At.Sub(prev)
		prev = step.At
		if length <= 0 || (i < len(steps)-1 && length < w.Step) {
			t.Fatalf("step %d lasts %s, requested at least %s", i, length, w.Step)
		}
		for _, v := range []Value{step.Rate, step.ErrorRatio, step.P95} {
			if (v.Status == StatusUnknown) != (v.Value == nil) || (v.Status == StatusOK) != (v.Reason == "") {
				t.Fatalf("step %d has an inconsistent value %+v", i, v)
			}
		}
		if step.Rate.Value == nil {
			hidden = hidden || step.Rate.Reason == ReasonMissingBaseline
			continue
		}
		if *step.Rate.Value < 0 {
			t.Fatalf("step %d has negative rate %v", i, *step.Rate.Value)
		}
		if summary.Rate.Status == StatusOK && step.Rate.Status != StatusOK {
			t.Fatalf("step %d is %s %s under an ok summary", i, step.Rate.Status, step.Rate.Reason)
		}
		if step.ErrorRatio.Value != nil {
			errorsSeen += *step.ErrorRatio.Value * *step.Rate.Value * length.Seconds()
		}
	}
	var requests, failures float64
	if summary.Requests.Value != nil {
		requests, failures = *summary.Requests.Value, *summary.Errors.Value
		if math.Abs(*summary.Rate.Value-requests/w.To.Sub(w.From).Seconds()) > 1e-9 {
			t.Fatalf("summary rate %v does not match %v requests", *summary.Rate.Value, requests)
		}
	}
	got := stepRequests(w, steps)
	if hidden {
		if got > requests+1e-6 {
			t.Fatalf("chart holds %v requests, summary %v", got, requests)
		}
		return
	}
	if math.Abs(got-requests) > 1e-6 || math.Abs(errorsSeen-failures) > 1e-6 {
		t.Fatalf("chart holds %v requests and %v errors, summary %v and %v", got, errorsSeen, requests, failures)
	}
}

// The start of a cumulative stream says when counting began, not how often it is exported.
func TestAccumulatorSeparatesCumulativeStartFromExportInterval(t *testing.T) {
	w := chart(3600, 30)
	steady := exports("a", Cumulative, 60, 120, 3600, 60, 60)
	cases := []struct {
		name   string
		points []Point
		steps  int
	}{
		{"steady only", steady, 60},
		{"late series with one point", append(slices.Clone(steady), cum("b", 60, 3600, 1)), 60},
		{"late series with two points", append(slices.Clone(steady), exports("b", Cumulative, 60, 3540, 3600, 60, 1)...), 60},
		{"late series with three points", append(slices.Clone(steady), exports("b", Cumulative, 60, 3480, 3600, 60, 1)...), 60},
		{"late series with its own start", append(slices.Clone(steady), cum("b", 3590, 3600, 1)), 60},
		{"late series seen first", append(exports("a", Cumulative, 60, 3540, 3600, 60, 1), exports("b", Cumulative, 60, 120, 3600, 60, 60)...), 60},
		{"one series alone that appeared late", exports("a", Cumulative, 0, 3000, 3600, 60, 1), 60},
		{"restart with a single point", append(exports("a", Cumulative, 0, 60, 1800, 60, 1), cum("a", 1810, 3600, 1)), 60},
		{"sibling with one outage", append(slices.Clone(steady), cum("b", 60, 120, 1), cum("b", 60, 3000, 2)), 60},
		{"no gap anywhere uses the shortest age", []Point{cum("a", 0, 60, 1), cum("b", 0, 3000, 1)}, 60},
		{"no gap anywhere and a single point", []Point{cum("a", 0, 120, 1)}, 30},
		{"uncounted lone point", []Point{cum("a", -600, 120, 1)}, 120},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			acc := run(w, fromProducer("pod", series("a", "200"), series("b", "500")), inStoreOrder(tc.points)...)
			if got := len(acc.Steps("")); got != tc.steps {
				t.Fatalf("steps=%d want %d", got, tc.steps)
			}
			checkChart(t, w, acc, "")
		})
	}
}

// An endpoint chart learns the export interval from the other series of its producer.
func TestAccumulatorEndpointChartUsesItsProducerInterval(t *testing.T) {
	w := chart(3600, 30)
	list := fromProducer("pod", series("a", "200"), series("b", "500"))
	acc := NewAccumulator(w, list, func(s Series) (string, bool) { return "", s.ID == "b" })
	for _, p := range append(exports("a", Cumulative, 60, 120, 3600, 60, 60), cum("b", 60, 3600, 3)) {
		acc.Add(p)
	}
	acc.Close()
	want(t, "requests", acc.Summary("").Requests, StatusOK, 3, "")
	steps := acc.Steps("")
	if len(steps) != 60 {
		t.Fatalf("steps=%d", len(steps))
	}
	want(t, "last", steps[59].Rate, StatusOK, 3.0/60, "")
	checkChart(t, w, acc, "")
}

func TestAccumulatorExportIntervalAcrossProducersAndDeltas(t *testing.T) {
	w := chart(3600, 30)
	unmeasured := func(points []Point) []Point {
		for i := range points {
			points[i] = startless(points[i])
		}
		return points
	}
	gone := series("gone", "200")
	gone.Latest = at(-60)
	cases := []struct {
		name   string
		list   []Series
		points []Point
		steps  int
	}{
		{"the slower producer decides", []Series{series("a", "200"), series("b", "200")},
			append(exports("a", Cumulative, -600, 0, 3600, 60, 1), exports("b", Delta, 0, 120, 3600, 120, 1)...), 30},
		{"sparse deltas keep their own duration", []Series{series("a", "200")},
			[]Point{dlt("a", 0, 60, 1), dlt("a", 1800, 1860, 1), dlt("a", 3000, 3060, 1)}, 60},
		{"startless delta learns from the lookback", []Series{series("a", "200")},
			unmeasured(exports("a", Delta, 0, -240, 60, 60, 1)), 60},
		{"startless delta learns from its producer", fromProducer("pod", series("a", "200"), series("b", "200")),
			append(unmeasured(exports("a", Delta, 0, 60, 3600, 60, 1)), startless(dlt("b", 0, 600, 1))), 60},
		{"a producer seen only in the lookback is ignored", []Series{series("a", "200"), gone},
			append(exports("a", Delta, 0, 60, 3600, 60, 1), cum("gone", -900, -300, 1), cum("gone", -900, -60, 2)), 60},
		{"a producer with only lookback points and no Latest is ignored", []Series{series("a", "200"), series("b", "200")},
			append(exports("a", Delta, 0, 60, 3600, 60, 1), cum("b", -900, -300, 1), cum("b", -900, -60, 2)), 60},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			acc := run(w, tc.list, inStoreOrder(tc.points)...)
			steps := acc.Steps("")
			if len(steps) != tc.steps {
				t.Fatalf("steps=%d want %d", len(steps), tc.steps)
			}
			for _, step := range steps {
				if step.Rate.Reason == ReasonMissingBaseline {
					t.Fatalf("step at %s lost its interval", step.At)
				}
			}
			checkChart(t, w, acc, "")
		})
	}
}

func TestAccumulatorWindowBoundsAndOverlaps(t *testing.T) {
	type result struct {
		status Status
		n      float64
		reason string
	}
	ok := func(n float64) result { return result{StatusOK, n, ""} }
	overlap := func(n float64) result { return result{StatusPartial, n, ReasonAmbiguousSeries} }
	none := result{StatusUnknown, 0, ReasonNoData}
	cases := []struct {
		name   string
		points []Point
		want   result
	}{
		{"delta at from is outside", []Point{dlt("a", -30, 0, 5)}, none},
		{"delta at to is inside", []Point{dlt("a", 30, 60, 5)}, ok(5)},
		{"delta after to is outside", []Point{dlt("a", 31, 61, 5)}, none},
		{"delta across from counts whole", []Point{dlt("a", -15, 15, 5)}, ok(5)},
		{"adjacent deltas", []Point{dlt("a", -30, 0, 5), dlt("a", 0, 30, 5), dlt("a", 30, 60, 5)}, ok(10)},
		{"overlap inside", []Point{dlt("a", 0, 30, 5), dlt("a", 20, 50, 5)}, overlap(10)},
		{"overlap with the lookback", []Point{dlt("a", -60, 0, 5), dlt("a", -30, 30, 5)}, overlap(5)},
		{"lookback point nested in a counted one", []Point{dlt("a", -60, 30, 5), dlt("a", -50, -10, 5)}, overlap(5)},
		{"overlap only in the lookback", []Point{dlt("a", -60, -20, 5), dlt("a", -40, 0, 5), dlt("a", 0, 30, 5)}, ok(5)},
		{"overlap after to", []Point{dlt("a", 0, 30, 5), dlt("a", 20, 70, 5)}, ok(5)},
		{"same interval in another series", []Point{dlt("a", 0, 30, 5), dlt("b", 0, 30, 5)}, ok(10)},
		{"baseline at from", []Point{cum("a", -600, 0, 10), cum("a", -600, 60, 15)}, ok(5)},
		{"baseline at the lookback edge", []Point{cum("a", -600, -300, 10), cum("a", -600, 30, 15)}, ok(5)},
		{"start at from counts from zero", []Point{cum("a", 0, 30, 5)}, ok(5)},
		{"start before from needs a baseline", []Point{cum("a", -1, 30, 5)}, result{StatusUnknown, 0, ReasonMissingBaseline}},
		{"cumulative after to", []Point{cum("a", -600, 0, 10), cum("a", -600, 61, 15)}, none},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := chart(60, 15)
			acc := run(w, []Series{series("a", "200"), series("b", "200")}, inStoreOrder(tc.points)...)
			want(t, "requests", acc.Summary("").Requests, tc.want.status, tc.want.n, tc.want.reason)
			checkChart(t, w, acc, "")
		})
	}
}

func TestAccumulatorRestartsDropsAndMissingData(t *testing.T) {
	type result struct {
		status Status
		n      float64
		reason string
	}
	ok := func(n float64) result { return result{StatusOK, n, ""} }
	partial := func(n float64, r string) result { return result{StatusPartial, n, r} }
	missing := func(r string) result { return result{StatusUnknown, 0, r} }
	noValue := cum("a", -600, 30, 0)
	noValue.State = PointNoValue
	odd := dlt("a", 0, 30, 5)
	odd.Temporality = ""
	c := func(end int, n uint64) Point { return cum("a", -600, end, n) }
	cases := []struct {
		name   string
		points []Point
		want   result
	}{
		{"no points", nil, missing(ReasonNoData)},
		{"no recorded value", []Point{noValue}, missing(ReasonNoData)},
		{"no recorded value between points", []Point{c(0, 10), noValue, c(60, 14)}, ok(4)},
		{"unknown temporality", []Point{odd}, missing(ReasonInvalidPoints)},
		{"equal counts", []Point{c(0, 10), c(30, 10), c(60, 10)}, ok(0)},
		{"empty delta", []Point{dlt("a", 0, 30, 0)}, ok(0)},
		{"restart", []Point{c(0, 10), c(30, 12), cum("a", 40, 60, 3)}, ok(5)},
		{"restart at zero", []Point{c(0, 10), cum("a", 40, 60, 0)}, ok(0)},
		{"two restarts", []Point{cum("a", 5, 20, 2), cum("a", 25, 40, 3), cum("a", 45, 60, 4)}, ok(9)},
		{"drop ending at from", []Point{c(-30, 10), c(0, 4), c(30, 6)}, ok(2)},
		{"drop", []Point{c(0, 10), c(30, 4)}, missing(ReasonAmbiguousSeries)},
		{"drop then equal", []Point{c(0, 10), c(30, 4), c(60, 4)}, missing(ReasonAmbiguousSeries)},
		{"equal then drop", []Point{c(0, 10), c(30, 10), c(60, 4)}, missing(ReasonAmbiguousSeries)},
		{"drop then increase", []Point{c(0, 10), c(30, 4), c(60, 7)}, partial(3, ReasonAmbiguousSeries)},
		{"increase then drop", []Point{c(0, 10), c(30, 13), c(60, 4)}, partial(3, ReasonAmbiguousSeries)},
		{"drop beside an idle series", []Point{c(0, 10), c(30, 4), dlt("b", 30, 60, 0)}, missing(ReasonAmbiguousSeries)},
		{"no baseline then increase", []Point{c(30, 10), c(60, 13)}, partial(3, ReasonMissingBaseline)},
		{"no baseline then equal", []Point{c(30, 10), c(60, 10)}, partial(0, ReasonMissingBaseline)},
		{"start equal to time", []Point{cum("a", 30, 30, 9)}, missing(ReasonMissingBaseline)},
		{"cumulative without start", []Point{startless(c(0, 10)), startless(c(30, 12))}, partial(2, ReasonAmbiguousSeries)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := chart(60, 30)
			acc := run(w, fromProducer("pod", series("a", "200"), series("b", "200")), inStoreOrder(tc.points)...)
			want(t, "requests", acc.Summary("").Requests, tc.want.status, tc.want.n, tc.want.reason)
			checkChart(t, w, acc, "")
		})
	}
}

// Doubt about one series does not spread to an idle sibling, in either order.
func TestAccumulatorDoubtStaysInItsSeries(t *testing.T) {
	w := chart(120, 30)
	cases := map[string]func(id string) []Point{
		"overlapping deltas": func(id string) []Point { return []Point{dlt(id, 0, 30, 5), dlt(id, 10, 30, 5)} },
		"conflicting deltas": func(id string) []Point { return []Point{dlt(id, 0, 30, 5), dlt(id, 0, 30, 6)} },
		"cumulative drop":    func(id string) []Point { return []Point{cum(id, -600, 0, 9), cum(id, -600, 30, 4)} },
	}
	idle := map[string]func(id string) []Point{
		"delta":      func(id string) []Point { return []Point{dlt(id, 60, 90, 0)} },
		"cumulative": func(id string) []Point { return []Point{cum(id, -600, 60, 7), cum(id, -600, 90, 7)} },
	}
	for name, doubt := range cases {
		for kind, quiet := range idle {
			for _, ids := range [][2]string{{"a", "b"}, {"b", "a"}} {
				t.Run(name+"/"+kind+"/"+ids[0], func(t *testing.T) {
					points := append(doubt(ids[0]), quiet(ids[1])...)
					if kind == "cumulative" {
						points = append(points, cum(ids[1], -600, 120, 7))
					}
					acc := run(w, fromProducer("pod", series("a", "200"), series("b", "200")), inStoreOrder(points)...)
					steps := acc.Steps("")
					if len(steps) != 4 {
						t.Fatalf("steps=%d", len(steps))
					}
					if kind == "delta" {
						want(t, "idle sibling", steps[2].Rate, StatusOK, 0, "")
					} else {
						want(t, "idle sibling", steps[3].Rate, StatusOK, 0, "")
					}
				})
			}
		}
	}
}

func TestAccumulatorIdleAfterConflictInTheSameStreamIsUnknown(t *testing.T) {
	w := chart(60, 30)
	for name, points := range map[string][]Point{
		"delta":      {dlt("a", 0, 30, 5), dlt("a", 0, 30, 6), dlt("a", 30, 60, 0)},
		"cumulative": {cum("a", -600, 0, 1), cum("a", -600, 30, 5), cum("a", -600, 30, 6), cum("a", -600, 60, 6)},
	} {
		steps := run(w, []Series{series("a", "200")}, points...).Steps("")
		want(t, name, steps[1].Rate, StatusUnknown, 0, ReasonAmbiguousSeries)
	}
}

func TestAccumulatorDuplicatesDifferingInStateDoNotDependOnOrder(t *testing.T) {
	good := dlt("a", 0, 30, 5)
	bad := good
	bad.State = PointInvalid
	list := []Series{series("a", "200")}
	first, second := summaryOf(list, good, bad), summaryOf(list, bad, good)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("result depends on order: %+v %+v", first.Requests, second.Requests)
	}
}

// generated is random traffic of several producers with its expected totals.
type generated struct {
	w        Window
	list     []Series
	points   []Point
	requests map[string]uint64
	errors   uint64
	interval int
}

func generate(rng *rand.Rand, faulty bool) generated {
	interval := []int{15, 30, 60, 120}[rng.IntN(4)]
	length := interval * (8 + rng.IntN(20))
	step := []int{15, 30}[rng.IntN(2)]
	g := generated{w: chart(length, step), requests: map[string]uint64{}, interval: interval}
	for i := range 2 + rng.IntN(6) {
		id := fmt.Sprintf("s%d", i)
		failed := rng.IntN(3) == 0
		s := series(id, "200")
		if failed {
			s = series(id, "503")
		}
		s.SourceID = fmt.Sprintf("pod%d", rng.IntN(2))
		g.list = append(g.list, s)
		add := func(n uint64) {
			g.requests[id] += n
			if failed {
				g.errors += n
			}
		}
		first := interval * (1 + rng.IntN(length/interval))
		if i == 0 {
			first = interval
		}
		if rng.IntN(3) == 0 {
			for end := first; end <= length; end += interval {
				n := uint64(rng.IntN(50))
				if faulty && rng.IntN(5) == 0 {
					g.points = append(g.points, dlt(id, end-interval-5, end, n))
				} else {
					g.points = append(g.points, dlt(id, end-interval, end, n))
				}
				add(n)
			}
			continue
		}
		start := 0
		var total uint64
		if rng.IntN(2) == 0 {
			start, total = -3600, uint64(rng.IntN(1000))
			g.points = append(g.points, cum(id, start, 0, total))
			first = interval
		}
		for end := first; end <= length; end += interval {
			if end > first && rng.IntN(10) == 0 {
				start, total = end-interval+1, 0
			}
			n := uint64(rng.IntN(50))
			if faulty && total > 0 && start < end-interval && rng.IntN(8) == 0 {
				total = uint64(rng.IntN(int(total)))
			} else {
				total += n
				add(n)
			}
			g.points = append(g.points, cum(id, start, end, total))
		}
	}
	return g
}

func valueOf(v Value) float64 {
	if v.Value == nil {
		return 0
	}
	return *v.Value
}

func TestAccumulatorProperties(t *testing.T) {
	rng := rand.New(rand.NewPCG(14, 29))
	for i := range 300 {
		faulty := i%2 == 1
		g := generate(rng, faulty)
		ordered := inStoreOrder(g.points)
		acc := run(g.w, g.list, ordered...)
		summary := acc.Summary("")

		var total uint64
		for _, n := range g.requests {
			total += n
		}
		if valueOf(summary.Requests) != float64(total) || valueOf(summary.Errors) != float64(g.errors) {
			t.Fatalf("case %d: requests=%v errors=%v want %d and %d", i, valueOf(summary.Requests), valueOf(summary.Errors), total, g.errors)
		}
		if !faulty && summary.Requests.Status != StatusOK {
			t.Fatalf("case %d: clean traffic is %s %s", i, summary.Requests.Status, summary.Requests.Reason)
		}
		checkChart(t, g.w, acc, "")

		// Repeating every point and reordering the series changes nothing.
		shuffled := slices.Clone(g.list)
		rng.Shuffle(len(shuffled), func(a, b int) { shuffled[a], shuffled[b] = shuffled[b], shuffled[a] })
		again := run(g.w, shuffled, inStoreOrder(append(slices.Clone(ordered), ordered...))...)
		if !reflect.DeepEqual(summary, again.Summary("")) || !reflect.DeepEqual(acc.Steps(""), again.Steps("")) {
			t.Fatalf("case %d: duplicates or series order changed the result", i)
		}

		// The summary does not depend on the chart.
		flat := run(Window{From: g.w.From, To: g.w.To}, g.list, ordered...)
		if !reflect.DeepEqual(summary, flat.Summary("")) {
			t.Fatalf("case %d: the chart changed the summary", i)
		}

		// Each series keeps its own result beside the others.
		split := NewAccumulator(g.w, g.list, func(s Series) (string, bool) { return s.ID, true })
		for _, p := range ordered {
			split.Add(p)
		}
		split.Close()
		for _, s := range g.list {
			alone := run(g.w, []Series{s}, ordered...).Summary("")
			if !reflect.DeepEqual(alone, split.Summary(s.ID)) {
				t.Fatalf("case %d: series %s changed beside others", i, s.ID)
			}
			checkChart(t, g.w, split, s.ID)
		}
	}
}

// When a series appears, and how old its shared start is, never changes the chart steps.
func TestAccumulatorLateSeriesProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(29, 14))
	for i := range 200 {
		interval := []int{30, 60, 120}[rng.IntN(3)]
		ticks := 10 + rng.IntN(40)
		length := interval * ticks
		w := chart(length, 15)
		start := rng.IntN(interval)
		steady := exports("m", Cumulative, start, interval, length, interval, 10)
		list := fromProducer("pod", series("a", "500"), series("m", "200"), series("z", "404"))
		base := len(run(w, list, steady...).Steps(""))
		if base != ticks {
			t.Fatalf("case %d: steps=%d want %d", i, base, ticks)
		}
		points := slices.Clone(steady)
		for _, id := range []string{"a", "z"} {
			first := interval * (1 + rng.IntN(ticks))
			points = append(points, exports(id, Cumulative, start, first, length, interval, 1)...)
		}
		acc := run(w, list, inStoreOrder(points)...)
		if got := len(acc.Steps("")); got != base {
			t.Fatalf("case %d: late series changed %d steps to %d", i, base, got)
		}
		checkChart(t, w, acc, "")
	}
}

func TestCadenceIsBoundedAndKeepsTheMedian(t *testing.T) {
	var c cadence
	for i := range 100_000 {
		if i%10 == 0 {
			c.observe(time.Hour)
		} else {
			c.observe(time.Minute)
		}
	}
	if len(c.samples) != cadenceSamples || c.median() != time.Minute {
		t.Fatalf("samples=%d median=%s", len(c.samples), c.median())
	}
}
