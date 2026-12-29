package infra

import (
	"context"
	"sort"
	"time"
)

// group combines members, such as the pods of a workload.
type group struct {
	g       Grid
	members []*member
	phase   map[[2]string]*track
	desired *track
	present [][]*member
	gone    []bool
	rates   map[string]*track
	e       *Evaluator
	index   []map[[2]string]*member // present members by pod instance
}

func (e *Evaluator) group(ms []*member, desired *track) *group {
	gr := &group{g: e.g, members: ms, phase: map[[2]string]*track{}, desired: desired, rates: map[string]*track{}, e: e, index: make([]map[[2]string]*member, e.g.n+1)}
	for _, m := range ms {
		if p := e.index[[2]string{m.pod, m.inst}]; p != nil && p.get("phase") != nil {
			gr.phase[[2]string{m.pod, m.inst}] = p.get("phase")
		}
	}
	gr.present = make([][]*member, e.g.n+1)
	gr.gone = make([]bool, e.g.n+1)
	for i := range gr.present {
		if e.stopped() {
			break
		}
		_, b := e.g.span(i)
		var newest int64
		for _, m := range ms {
			newest = max(newest, m.seen[i])
		}
		if newest == 0 || (i != e.g.cur() && b-newest > int64(Freshness)) {
			continue
		}
		left := false
		for _, m := range ms {
			s := m.seen[i]
			if s == 0 || gr.ended(m, i) {
				continue
			}
			if newest-s <= int64(Presence) {
				gr.present[i] = append(gr.present[i], m)
			} else {
				left = true
			}
		}
		if left && desired != nil {
			if d, ok := desired.held(i, UnitCount).operand(); ok {
				pods := map[string]bool{}
				for _, m := range gr.present[i] {
					pods[m.pod+m.inst] = true
				}
				gr.gone[i] = float64(len(pods)) < d
			}
		}
	}
	return gr
}

// at finds the present member of a pod instance.
func (gr *group) at(i int, k [2]string) *member {
	if gr.index[i] == nil {
		gr.index[i] = make(map[[2]string]*member, len(gr.present[i]))
		for _, m := range gr.present[i] {
			gr.index[i][[2]string{m.pod, m.inst}] = m
		}
	}
	return gr.index[i][k]
}

func (gr *group) ended(m *member, i int) bool {
	p := gr.phase[[2]string{m.pod, m.inst}]
	if p == nil || p.slots[i].lastAt == 0 {
		return false
	}
	return p.slots[i].last == 3 || p.slots[i].last == 4
}

func (gr *group) none(i int, unit string) Measurement {
	if i == gr.g.cur() {
		return unknown(unit, ReasonNoMembers)
	}
	return unknown(unit, ReasonNoData)
}

func partial(m Measurement, reason string) Measurement {
	if m.Status == OK {
		m.Status, m.Reason = Partial, reason
	}
	return m
}

const (
	modeUsage = iota
	modeLimit
	modeRequest
)

func (gr *group) level(role string, i int, unit string, mode int) Measurement {
	ms := gr.present[i]
	if len(ms) == 0 {
		v := gr.none(i, unit)
		if mode != modeUsage {
			for _, m := range gr.members {
				if t := m.get(role); t != nil && t.last != 0 {
					return gap(v)
				}
			}
		}
		return v
	}
	var in []Measurement
	miss := unknown(unit, ReasonNoData)
	for _, m := range ms {
		v := unknown(unit, ReasonNoData)
		if t := m.get(role); t != nil {
			v = t.held(i, unit)
			if v.Status == Unknown && v.Reason == ReasonNoData {
				v.Reason = t.empty(i)
			}
			if mode != modeUsage && t.last != 0 {
				v = gap(v)
			}
		}
		if x, ok := v.operand(); ok && (mode == modeUsage || x > 0) {
			in = append(in, v)
			continue
		}
		if v.Status == Unknown && v.Reason != ReasonNoData && (v.Reason != reasonGap || miss.Reason == ReasonNoData) {
			miss = v
		}
		if mode == modeLimit {
			if v.Reason == reasonGap {
				return v
			}
			return orMissing(v, ReasonNoLimit)
		}
	}
	if len(in) == 0 {
		return miss
	}
	out := derive(unit, sum, in...)
	if mode == modeUsage && (len(in) < len(ms) || gr.gone[i]) {
		out = partial(out, ReasonMissing)
	}
	return out
}

