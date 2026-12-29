package infra

import (
	"context"
	"math"
	"sort"
	"strconv"
	"time"
)

// Status of a measurement.
type Status string

const (
	OK      Status = "ok"
	Partial Status = "partial"
	Stale   Status = "stale"
	Unknown Status = "unknown"
)

const (
	ReasonNoData    = "no_data"
	ReasonStale     = "stale"
	ReasonBaseline  = "missing_baseline"
	ReasonReset     = "counter_reset"
	ReasonAmbiguous = "ambiguous_series"
	ReasonConflict  = "conflicting_points"
	ReasonOverlap   = "overlapping_points"
	ReasonCoverage  = "low_coverage"
	ReasonInvalid   = "invalid_points"
	ReasonType      = "unsupported_type"
	ReasonUnit      = "unsupported_unit"
	ReasonNoLimit   = "limit_not_set"
	ReasonNoRequest = "request_not_set"
	ReasonMissing   = "missing_members"
	ReasonNoMembers = "no_members"
	ReasonTooBroad  = "query_too_broad"
	UnitCores       = "cores"
	UnitBytes       = "bytes"
	UnitBytesPerSec = "bytes_per_second"
	UnitPerSec      = "per_second"
	UnitRatio       = "ratio"
	UnitCount       = "count"
	UnitThreads     = "threads"
	UnitState       = "state"
	EventRestart    = "restart"
	EventInstance   = "instance_changed"
)

// Measurement is one computed value.
type Measurement struct {
	Status     Status
	Value      float64
	Unit       string
	Reason     string
	Label      string
	ObservedAt time.Time
	LastValue  *float64
}

func (m Measurement) known() bool { return m.Status == OK || m.Status == Partial }

func unknown(unit, reason string) Measurement {
	if reason == "" {
		reason = ReasonNoData
	}
	return Measurement{Status: Unknown, Unit: unit, Reason: reason}
}

func value(v float64, unit, reason string, obs int64) Measurement {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return unknown(unit, ReasonInvalid)
	}
	m := Measurement{Status: OK, Value: v, Unit: unit, ObservedAt: tm(obs)}
	if reason != "" {
		m.Status, m.Reason = Partial, reason
	}
	return m
}

func stale(last float64, unit string, obs int64) Measurement {
	return Measurement{Status: Stale, Unit: unit, Reason: ReasonStale, ObservedAt: tm(obs), LastValue: &last}
}

// operand returns the usable number of m, including the last value when stale.
func (m Measurement) operand() (float64, bool) {
	if m.known() {
		return m.Value, true
	}
	if m.Status == Stale && m.LastValue != nil {
		return *m.LastValue, true
	}
	return 0, false
}

func derive(unit string, fn func(v ...float64) float64, in ...Measurement) Measurement {
	vals := make([]float64, len(in))
	reason, old := "", false
	var obs, since int64
	for i, m := range in {
		v, ok := m.operand()
		if !ok {
			return unknown(unit, m.Reason)
		}
		vals[i] = v
		switch m.Status {
		case Stale:
			// A stale result is as old as its oldest stale operand.
			if o := ns(m.ObservedAt); !old || o < since {
				since = o
			}
			old = true
		case Partial:
			if reason == "" {
				reason = m.Reason
			}
		}
		obs = max(obs, ns(m.ObservedAt))
	}
	out := value(fn(vals...), unit, reason, obs)
	if old && out.known() {
		return stale(out.Value, unit, since)
	}
	return out
}

// reasonGap marks an empty step of an existing limit or request stream
// until calc.usage reports it as no_data.
const reasonGap = "gap"

func gap(m Measurement) Measurement {
	if m.Status == Unknown && m.Reason == ReasonNoData {
		m.Reason = reasonGap
	}
	return m
}

