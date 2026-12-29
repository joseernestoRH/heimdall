package apm

import (
	"math"
	"slices"
)

// MaxBounds is the largest number of histogram boundaries a point may carry.
const MaxBounds = 160

// ValidHistogram reports whether bounds and bucket counts are consistent with
// the total count. A histogram without buckets is valid and has no distribution.
func ValidHistogram(count uint64, bounds []float64, counts []uint64) bool {
	if len(bounds) == 0 && len(counts) == 0 {
		return true
	}
	if len(bounds) > MaxBounds || len(counts) != len(bounds)+1 {
		return false
	}
	for i, bound := range bounds {
		if math.IsNaN(bound) || math.IsInf(bound, 0) || (i > 0 && bound <= bounds[i-1]) {
			return false
		}
	}
	var total uint64
	for _, n := range counts {
		if total+n < total {
			return false
		}
		total += n
	}
	return total == count
}

// distribution adds bucket counts of identical boundaries. Percentiles are only
// ever computed from these combined counts.
type distribution struct {
	bounds       []float64
	counts       []uint64
	incompatible bool
}

func (d *distribution) add(bounds []float64, counts []uint64) {
	var total uint64
	for _, n := range counts {
		total += n
	}
	if total == 0 {
		return
	}
	if d.counts == nil {
		d.bounds = slices.Clone(bounds)
		d.counts = slices.Clone(counts)
		return
	}
	if !slices.Equal(d.bounds, bounds) || len(d.counts) != len(counts) {
		d.incompatible = true
		return
	}
	for i, n := range counts {
		d.counts[i] += n
	}
}

// quantile interpolates linearly inside the bucket that holds rank q. atLeast is
// true when the rank falls in the overflow bucket.
func quantile(q float64, bounds []float64, counts []uint64) (value float64, atLeast, ok bool) {
	var total uint64
	for _, n := range counts {
		total += n
	}
	if total == 0 || len(bounds) == 0 || len(counts) != len(bounds)+1 {
		return 0, false, false
	}
	rank := q * float64(total)
	var before uint64
	for i, n := range counts {
		if n == 0 || float64(before+n) < rank {
			before += n
			continue
		}
		if i == len(bounds) {
			return bounds[i-1], true, true
		}
		upper := bounds[i]
		lower := 0.0
		switch {
		case i > 0:
			lower = bounds[i-1]
		case upper <= 0:
			return upper, false, true
		}
		return lower + (upper-lower)*(rank-float64(before))/float64(n), false, true
	}
	return 0, false, false
}