// behind reports whether a present member's counter stopped contributing
// while the group went on.
func (gr *group) behind(t, agg *track, i int) bool {
	_, b := gr.g.span(i)
	newest := agg.coveredUntil(b)
	if newest == 0 {
		return false
	}
	if t.lags(b, newest) {
		return true
	}
	for _, p := range t.parts {
		if p.first <= b && p.lags(b, newest) {
			return true
		}
	}
	return false
}

func (gr *group) rate(role string, i int, unit string) Measurement {
	agg := gr.rates[role]
	if agg == nil {
		agg = newTrack(gr.g, Def{Role: role, Counter: true}, nil)
		var cov spans
		for n, m := range gr.members {
			if n%256 == 0 && gr.e.stopped() {
				return unknown(unit, ReasonNoData)
			}
			t := m.get(role)
			if t == nil {
				continue
			}
			agg.problem = cmpOr(agg.problem, t.problem)
			if t.last == 0 {
				continue
			}
			agg.observe(t.first)
			agg.observe(t.last)
			cov = append(cov, t.cov...)
			if t.lastIv.b > agg.lastIv.b {
				agg.lastIv = t.lastIv
			}
			for k, s := range t.slots {
				agg.slots[k].sum += s.sum
				agg.slots[k].reason = cmpOr(agg.slots[k].reason, s.reason)
			}
		}
		agg.cov = union(cov)
		gr.rates[role] = agg
	}
	if len(gr.members) == 0 {
		return gr.none(i, unit)
	}
	out := agg.rate(i, unit)
	if out.Status == Stale {
		if len(gr.present[i]) == 0 {
			return gr.none(i, unit)
		}
		total := 0.0
		var obs int64
		for _, m := range gr.present[i] {
			if t := m.get(role); t != nil && t.lastIv.b != 0 {
				total += t.lastIv.inc / secs(t.lastIv.b-t.lastIv.a)
				obs = max(obs, t.lastIv.b)
			}
		}
		if obs == 0 {
			return unknown(unit, ReasonMissing)
		}
		return stale(total, unit, obs)
	}
	if !out.known() {
		return out
	}
	if gr.gone[i] {
		return partial(out, ReasonMissing)
	}
	for _, m := range gr.present[i] {
		if t := m.get(role); t == nil || t.last == 0 || gr.behind(t, agg, i) {
			return partial(out, ReasonMissing)
		}
	}
	return out
}

func (gr *group) usage(role string, i int, unit string) Measurement {
	if role == "cpu.usage" {
		return gr.rate(role, i, unit)
	}
	return gr.level(role, i, unit, modeUsage)
}

// covers reports whether every present container has usage, directly or
// through its pod.
func (gr *group) covers(role string, i int, pods *group) bool {
	has := func(g *group, t *track) bool {
		if t == nil || t.last == 0 {
			return false
		}
		// The pod's own track is the only source, so nothing lags behind it.
		if !t.def.Counter || g.rates == nil {
			return true
		}
		if g.rates[role] == nil {
			g.rate(role, i, UnitCores)
			if g.rates[role] == nil {
				return false // cancelled
			}
		}
		return !g.behind(t, g.rates[role], i)
	}
	for _, m := range gr.present[i] {
		// Usage comes from the pod's own track whenever it has one.
		var p *member
		if pods != nil {
			p = pods.at(i, [2]string{m.pod, m.inst})
		}
		if p != nil && p.get(role) != nil && p.get(role).parts == nil {
			if !has(pods, p.get(role)) {
				return false
			}
			continue
		}
		if has(gr, m.get(role)) || (p != nil && has(pods, p.get(role))) {
			continue
		}
		return false
	}
	return true
}