func ratio(a, b Measurement, missing string) Measurement {
	if d, ok := b.operand(); !ok {
		if b.Reason == reasonGap {
			return unknown(UnitRatio, ReasonNoData)
		}
		if b.Reason == ReasonNoData || b.Reason == "" {
			return unknown(UnitRatio, missing)
		}
		return unknown(UnitRatio, b.Reason)
	} else if d <= 0 {
		return unknown(UnitRatio, missing)
	}
	return derive(UnitRatio, func(v ...float64) float64 { return v[0] / v[1] }, a, b)
}

func sum(v ...float64) float64 {
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s
}

// Point is one stored observation of a classified stream.
type Point struct {
	Class       Class
	Metric      string
	Type        string
	Temporality string
	Monotonic   bool
	Unit        string
	Start, Time time.Time
	Value       float64
	Invalid     bool
}

type slot struct {
	sum    float64 // increase, or sum of levels
	n      int
	last   float64
	lastAt int64
	reason string
}

// track is one stream folded onto the grid.
type track struct {
	def         Def
	dims        map[string]string
	g           Grid
	slots       []slot
	cov         spans
	first, last int64
	lastVal     float64
	lastIv      interval
	problem     string
	increases   float64
	incPairs    int
	cpu         *cpuAlign // set for host CPU streams
	parts       []*track  // container tracks folded into this one
}

// coveredUntil is the end of the latest coverage at or before b.
func (t *track) coveredUntil(b int64) int64 {
	k := sort.Search(len(t.cov), func(k int) bool { return t.cov[k][0] >= b })
	if k == 0 {
		return 0
	}
	return min(t.cov[k-1][1], b)
}

// lags reports whether this counter fell behind the coverage of its group,
// which reaches newest at time b. A track that just began is given time.
func (t *track) lags(b, newest int64) bool {
	return newest-max(t.coveredUntil(b), t.first) > int64(Presence)
}

func newTrack(g Grid, def Def, dims map[string]string) *track {
	return &track{def: def, dims: dims, g: g, slots: make([]slot, g.n+2)}
}

func (t *track) flag(a, b int64, reason string) {
	if reason == "" {
		return
	}
	if reason == ReasonBaseline {
		if t.problem == "" {
			t.problem = reason
		}
		return
	}
	if t.cpu != nil {
		t.cpu.usage.flag(a, b, reason)
	}
	t.g.each(a, b, func(i int, _, _ int64) {
		if t.slots[i].reason == "" {
			t.slots[i].reason = reason
		}
	})
}

func (t *track) addInterval(iv interval) {
	if t.cpu != nil {
		t.cpu.add(t.dims["state"], iv)
		return
	}
	t.cov = t.cov.add(iv.a, iv.b)
	t.lastIv = iv
	t.g.each(iv.a, iv.b, func(i int, a, b int64) {
		inc, _ := iv.within(a, b)
		t.slots[i].sum += inc
	})
}

func (t *track) observe(at int64) {
	if t.first == 0 || at < t.first {
		t.first = at
	}
	t.last = max(t.last, at)
}

func (t *track) addLevel(at int64, v float64) {
	if t.last != 0 && at > t.g.from && at <= t.g.to {
		t.incPairs++
		if v > t.lastVal {
			t.increases += v - t.lastVal
		}
	}
	t.observe(at)
	t.lastVal = v
	t.g.each(at-1, at, func(i int, _, _ int64) {
		s := &t.slots[i]
		s.sum += v
		s.n++
		s.last, s.lastAt = v, at
	})
}

// carry fills slots without samples with the latest earlier sample.
func (t *track) carry(before slot) {
	prev := before
	for i := 0; i < t.g.n; i++ {
		if t.slots[i].n == 0 {
			t.slots[i].last, t.slots[i].lastAt = prev.last, prev.lastAt
		}
		prev = t.slots[i]
	}
	t.slots[t.g.cur()].last, t.slots[t.g.cur()].lastAt = t.lastVal, t.last
}

func (t *track) empty(i int) string {
	if r := t.slots[i].reason; r != "" {
		return r
	}
	if r := t.slots[t.g.all()].reason; r != "" && i == t.g.cur() {
		return r
	}
	if t.problem == ReasonBaseline {
		if a, b := t.g.span(i); t.first == t.last && t.first > a && t.first <= b {
			return t.problem
		}
	} else if t.problem != "" && t.last == 0 {
		return t.problem
	}
	return ReasonNoData
}

