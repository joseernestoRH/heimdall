package infra

import (
	"sort"
	"time"
)

const (
	// Freshness is how long an observation stays current and the longest
	// counter interval.
	Freshness = 5 * time.Minute
	// Presence is how far behind the newest member a group member may be.
	Presence     = 2 * time.Minute
	fullCoverage = 0.9
)

func ns(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixNano()
}

func tm(n int64) time.Time {
	if n == 0 {
		return time.Time{}
	}
	return time.Unix(0, n).UTC()
}

func secs(n int64) float64 { return float64(n) / 1e9 }

// interval is an increase spread evenly over (a, b].
type interval struct {
	a, b int64
	inc  float64
}

func overlap(a1, b1, a2, b2 int64) int64 { return max(0, min(b1, b2)-max(a1, a2)) }

func (i interval) within(a, b int64) (float64, int64) {
	o := overlap(i.a, i.b, a, b)
	if o == 0 {
		return 0, 0
	}
	if o == i.b-i.a {
		return i.inc, o
	}
	return i.inc * (float64(o) / float64(i.b-i.a)), o
}

// mark records a problem that affects (a, b].
type mark struct {
	a, b    int64
	reason  string
	restart bool
}

type counter struct {
	from        int64
	delta       bool
	seen        bool
	start, last int64
	value       float64
	fence       int64 // no interval may begin before this temporality change
	lost        bool  // the point at fence was ambiguous
}

// cut drops the baseline. Later intervals must begin at or after fence.
func (c *counter) cut(fence int64) {
	*c = counter{from: c.from, fence: max(c.fence, fence)}
}

func (c *counter) add(start, t int64, v float64) (interval, mark) {
	f := int64(Freshness)
	if c.delta {
		if start == 0 || t <= start || t-start > f {
			return interval{}, mark{a: t - 1, b: t, reason: ReasonInvalid}
		}
		if !c.seen && start < c.fence {
			return interval{}, mark{a: c.fence, b: t, reason: ReasonAmbiguous}
		}
		if c.seen && start < c.last {
			return interval{}, mark{a: start, b: t, reason: ReasonOverlap}
		}
		c.seen, c.last = true, t
		return interval{start, t, v}, mark{}
	}
	ps, pt, pv, seen := c.start, c.last, c.value, c.seen
	c.seen, c.start, c.last, c.value = true, start, t, v
	if !seen {
		if start != 0 && start > c.from && start < t && t-start <= f {
			if start < c.fence {
				return interval{}, mark{a: c.fence, b: t, reason: ReasonAmbiguous}
			}
			return interval{start, t, v}, mark{}
		}
		if c.lost && t-c.fence <= f {
			return interval{}, mark{a: c.fence, b: t, reason: ReasonAmbiguous}
		}
		return interval{}, mark{a: t - 1, b: t, reason: ReasonBaseline}
	}
	switch {
	case t-pt > f:
		if start != ps && start >= pt && start < t {
			return interval{}, mark{a: start, b: start, restart: true}
		}
		return interval{}, mark{}
	case start == ps && v >= pv:
		return interval{pt, t, v - pv}, mark{}
	case start == ps:
		return interval{}, mark{a: pt, b: t, reason: ReasonReset}
	case start != 0 && start >= pt && start < t:
		return interval{start, t, v}, mark{a: start, b: start, restart: true}
	default:
		return interval{}, mark{a: pt, b: t, reason: ReasonAmbiguous}
	}
}

// spans is a union of disjoint, sorted intervals.
type spans [][2]int64

func (s spans) add(a, b int64) spans {
	if b <= a {
		return s
	}
	n := len(s)
	if n > 0 && a >= s[n-1][0] {
		if a <= s[n-1][1] {
			s[n-1][1] = max(s[n-1][1], b)
			return s
		}
		return append(s, [2]int64{a, b})
	}
	i := sort.Search(n, func(i int) bool { return s[i][1] >= a })
	j := i
	for j < n && s[j][0] <= b {
		a, b = min(a, s[j][0]), max(b, s[j][1])
		j++
	}
	s = append(s, [2]int64{})
	copy(s[i+1:], s[j:n])
	s[i] = [2]int64{a, b}
	return s[:n-(j-i)+1]
}

// union merges spans given in any order.
func union(s spans) spans {
	sort.Slice(s, func(i, j int) bool { return s[i][0] < s[j][0] })
	var out spans
	for _, x := range s {
		out = out.add(x[0], x[1])
	}
	return out
}

func (s spans) within(a, b int64) int64 {
	var total int64
	for i := sort.Search(len(s), func(i int) bool { return s[i][1] > a }); i < len(s) && s[i][0] < b; i++ {
		total += overlap(s[i][0], s[i][1], a, b)
	}
	return total
}

// Grid divides a window into chart steps. Slot n is the current span and slot
// n+1 the whole window.
type Grid struct {
	from, to, ref, step int64
	n                   int
}

// NewGrid builds a grid. A zero step keeps only the current span.
func NewGrid(from, to, ref time.Time, step time.Duration) Grid {
	g := Grid{from: ns(from), to: ns(to), ref: ns(ref), step: int64(step)}
	if g.step > 0 {
		g.n = int((g.to - g.from + g.step - 1) / g.step)
	}
	return g
}

// ScanFrom is the earliest time a query must read.
func (g Grid) ScanFrom() time.Time { return tm(min(g.from, g.ref-int64(Freshness)) - int64(Freshness)) }

func (g Grid) cur() int { return g.n }
func (g Grid) all() int { return g.n + 1 }

func (g Grid) span(i int) (int64, int64) {
	switch i {
	case g.n:
		return g.ref - int64(Freshness), g.ref
	case g.n + 1:
		return g.from, g.to
	}
	a := g.from + int64(i)*g.step
	return a, min(a+g.step, g.to)
}

func (g Grid) index(t int64) int {
	if g.n == 0 || t <= g.from || t > g.to {
		return -1
	}
	return int((t - g.from - 1) / g.step)
}

// each calls fn for every slot overlapping (a, b].
func (g Grid) each(a, b int64, fn func(i int, a, b int64)) {
	if g.n > 0 && b > g.from && a < g.to {
		for i := g.index(max(a, g.from) + 1); i < g.n; i++ {
			sa, sb := g.span(i)
			if sa >= b {
				break
			}
			fn(i, sa, sb)
		}
	}
	for _, i := range []int{g.n, g.n + 1} {
		if sa, sb := g.span(i); overlap(a, b, sa, sb) > 0 {
			fn(i, sa, sb)
		}
	}
}