// represented reports whether every pod that contributes usage has
// containers in this group.
func (gr *group) represented(role string, i int, pods *group) bool {
	for _, p := range pods.present[i] {
		if t := p.get(role); t != nil && t.last != 0 && gr.at(i, [2]string{p.pod, p.inst}) == nil {
			return false
		}
	}
	return true
}

func (gr *group) resources(c calc, usage func(role string, i int, unit string) Measurement, pods *group) {
	for _, r := range [][2]string{{"cpu", UnitCores}, {"memory", UnitBytes}} {
		role, unit := r[0], r[1]
		u := func(i int) Measurement { return usage(role+".usage", i, unit) }
		l := func(i int) Measurement { return gr.level(role+".limit", i, unit, modeLimit) }
		q := func(i int) Measurement { return gr.level(role+".request", i, unit, modeRequest) }
		c.usage(role, unit, u, l, q)
		guard := func(name, absent string) {
			f := c[name]
			c[name] = func(i int) Measurement {
				v := f(i)
				if _, ok := v.operand(); !ok {
					return v
				}
				// Checked first, so list summaries, which load no container
				// state, agree with the detail.
				if !gr.represented(role+".usage", i, pods) {
					return unknown(UnitRatio, absent)
				}
				if !gr.covers(role+".usage", i, pods) {
					return unknown(UnitRatio, ReasonMissing)
				}
				return v
			}
		}
		guard(role+".utilization", ReasonNoLimit)
		guard(role+".request_ratio", ReasonMissing)
	}
}

func (gr *group) restarts(c calc) {
	c["restarts.total"] = func(i int) Measurement { return gr.level("restarts.total", i, UnitCount, modeUsage) }
	c["restarts.increase"] = func(int) Measurement {
		var ts []*track
		for _, m := range gr.members {
			ts = append(ts, m.get("restarts.total"))
		}
		return increase(ts)
	}
}

// across evaluates a metric on the newest instance that has it in each slot.
func across(ms []*member, build func(*member) calc) calc {
	calcs := make([]calc, len(ms))
	for i, m := range ms {
		calcs[i] = build(m)
	}
	out := calc{}
	for name := range calcs[len(calcs)-1] {
		out[name] = func(i int) Measurement {
			var v Measurement
			for k := len(calcs) - 1; k >= 0; k-- {
				r := calcs[k][name](i)
				if k == len(calcs)-1 {
					v = r
				}
				if r.Status != Unknown || ms[k].owns(i) {
					return r
				}
			}
			return v
		}
	}
	if _, ok := out["restarts.increase"]; ok {
		// The increase covers the whole window, so every instance counts.
		out["restarts.increase"] = func(i int) Measurement {
			var in []Measurement
			for _, c := range calcs {
				if v := c["restarts.increase"](i); v.known() {
					in = append(in, v)
				}
			}
			if len(in) == 0 {
				return unknown(UnitCount, ReasonNoData)
			}
			return derive(UnitCount, sum, in...)
		}
	}
	return out
}

// owns reports whether this instance owns slot i.
func (m *member) owns(i int) bool {
	return i == len(m.seen)-2 || (m.first != 0 && m.seen[i] != 0)
}

var charted = map[Kind][]string{
	KindHost:      {"cpu.usage", "cpu.utilization", "memory.usage", "memory.utilization", "load.1m"},
	KindNode:      {"cpu.usage", "cpu.limit", "cpu.utilization", "memory.usage", "memory.limit", "memory.utilization", "network.receive", "network.transmit"},
	KindContainer: {"cpu.usage", "cpu.limit", "cpu.request", "cpu.utilization", "memory.usage", "memory.limit", "memory.request", "memory.utilization"},
	KindPod:       {"cpu.usage", "cpu.limit", "cpu.request", "cpu.utilization", "memory.usage", "memory.limit", "memory.request", "memory.utilization", "network.receive", "network.transmit"},
	KindWorkload:  {"cpu.usage", "cpu.limit", "cpu.request", "cpu.utilization", "memory.usage", "memory.limit", "memory.request", "memory.utilization", "replicas.desired", "replicas.available"},
}