func (t *track) rate(i int, unit string) Measurement {
	a, b := t.g.span(i)
	cov := t.cov.within(a, b)
	if cov == 0 {
		if i == t.g.cur() && t.lastIv.b != 0 && t.lastIv.b <= a {
			return stale(t.lastIv.inc/secs(t.lastIv.b-t.lastIv.a), unit, t.lastIv.b)
		}
		return unknown(unit, t.empty(i))
	}
	reason := t.slots[i].reason
	if expect := overlap(a, b, t.first, t.last); reason == "" && float64(cov) < fullCoverage*float64(expect) {
		reason = ReasonCoverage
	}
	return value(t.slots[i].sum/secs(cov), unit, reason, t.last)
}

func (t *track) level(i int, unit string) Measurement {
	s := t.slots[i]
	if i == t.g.cur() {
		if t.last == 0 {
			return unknown(unit, t.empty(i))
		}
		if t.g.ref-t.last > int64(Freshness) {
			return stale(t.lastVal, unit, t.last)
		}
		return value(t.lastVal, unit, s.reason, t.last)
	}
	if s.n == 0 {
		return unknown(unit, s.reason)
	}
	return value(s.sum/float64(s.n), unit, s.reason, s.lastAt)
}

// held is the latest level at the end of slot i.
func (t *track) held(i int, unit string) Measurement {
	s := t.slots[i]
	_, b := t.g.span(i)
	if s.lastAt == 0 {
		return unknown(unit, s.reason)
	}
	if b-s.lastAt > int64(Freshness) {
		if i == t.g.cur() {
			return stale(s.last, unit, s.lastAt)
		}
		return unknown(unit, ReasonNoData)
	}
	return value(s.last, unit, s.reason, s.lastAt)
}

// Event is a lifecycle change.
type Event struct {
	At         time.Time
	Type       string
	ResourceID string
	Instance   string
}

// Series is one charted metric.
type Series struct {
	Metric string
	Unit   string
	At     []time.Time
	Points []Measurement
}

// Breakdown is one device, mount or interface.
type Breakdown struct {
	Dimension, Name string
	Current         map[string]Measurement
}

// Result is the evaluation of one resource.
type Result struct {
	Current    map[string]Measurement
	Breakdowns []Breakdown
	Series     []Series
	Events     []Event
}

type member struct {
	res         Resource
	pod, inst   string
	tracks      []*track
	byRole      map[string]*track
	first, last int64
	seen        []int64 // latest sample of any track at each slot end
	cpu         *cpuAlign
}

func (m *member) get(role string) *track { return m.byRole[role] }

func (m *member) val(role string, i int, unit string) Measurement {
	t := m.get(role)
	if t == nil {
		return unknown(unit, ReasonNoData)
	}
	if t.def.Counter {
		return t.rate(i, unit)
	}
	return t.level(i, unit)
}

func (m *member) all(role string) []*track {
	var out []*track
	for _, t := range m.tracks {
		if t.def.Role == role {
			out = append(out, t)
		}
	}
	return out
}

// Evaluator folds points into tracks. Points of one stream must arrive
// together and in time order.
type Evaluator struct {
	g       Grid
	members map[string][]*member
	index   map[[2]string]*member
	events  map[[3]string]Event
	kids    map[[2]string][]*member // containers by pod instance
	kidsOf  map[string][]*member    // containers by pod

	ctx context.Context
	err error

	key     string
	cur     *track
	mem     *member
	ctr     counter
	pending Point
	has     bool
	clash   bool
	mixed   bool  // duplicates at one time disagree on temporality
	mixedAt int64 // earliest start claimed by those duplicates
	before  slot
}

// NewEvaluator starts an evaluation on g.
func NewEvaluator(g Grid) *Evaluator {
	return &Evaluator{g: g, members: map[string][]*member{}, index: map[[2]string]*member{}, events: map[[3]string]Event{}}
}

