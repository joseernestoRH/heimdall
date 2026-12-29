package apm

import (
	"math"
	"testing"
)

func TestQuantile(t *testing.T) {
	bounds := []float64{0.1, 0.2, 0.5, 1}
	combined := []uint64{150, 90, 40, 15, 5}
	cases := []struct {
		name    string
		q       float64
		bounds  []float64
		counts  []uint64
		want    float64
		atLeast bool
		ok      bool
	}{
		{"p50 upper edge of first bucket", 0.50, bounds, combined, 0.1, false, true},
		{"p95 interpolated", 0.95, bounds, combined, 0.5 + 0.5*5.0/15.0, false, true},
		{"p99 in overflow", 0.99, bounds, combined, 1, true, true},
		{"skips empty buckets", 0.50, bounds, []uint64{0, 0, 10, 0, 0}, 0.35, false, true},
		{"non positive first bound", 0.50, []float64{0, 5}, []uint64{10, 0, 0}, 0, false, true},
		{"no observations", 0.50, bounds, []uint64{0, 0, 0, 0, 0}, 0, false, false},
		{"no boundaries", 0.50, nil, []uint64{10}, 0, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, atLeast, ok := quantile(tc.q, tc.bounds, tc.counts)
			if ok != tc.ok || atLeast != tc.atLeast || math.Abs(got-tc.want) > 1e-9 {
				t.Fatalf("quantile=%v atLeast=%t ok=%t want %v %t %t", got, atLeast, ok, tc.want, tc.atLeast, tc.ok)
			}
		})
	}
}

func TestValidHistogram(t *testing.T) {
	tooMany := make([]float64, MaxBounds+1)
	for i := range tooMany {
		tooMany[i] = float64(i + 1)
	}
	cases := []struct {
		name   string
		count  uint64
		bounds []float64
		counts []uint64
		want   bool
	}{
		{"consistent", 3, []float64{1, 2}, []uint64{1, 1, 1}, true},
		{"count only", 3, nil, nil, true},
		{"single bucket", 3, nil, []uint64{3}, true},
		{"sum differs from count", 4, []float64{1, 2}, []uint64{1, 1, 1}, false},
		{"missing overflow bucket", 2, []float64{1, 2}, []uint64{1, 1}, false},
		{"not increasing", 3, []float64{2, 2}, []uint64{1, 1, 1}, false},
		{"not a number", 2, []float64{math.NaN()}, []uint64{1, 1}, false},
		{"infinite", 2, []float64{math.Inf(1)}, []uint64{1, 1}, false},
		{"too many bounds", 0, tooMany, make([]uint64, MaxBounds+2), false},
		{"count overflow", 1, []float64{1}, []uint64{math.MaxUint64, 2}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidHistogram(tc.count, tc.bounds, tc.counts); got != tc.want {
				t.Fatalf("valid=%t want %t", got, tc.want)
			}
		})
	}
}