// SummaryNames are the measurements of a list item.
func SummaryNames(k Kind) []string {
	out := []string{"cpu.usage", "cpu.utilization", "memory.usage", "memory.utilization"}
	switch k {
	case KindPod:
		out = append(out, "phase")
	case KindWorkload:
		out = append(out, "replicas.desired", "replicas.available")
	}
	return out
}

func sortMembers(ms []*member) {
	sort.Slice(ms, func(i, j int) bool {
		if ms[i].res.ID != ms[j].res.ID {
			return ms[i].res.ID < ms[j].res.ID
		}
		return ms[i].inst < ms[j].inst
	})
}

func (e *Evaluator) podCalc(p *member) calc {
	c := calc{}
	gr := e.group(e.kids[[2]string{p.res.ID, p.inst}], nil)
	gr.ignoreEnd()
	self := &group{g: e.g, e: e, members: []*member{p}, present: make([][]*member, e.g.n+1), index: make([]map[[2]string]*member, e.g.n+1)}
	for i := range self.present {
		self.present[i] = self.members
	}
	gr.resources(c, func(role string, i int, unit string) Measurement {
		if p.get(role) != nil {
			return p.val(role, i, unit)
		}
		if len(gr.members) == 0 {
			return unknown(unit, ReasonNoData)
		}
		return gr.usage(role, i, unit)
	}, self)
	p.filesystem(c)
	p.network(c)
	gr.restarts(c)
	c["phase"] = func(i int) Measurement { return stateOf(p.get("phase"), i, "phase") }
	return c
}

// ignoreEnd keeps the containers of a finished pod visible on its own page.
func (gr *group) ignoreEnd() {
	if len(gr.phase) == 0 {
		return
	}
	for i := range gr.present {
		var newest int64
		for _, m := range gr.members {
			newest = max(newest, m.seen[i])
		}
		_, b := gr.g.span(i)
		gr.present[i] = nil
		if newest == 0 || (i != gr.g.cur() && b-newest > int64(Freshness)) {
			continue
		}
		for _, m := range gr.members {
			if s := m.seen[i]; s != 0 && newest-s <= int64(Presence) {
				gr.present[i] = append(gr.present[i], m)
			}
		}
	}
}

func leaf(m *member) calc {
	c := calc{}
	switch m.res.Kind {
	case KindHost:
		m.host(c)
	case KindNode:
		c.usage("cpu", UnitCores, m.fn("cpu.usage", UnitCores), m.bound("cpu.limit", UnitCores), nil)
		c.usage("memory", UnitBytes, m.fn("memory.usage", UnitBytes), m.bound("memory.limit", UnitBytes), nil)
		m.filesystem(c)
		m.network(c)
		c["ready"] = func(i int) Measurement { return stateOf(m.get("ready"), i, "ready") }
	case KindContainer:
		c.usage("cpu", UnitCores, m.fn("cpu.usage", UnitCores), m.bound("cpu.limit", UnitCores), m.bound("cpu.request", UnitCores))
		c.usage("memory", UnitBytes, m.fn("memory.usage", UnitBytes), m.bound("memory.limit", UnitBytes), m.bound("memory.request", UnitBytes))
		m.filesystem(c)
		m.restarts(c)
		c["ready"] = func(i int) Measurement { return stateOf(m.get("ready"), i, "ready") }
	}
	return c
}

// Instance names one incarnation of a pod.
type Instance struct{ PodID, UID string }