// Add folds one point.
func (e *Evaluator) Add(p Point) {
	at := ns(p.Time)
	def, ok := catalog[p.Metric]
	if !ok || at > e.g.ref {
		return
	}
	key := p.Class.StreamKey(p.Metric)
	if key != e.key {
		e.flush()
		e.close()
		mk := [2]string{p.Class.Resource.ID, p.Class.Instance}
		m := e.index[mk]
		if m == nil {
			m = &member{res: p.Class.Resource, pod: p.Class.PodID, inst: p.Class.Instance, byRole: map[string]*track{}}
			e.index[mk] = m
			e.members[m.res.ID] = append(e.members[m.res.ID], m)
		}
		dims := map[string]string{}
		for _, d := range def.Dims {
			dims[d.Key] = p.Class.Labels[d.Key]
		}
		e.key, e.mem, e.cur = key, m, newTrack(e.g, def, dims)
		if def.Role == "cpu" {
			if m.cpu == nil {
				m.cpu = &cpuAlign{byIv: map[[2]int64]*cpuAcc{}, usage: newTrack(e.g, Def{Role: "cpu.usage", Counter: true}, nil)}
			}
			e.cur.cpu = m.cpu
		}
		e.ctr = counter{from: e.g.from}
		e.before = slot{}
		m.tracks = append(m.tracks, e.cur)
		if old := m.byRole[def.Role]; old == nil || old.problem == ReasonInvalid {
			m.byRole[def.Role] = e.cur
		}
	}
	problem := p.Class.Problem()
	if problem == "" {
		problem = def.check(p)
	}
	if problem != "" {
		e.cur.problem = problem
		e.cur.flag(at-1, at, problem)
		return
	}
	if e.has && e.pending.Time.Equal(p.Time) {
		if e.cur.def.Counter {
			if (p.Temporality == "delta") != (e.pending.Temporality == "delta") {
				e.mixed = true
			}
			for _, q := range []Point{e.pending, p} {
				if s := ns(q.Start); s != 0 && s < at && at-s <= int64(Freshness) && (e.mixedAt == 0 || s < e.mixedAt) {
					e.mixedAt = s
				}
			}
		}
		if p.Value != e.pending.Value || !p.Start.Equal(e.pending.Start) {
			e.clash = true
		}
		if p.Value > e.pending.Value || (p.Value == e.pending.Value && p.Start.After(e.pending.Start)) {
			e.pending = p
		}
		return
	}
	e.flush()
	e.pending, e.has = p, true
}

func (e *Evaluator) flush() {
	if !e.has {
		return
	}
	p, t := e.pending, e.cur
	at := ns(p.Time)
	e.has = false
	mixed, from := e.mixed, e.mixedAt
	e.mixed, e.mixedAt = false, 0
	if mixed {
		e.clash = false
		if e.ctr.seen {
			from = e.ctr.last
		} else if from == 0 {
			from = at - 1
		}
		from = max(from, e.ctr.fence, at-int64(Freshness))
		t.flag(from, at, ReasonAmbiguous)
		t.observe(at)
		e.ctr.cut(at)
		e.ctr.lost = true
		return
	}
	if e.clash {
		t.flag(at-1, at, ReasonConflict)
		e.clash = false
	}
	if !t.def.Counter {
		if at <= e.g.from {
			e.before = slot{last: p.Value, lastAt: at}
		}
		t.addLevel(at, p.Value)
		return
	}
	delta := p.Temporality == "delta"
	if e.ctr.seen && delta != e.ctr.delta {
		t.flag(at-1, at, ReasonAmbiguous)
		e.ctr.cut(e.ctr.last)
	}
	e.ctr.delta = delta
	iv, mk := e.ctr.add(ns(p.Start), at, p.Value)
	if iv.b > iv.a {
		t.observe(iv.a)
		t.addInterval(iv)
	}
	t.observe(at)
	t.flag(mk.a, mk.b, mk.reason)
	if mk.restart {
		e.event(mk.a, EventRestart, e.mem)
	}
}