// workloadCalc builds the calculations. owned lists the member pod instances.
func (e *Evaluator) workloadCalc(w *member, owned []Instance) (calc, []*member) {
	set := map[[2]string]bool{}
	for _, o := range owned {
		set[[2]string{o.PodID, o.UID}] = true
	}
	var cs []*member
	desired := w.get("replicas.desired")
	// One synthetic member per pod instance, so presence is judged per pod.
	var pods []*member
	for k := range set {
		if e.stopped() {
			break
		}
		p := &member{res: Resource{ID: k[0], Kind: KindPod}, pod: k[0], inst: k[1], byRole: map[string]*track{}, seen: make([]int64, e.g.n+2)}
		merge := func(m *member) {
			for i, s := range m.seen {
				p.seen[i] = max(p.seen[i], s)
			}
			p.last = max(p.last, m.last)
		}
		if real := e.index[k]; real != nil {
			merge(real)
			for _, role := range []string{"cpu.usage", "memory.usage"} {
				if t := real.get(role); t != nil {
					p.byRole[role] = t
				}
			}
		}
		mine := e.kids[k]
		cs = append(cs, mine...)
		for _, c := range mine {
			merge(c)
		}
		// Each pod instance and role falls back on its own.
		for _, role := range []string{"cpu.usage", "memory.usage"} {
			if p.byRole[role] == nil {
				if t := e.fold(mine, role); t != nil {
					p.byRole[role] = t
				}
			}
		}
		pods = append(pods, p)
	}
	sortMembers(pods)
	sortMembers(cs)
	pg, cg := e.group(pods, desired), e.group(cs, desired)
	c := calc{}
	cg.resources(c, pg.usage, pg)
	cg.restarts(c)
	d, a := w.fn("replicas.desired", UnitCount), w.fn("replicas.available", UnitCount)
	c["replicas.desired"], c["replicas.available"] = d, a
	c["replicas.missing"] = func(i int) Measurement {
		return derive(UnitCount, func(v ...float64) float64 { return max(0, v[0]-v[1]) }, d(i), a(i))
	}
	return c, append(pods, cs...)
}

// fold combines the containers of one pod instance into a single track.
func (e *Evaluator) fold(ms []*member, role string) *track {
	var out *track
	for _, m := range ms {
		t := m.get(role)
		if t == nil || t.last == 0 {
			continue
		}
		if out == nil {
			out = newTrack(e.g, t.def, nil)
		}
		out.parts = append(out.parts, t)
		out.observe(t.first)
		out.observe(t.last)
		out.lastVal += t.lastVal
		for _, s := range t.cov {
			out.cov = out.cov.add(s[0], s[1])
		}
		if t.lastIv.b >= out.lastIv.b {
			out.lastIv = t.lastIv
		}
		for i, s := range t.slots {
			o := &out.slots[i]
			o.sum += s.sum
			o.reason = cmpOr(o.reason, s.reason)
			if s.lastAt != 0 {
				o.last += s.last
				o.lastAt = max(o.lastAt, s.lastAt)
				o.n = 1
			}
		}
	}
	if out != nil && out.lastIv.b != 0 {
		// The last rate of the pod is the sum of the containers still
		// reporting at that time.
		end, total := out.lastIv.b, 0.0
		for _, t := range out.parts {
			if iv := t.lastIv; iv.b != 0 && end-iv.b <= int64(Presence) {
				total += iv.inc / secs(iv.b-iv.a)
			}
		}
		out.lastIv.inc = total * secs(out.lastIv.b-out.lastIv.a)
	}
	return out
}

// Evaluate computes the measurements of r. owned is used for workloads only.
// With summary set only the list measurements are computed.
func (e *Evaluator) Evaluate(r Resource, owned []Instance, summary bool) Result {
	res, _ := e.EvaluateContext(context.Background(), r, owned, summary)
	return res
}

// EvaluateContext is Evaluate that stops when ctx ends and then returns no
// result.
func (e *Evaluator) EvaluateContext(ctx context.Context, r Resource, owned []Instance, summary bool) (Result, error) {
	e.ctx, e.err = ctx, nil
	defer func() { e.ctx, e.err = nil, nil }()
	if e.stopped() {
		return Result{}, e.err
	}
	res := e.evaluate(r, owned, summary)
	if e.stopped() {
		return Result{}, e.err
	}
	return res, nil
}

func (e *Evaluator) evaluate(r Resource, owned []Instance, summary bool) Result {
	ms := e.members[r.ID]
	if len(ms) == 0 && r.Kind == KindPod {
		// A pod may be known only through its containers.
		seen := map[string]bool{}
		for _, m := range e.kidsOf[r.ID] {
			if !seen[m.inst] {
				seen[m.inst] = true
				ms = append(ms, &member{res: r, pod: r.ID, inst: m.inst, first: m.first, byRole: map[string]*track{}, seen: m.seen})
			}
		}
		sort.SliceStable(ms, func(i, j int) bool { return ms[i].first < ms[j].first })
	}
	if len(ms) == 0 {
		ms = []*member{{res: r, pod: r.ID, byRole: map[string]*track{}, seen: make([]int64, e.g.n+2)}}
	}
	var c calc
	scope := ms
	switch r.Kind {
	case KindWorkload:
		var inner []*member
		c, inner = e.workloadCalc(ms[len(ms)-1], owned)
		scope = append(append([]*member{}, ms...), inner...)
	case KindPod:
		c = across(ms, e.podCalc)
		scope = append(append([]*member{}, ms...), e.kidsOf[r.ID]...)
	default:
		c = across(ms, leaf)
	}
	res := Result{Current: map[string]Measurement{}}
	cur := e.g.cur()
	if e.stopped() {
		return res
	}
	if summary {
		for _, n := range SummaryNames(r.Kind) {
			if e.stopped() {
				return res
			}
			res.Current[n] = c[n](cur)
		}
		return res
	}
	for n, f := range c {
		if e.stopped() {
			return res
		}
		res.Current[n] = f(cur)
	}
	if r.Kind == KindHost {
		res.Breakdowns = ms[0].breakdowns(cur)
	}
	for _, n := range charted[r.Kind] {
		s := Series{Metric: n, Unit: res.Current[n].Unit}
		for i := 0; i < e.g.n; i++ {
			if e.stopped() {
				return res
			}
			_, b := e.g.span(i)
			s.At = append(s.At, tm(b))
			s.Points = append(s.Points, c[n](i))
		}
		res.Series = append(res.Series, s)
	}
	ids := map[string]bool{}
	for _, m := range scope {
		ids[m.res.ID] = true
	}
	for _, ev := range e.events {
		if ids[ev.ResourceID] {
			res.Events = append(res.Events, ev)
		}
	}
	sort.Slice(res.Events, func(i, j int) bool {
		a, b := res.Events[i], res.Events[j]
		if !a.At.Equal(b.At) {
			return a.At.Before(b.At)
		}
		if a.ResourceID != b.ResourceID {
			return a.ResourceID < b.ResourceID
		}
		return a.Type < b.Type
	})
	return res
}

// Fresh reports whether a sample taken at last is current at ref.
func Fresh(last, ref time.Time) bool { return ref.Sub(last) <= Freshness }

// Unavailable is the summary of an item that was not computed.
func Unavailable(k Kind, reason string) map[string]Measurement {
	units := map[string]string{"cpu.usage": UnitCores, "cpu.utilization": UnitRatio, "memory.usage": UnitBytes,
		"memory.utilization": UnitRatio, "phase": UnitState, "replicas.desired": UnitCount, "replicas.available": UnitCount}
	out := map[string]Measurement{}
	for _, n := range SummaryNames(k) {
		out[n] = unknown(units[n], reason)
	}
	return out
}

// MarkStale turns the summary of a stale item into stale measurements.
func MarkStale(m map[string]Measurement, last time.Time) {
	for n, v := range m {
		switch {
		case v.Status == Stale:
		case v.known():
			l := v.Value
			m[n] = Measurement{Status: Stale, Unit: v.Unit, Reason: ReasonStale, ObservedAt: v.ObservedAt, LastValue: &l, Label: v.Label}
		default:
			m[n] = Measurement{Status: Stale, Unit: v.Unit, Reason: ReasonStale, ObservedAt: last}
		}
	}
}