func (e *Evaluator) event(at int64, kind string, m *member) {
	if at <= e.g.from || at > e.g.to {
		return
	}
	k := [3]string{m.res.ID, kind, strconv.FormatInt(at, 10)}
	e.events[k] = Event{At: tm(at), Type: kind, ResourceID: m.res.ID, Instance: m.inst}
}

func (e *Evaluator) close() {
	t := e.cur
	if t == nil {
		return
	}
	if !t.def.Counter {
		t.carry(e.before)
	}
	e.cur = nil
}

// Finish closes the last stream. Call it once before evaluating.
func (e *Evaluator) Finish() { _ = e.FinishContext(context.Background()) }

// FinishContext is Finish that stops when ctx ends.
func (e *Evaluator) FinishContext(ctx context.Context) error {
	e.ctx, e.err = ctx, nil
	defer func() { e.ctx, e.err = nil, nil }()
	e.kids, e.kidsOf = map[[2]string][]*member{}, map[string][]*member{}
	e.flush()
	e.close()
	for _, ms := range e.members {
		for _, m := range ms {
			if e.stopped() {
				return e.err
			}
			if m.res.Kind == KindContainer {
				k := [2]string{m.pod, m.inst}
				e.kids[k] = append(e.kids[k], m)
				e.kidsOf[m.pod] = append(e.kidsOf[m.pod], m)
			}
			m.seen = make([]int64, e.g.n+2)
			for _, t := range m.tracks {
				if t.last == 0 {
					continue
				}
				if m.first == 0 || t.first < m.first {
					m.first = t.first
				}
				m.last = max(m.last, t.last)
				for i := 0; i <= e.g.n; i++ {
					seen := t.slots[i].lastAt
					if t.def.Counter {
						seen = t.seenAt(i)
					}
					m.seen[i] = max(m.seen[i], seen)
				}
			}
			if m.res.Kind == KindHost {
				m.alignCPU(e.g)
			}
		}
		sort.Slice(ms, func(i, j int) bool {
			if ms[i].first != ms[j].first {
				return ms[i].first < ms[j].first
			}
			return ms[i].inst < ms[j].inst
		})
		if ms[0].res.Kind == KindPod {
			for _, m := range ms[1:] {
				e.event(m.first, EventInstance, m)
			}
		}
	}
	for _, ms := range e.kids {
		sortMembers(ms)
	}
	for _, ms := range e.kidsOf {
		sortMembers(ms)
	}
	e.stopped()
	return e.err
}

// stopped reports whether the running computation was cancelled. Once it
// is, the context is not consulted again.
func (e *Evaluator) stopped() bool {
	if e.err == nil && e.ctx != nil {
		e.err = e.ctx.Err()
	}
	return e.err != nil
}

func (t *track) seenAt(i int) int64 {
	_, b := t.g.span(i)
	if t.last <= b {
		return t.last
	}
	k := sort.Search(len(t.cov), func(k int) bool { return t.cov[k][0] >= b })
	if k == 0 {
		if t.first <= b {
			return t.first
		}
		return 0
	}
	return min(t.cov[k-1][1], b)
}

type cpuAcc struct {
	n                       int
	busy, total, wait, stel float64
}

// cpuAlign folds the CPU state streams of a host by interval as they arrive,
// so memory follows distinct intervals and not streams times points.
type cpuAlign struct {
	byIv  map[[2]int64]*cpuAcc
	usage *track
}

func (c *cpuAlign) add(state string, iv interval) {
	k := [2]int64{iv.a, iv.b}
	a := c.byIv[k]
	if a == nil {
		a = &cpuAcc{}
		c.byIv[k] = a
	}
	a.n++
	a.total += iv.inc
	switch state {
	case "idle":
	case "wait":
		a.wait += iv.inc
	case "steal":
		a.stel += iv.inc
	default:
		a.busy += iv.inc
	}
}

// alignCPU keeps only the intervals shared by every CPU state stream.
func (m *member) alignCPU(g Grid) {
	if m.cpu == nil {
		return
	}
	streams := 0
	idle := false
	reported, rejected := map[string]bool{}, map[string]string{}
	byIv := m.cpu.byIv
	problem := ""
	var first, last int64
	for _, t := range m.all("cpu") {
		problem = cmpOr(problem, t.problem)
		if t.last == 0 {
			rejected[t.dims["state"]] = cmpOr(rejected[t.dims["state"]], t.problem)
			continue
		}
		streams++
		reported[t.dims["state"]] = true
		idle = idle || t.dims["state"] == "idle"
		if first == 0 || t.first < first {
			first = t.first
		}
		last = max(last, t.last)
	}
	keys := make([][2]int64, 0, len(byIv))
	for k := range byIv {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i][1] != keys[j][1] {
			return keys[i][1] < keys[j][1]
		}
		return keys[i][0] < keys[j][0]
	})
	names := []string{"cpu.usage", "cpu.total", "cpu.wait", "cpu.stolen"}
	// A state the host does not report stays unknown.
	state := []string{"", "", "wait", "steal"}
	absent := func(i int) bool { return state[i] != "" && !reported[state[i]] }
	out := make([]*track, len(names))
	for i, n := range names {
		out[i] = newTrack(g, Def{Role: n, Counter: true}, nil)
		if i == 0 {
			out[i] = m.cpu.usage
		}
		out[i].problem = problem
		if absent(i) {
			out[i].problem = cmpOr(rejected[state[i]], problem)
		} else if idle {
			out[i].first, out[i].last = first, last
		}
		m.byRole[n] = out[i]
	}
	m.cpu = nil
	if !idle {
		return
	}
	var end int64
	for _, k := range keys {
		a := byIv[k]
		if a.n != streams || k[0] < end {
			continue
		}
		end = k[1]
		for i, v := range []float64{a.busy, a.total, a.wait, a.stel} {
			if !absent(i) {
				out[i].addInterval(interval{k[0], k[1], v})
			}
		}
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// share is part/total of two aligned tracks.
func share(part, total *track, i int) Measurement {
	if part == nil || total == nil {
		return unknown(UnitRatio, ReasonNoData)
	}
	p, q := part.rate(i, UnitRatio), total.rate(i, UnitRatio)
	if v, ok := q.operand(); ok && v <= 0 {
		return unknown(UnitRatio, ReasonNoData)
	}
	return derive(UnitRatio, func(v ...float64) float64 { return min(1, v[0]/v[1]) }, p, q)
}

var phaseNames = []string{"", "pending", "running", "succeeded", "failed", "unknown"}

func stateOf(t *track, i int, role string) Measurement {
	if t == nil {
		return unknown(UnitState, ReasonNoData)
	}
	if i != t.g.cur() && t.slots[i].n == 0 {
		return unknown(UnitState, t.slots[i].reason)
	}
	if s := t.slots[i]; s.lastAt != 0 && s.last < 0 {
		return unknown(UnitState, ReasonNoData)
	}
	m := t.held(i, UnitState)
	v, ok := m.operand()
	if !ok {
		return m
	}
	switch {
	case role == "phase":
		m.Label = phaseNames[int(v)]
	case v == 1:
		m.Label = "ready"
	default:
		m.Label = "not_ready"
	}
	return m
}

type calc map[string]func(i int) Measurement

func (c calc) usage(role, unit string, usage, limit, request func(int) Measurement) {
	c[role+".usage"] = usage
	c[role+".limit"] = func(i int) Measurement { return orMissing(limit(i), ReasonNoLimit) }
	c[role+".utilization"] = func(i int) Measurement { return ratio(usage(i), limit(i), ReasonNoLimit) }
	if request != nil {
		c[role+".request"] = func(i int) Measurement { return orMissing(request(i), ReasonNoRequest) }
		c[role+".request_ratio"] = func(i int) Measurement { return ratio(usage(i), request(i), ReasonNoRequest) }
	}
}

func orMissing(m Measurement, reason string) Measurement {
	if m.Status == Unknown && m.Reason == reasonGap {
		m.Reason = ReasonNoData
	} else if m.Status == Unknown && m.Reason == ReasonNoData {
		m.Reason = reason
	}
	if v, ok := m.operand(); ok && v <= 0 {
		return unknown(m.Unit, reason)
	}
	return m
}

func (m *member) fn(role, unit string) func(int) Measurement {
	return func(i int) Measurement { return m.val(role, i, unit) }
}

// bound is a limit or request of one member.
func (m *member) bound(role, unit string) func(int) Measurement {
	return func(i int) Measurement {
		v := m.val(role, i, unit)
		if t := m.get(role); t != nil && t.last != 0 {
			return gap(v)
		}
		return v
	}
}

func (m *member) filesystem(c calc) {
	u, k := m.fn("filesystem.usage", UnitBytes), m.fn("filesystem.capacity", UnitBytes)
	c["filesystem.usage"], c["filesystem.capacity"] = u, k
	c["filesystem.utilization"] = func(i int) Measurement { return ratio(u(i), k(i), ReasonNoData) }
}

// sumRates adds the rates of several tracks of one member.
func sumRates(ts []*track, i int, unit string) Measurement {
	if len(ts) == 0 {
		return unknown(unit, ReasonNoData)
	}
	var in []Measurement
	var miss Measurement
	for _, t := range ts {
		v := t.rate(i, unit)
		if _, ok := v.operand(); ok {
			in = append(in, v)
		} else {
			miss = v
		}
	}
	if len(in) == 0 {
		return miss
	}
	// Stale interfaces next to live ones are left out.
	var live []Measurement
	for _, v := range in {
		if v.known() {
			live = append(live, v)
		}
	}
	if len(live) > 0 {
		in = live
	}
	out := derive(unit, sum, in...)
	if len(in) < len(ts) && out.Status == OK {
		out.Status, out.Reason = Partial, ReasonCoverage
	}
	return out
}

func byDim(ts []*track, key, v string) []*track {
	var out []*track
	for _, t := range ts {
		if t.dims[key] == v {
			out = append(out, t)
		}
	}
	return out
}

// byEnum is byDim for an enum dimension. Tracks whose value was rejected
// follow the matching ones, so their reason reaches the outputs.
func byEnum(ts []*track, key, v string) []*track {
	return append(byDim(ts, key, v), byDim(ts, key, "")...)
}

func (m *member) network(c calc) {
	for _, d := range []string{"receive", "transmit"} {
		ts := byEnum(m.all("net"), "direction", d)
		c["network."+d] = func(i int) Measurement { return sumRates(ts, i, UnitBytesPerSec) }
	}
	errs := m.all("net.errors")
	c["network.errors"] = func(i int) Measurement { return sumRates(errs, i, UnitPerSec) }
}

func (m *member) restarts(c calc) {
	c["restarts.total"] = m.fn("restarts.total", UnitCount)
	c["restarts.increase"] = func(int) Measurement { return increase([]*track{m.get("restarts.total")}) }
}

func increase(ts []*track) Measurement {
	total, pairs := 0.0, 0
	var obs int64
	for _, t := range ts {
		if t != nil && t.incPairs > 0 {
			total += t.increases
			pairs += t.incPairs
			obs = max(obs, t.last)
		}
	}
	if pairs == 0 {
		return unknown(UnitCount, ReasonNoData)
	}
	return value(total, UnitCount, "", obs)
}

func (m *member) host(c calc) {
	busy, total := m.get("cpu.usage"), m.get("cpu.total")
	c["cpu.usage"] = m.fn("cpu.usage", UnitCores)
	c["cpu.capacity"] = m.fn("cpu.capacity", UnitCores)
	c["cpu.utilization"] = func(i int) Measurement { return share(busy, total, i) }
	c["cpu.iowait"] = func(i int) Measurement { return share(m.get("cpu.wait"), total, i) }
	c["cpu.steal"] = func(i int) Measurement { return share(m.get("cpu.stolen"), total, i) }
	for _, w := range []string{"load.1m", "load.5m", "load.15m"} {
		c[w] = m.fn(w, UnitThreads)
	}
	c["load.per_core"] = func(i int) Measurement {
		return ratio(m.val("load.1m", i, UnitThreads), m.val("cpu.capacity", i, UnitCores), ReasonNoData)
	}
	mem := m.all("memory")
	used := func(i int) Measurement { return one(byEnum(mem, "state", "used"), i, UnitBytes) }
	capacity := func(i int) Measurement {
		if t := m.get("memory.capacity"); t != nil {
			return t.level(i, UnitBytes)
		}
		var in []Measurement
		for _, t := range mem {
			if t.dims["state"] != "" {
				in = append(in, t.level(i, UnitBytes))
			}
		}
		if len(in) == 0 {
			return one(mem, i, UnitBytes)
		}
		return derive(UnitBytes, sum, in...)
	}
	c["memory.usage"], c["memory.capacity"] = used, capacity
	c["memory.utilization"] = func(i int) Measurement { return ratio(used(i), capacity(i), ReasonNoData) }
}

func one(ts []*track, i int, unit string) Measurement {
	if len(ts) == 0 {
		return unknown(unit, ReasonNoData)
	}
	if ts[0].def.Counter {
		return ts[0].rate(i, unit)
	}
	return ts[0].level(i, unit)
}

func dimValues(key string, ts ...[]*track) []string {
	set := map[string]bool{}
	for _, l := range ts {
		for _, t := range l {
			if v := t.dims[key]; v != "" {
				set[v] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Strings(out)
	return out[:min(len(out), MaxDimensions)]
}

func (m *member) breakdowns(i int) []Breakdown {
	var out []Breakdown
	fs := m.all("fs")
	for _, mp := range dimValues("mountpoint", fs) {
		ts := byDim(fs, "mountpoint", mp)
		u, f := one(byEnum(ts, "state", "used"), i, UnitBytes), one(byEnum(ts, "state", "free"), i, UnitBytes)
		parts := []Measurement{u, f}
		if r := byEnum(ts, "state", "reserved"); len(r) > 0 {
			parts = append(parts, one(r, i, UnitBytes))
		}
		k := derive(UnitBytes, sum, parts...)
		out = append(out, Breakdown{"mountpoint", mp, map[string]Measurement{
			"filesystem.usage": u, "filesystem.capacity": k, "filesystem.utilization": ratio(u, k, ReasonNoData)}})
	}
	io, busy := m.all("disk"), m.all("disk.busy")
	for _, d := range dimValues("device", io, busy) {
		ts := byDim(io, "device", d)
		b := one(byDim(busy, "device", d), i, UnitRatio)
		if _, ok := b.operand(); ok {
			b = derive(UnitRatio, func(v ...float64) float64 { return min(1, v[0]) }, b)
		}
		out = append(out, Breakdown{"disk", d, map[string]Measurement{
			"disk.read":  one(byEnum(ts, "direction", "read"), i, UnitBytesPerSec),
			"disk.write": one(byEnum(ts, "direction", "write"), i, UnitBytesPerSec), "disk.busy": b}})
	}
	net, errs, drop := m.all("net"), m.all("net.errors"), m.all("net.dropped")
	for _, d := range dimValues("device", net, errs, drop) {
		ts := byDim(net, "device", d)
		out = append(out, Breakdown{"interface", d, map[string]Measurement{
			"network.receive":  one(byEnum(ts, "direction", "receive"), i, UnitBytesPerSec),
			"network.transmit": one(byEnum(ts, "direction", "transmit"), i, UnitBytesPerSec),
			"network.errors":   sumRates(byDim(errs, "device", d), i, UnitPerSec),
			"network.dropped":  sumRates(byDim(drop, "device", d), i, UnitPerSec)}})
	}
	return out
}
