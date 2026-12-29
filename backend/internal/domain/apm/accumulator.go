package apm

import (
	"cmp"
	"slices"
	"sort"
	"time"
)

// Lookback is how far before the window points are read, as a cumulative
// baseline and to learn overlaps and the export interval.
const Lookback = 5 * time.Minute

// Window selects points in (From, To]. Step 0 disables the time series.
type Window struct {
	From time.Time
	To   time.Time
	Step time.Duration
}

func (w Window) steps() int {
	if w.Step <= 0 {
		return 0
	}
	return int((w.To.Sub(w.From) + w.Step - 1) / w.Step)
}

// Step is one bucket of the time series, identified by its end.
type Step struct {
	At         time.Time
	Rate       Value
	ErrorRatio Value
	P95        Value
}

// Accumulator consumes points ordered by series, start time and time. Its memory
// grows with series, steps and buckets, not with the number of points.
type Accumulator struct {
	window    Window
	series    map[string]*seriesState
	groups    map[string]*group
	producers map[string]*producer

	pending    Point
	hasPending bool
	conflict   bool

	stream     *stream
	lastSample time.Time
	mergedTail bool
}

type seriesState struct {
	group   string
	outcome outcome
	scale   float64 // 0 means the unit is missing or not supported

	// producer is nil when no chart is built. An observer is a series left out
	// of the result that still shows how often its producer exports.
	producer *producer
	observer bool

	deltaEnd   time.Time // latest end of any delta point of the series
	countedEnd time.Time // latest end of a counted delta point
	doubted    bool      // a delta point of the series was ambiguous
	// unmeasured is the time of the first counted delta point without a start.
	unmeasured time.Time
}

// producer holds what is known about how often one resource exports. All its
// series share that interval.
type producer struct {
	measured cadence
	// age is the shortest time from a cumulative start to the first point
	// counted from zero. SDKs give late series the start of the instrument, so
	// age is only an upper bound, used when nothing was measured.
	age    time.Duration
	active bool // a selected series has a point inside the window
}

func (pr *producer) interval() time.Duration {
	if pr.measured.seen > 0 {
		return pr.measured.median()
	}
	return pr.age
}

const cadenceSamples = 128

// cadence keeps a bounded, even sample of the observed export intervals.
type cadence struct {
	samples []time.Duration
	seen    int
}

func (c *cadence) observe(interval time.Duration) {
	if interval <= 0 {
		return
	}
	c.seen++
	if len(c.samples) < cadenceSamples {
		c.samples = append(c.samples, interval)
		return
	}
	// Deterministic reservoir sampling, so every part of the window weighs alike.
	h := uint64(c.seen) * 0x9E3779B97F4A7C15
	h ^= h >> 29
	h *= 0xBF58476D1CE4E5B9
	h ^= h >> 32
	if slot := int(h % uint64(c.seen)); slot < cadenceSamples {
		c.samples[slot] = interval
	}
}

// median ignores one short flush or one outage.
func (c *cadence) median() time.Duration {
	if len(c.samples) == 0 {
		return 0
	}
	sorted := slices.Clone(c.samples)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func (s *seriesState) observe(interval time.Duration) {
	if s.producer != nil {
		s.producer.measured.observe(interval)
	}
}

type group struct {
	total aggregate
	steps []aggregate
}

type aggregate struct {
	present bool
	counted bool

	requests     uint64
	errors       uint64
	unclassified uint64

	ambiguous       bool
	unsupportedType bool
	unsupportedUnit bool
	invalid         bool
	missingBaseline bool
	unknownInterval bool

	dist distribution
}

type increment struct {
	at      time.Time
	count   uint64
	bounds  []float64
	counts  []uint64
	invalid bool
	doubted bool // an earlier interval of the same stream was ambiguous
}

// stream holds the sums of one cumulative (series, start) pair until it is known
// whether they may be counted. Its size does not depend on the number of points.
type stream struct {
	seriesID string
	start    time.Time
	state    *seriesState
	prev     *Point
	doubted  bool
	sums     group
}

// NewAccumulator prepares one computation. groupOf assigns a series to a result
// group or excludes it. A stable metric name wins over its old name for the same
// service, instance and protocol. Series whose points are all before the window,
// read only as baselines, are left out.
func NewAccumulator(window Window, list []Series, groupOf func(Series) (string, bool)) *Accumulator {
	a := &Accumulator{window: window, series: map[string]*seriesState{}, groups: map[string]*group{}, producers: map[string]*producer{}}
	all := list
	list = slices.DeleteFunc(slices.Clone(list), func(s Series) bool {
		return !s.Latest.IsZero() && !s.Latest.After(window.From)
	})
	stable := map[string]bool{}
	for _, s := range list {
		if m, ok := durationMetrics[s.Metric]; ok && m.stable && s.Type == TypeHistogram {
			stable[dedupScope(s, m.protocol)] = true
		}
	}
	for _, s := range list {
		m, ok := durationMetrics[s.Metric]
		if !ok || (!m.stable && stable[dedupScope(s, m.protocol)]) {
			continue
		}
		key, include := groupOf(s)
		if !include {
			continue
		}
		switch s.Type {
		case TypeHistogram:
			a.group(key)
			state := &seriesState{group: key, outcome: classify(s), scale: unitScale(s.Unit)}
			if window.Step > 0 {
				id := producerOf(s)
				if a.producers[id] == nil {
					a.producers[id] = &producer{}
				}
				state.producer = a.producers[id]
			}
			a.series[s.ID] = state
		case TypeExponentialHistogram, TypeSummary:
			g := a.group(key)
			g.total.unsupportedType = true
			for i := range g.steps {
				g.steps[i].unsupportedType = true
			}
		}
	}
	if len(a.producers) > 0 {
		for _, s := range all {
			if _, ok := durationMetrics[s.Metric]; !ok || s.Type != TypeHistogram || a.series[s.ID] != nil {
				continue
			}
			if pr := a.producers[producerOf(s)]; pr != nil {
				a.series[s.ID] = &seriesState{producer: pr, observer: true}
			}
		}
	}
	return a
}

// producerOf names the resource that exports a series. Without a source the
// series stands alone.
func producerOf(s Series) string {
	source := s.SourceID
	if source == "" {
		source = "\x00" + s.ID
	}
	return s.Service.Namespace + "\x00" + s.Service.Name + "\x00" + s.Service.Environment + "\x00" + source
}

func dedupScope(s Series, protocol string) string {
	instance := s.Attributes["service.instance.id"]
	if instance == "" {
		instance = s.SourceID
	}
	return s.Service.Namespace + "\x00" + s.Service.Name + "\x00" + s.Service.Environment + "\x00" + instance + "\x00" + protocol
}

// unitScale converts a duration unit to seconds. A missing unit is not guessed.
func unitScale(unit string) float64 {
	switch unit {
	case "s":
		return 1
	case "ms":
		return 0.001
	default:
		return 0
	}
}

func (a *Accumulator) group(key string) *group {
	g := a.groups[key]
	if g == nil {
		g = &group{steps: make([]aggregate, a.window.steps())}
		a.groups[key] = g
	}
	return g
}

// Add consumes the next point. Points with the same series, start time and time
// count once; when they differ the higher count wins and the result is partial.
// The winner does not depend on the order the points arrive in.
func (a *Accumulator) Add(p Point) {
	if a.series[p.SeriesID] == nil || p.State == PointNoValue {
		return
	}
	if a.hasPending && a.pending.SeriesID == p.SeriesID && a.pending.Start.Equal(p.Start) && a.pending.Time.Equal(p.Time) {
		order := cmp.Or(cmp.Compare(p.Count, a.pending.Count), slices.Compare(p.Counts, a.pending.Counts),
			slices.Compare(p.Bounds, a.pending.Bounds), cmp.Compare(p.State, a.pending.State),
			cmp.Compare(p.Temporality, a.pending.Temporality))
		if order != 0 {
			a.conflict = true
		}
		if order > 0 {
			a.pending = p
		}
		return
	}
	a.flushPoint()
	a.pending, a.hasPending = p, true
}

// Close finishes the last point and stream. Call it once, after the last Add.
func (a *Accumulator) Close() {
	a.flushPoint()
	a.flushStream()
	a.markUnknownIntervals()
	a.widenSteps()
}

// markUnknownIntervals flags the step of a startless delta point when its
// producer never showed an export interval.
func (a *Accumulator) markUnknownIntervals() {
	for _, s := range a.series {
		if !s.unmeasured.IsZero() && s.producer.measured.seen == 0 {
			a.apply(s, s.unmeasured, func(g *aggregate) { g.unknownInterval = true })
		}
	}
}

// widenSteps merges steps shorter than the export interval of the slowest
// producer. A step that holds the export of one instance and not of another
// would show a wrong rate.
func (a *Accumulator) widenSteps() {
	if a.window.Step <= 0 {
		return
	}
	var interval time.Duration
	for _, pr := range a.producers {
		if pr.active {
			interval = max(interval, pr.interval())
		}
	}
	if interval <= 0 {
		return
	}
	// Exports are rarely exact, so the interval is read to the second.
	factor := int((interval.Round(time.Second) + a.window.Step - 1) / a.window.Step)
	if factor > 1 {
		a.window.Step *= time.Duration(factor)
		for _, g := range a.groups {
			steps := make([]aggregate, a.window.steps())
			for i, step := range g.steps {
				steps[i/factor].merge(step)
			}
			g.steps = steps
		}
	}
	a.mergeShortTail(interval)
}

// mergeShortTail joins a last step shorter than the export interval to the one before it.
func (a *Accumulator) mergeShortTail(interval time.Duration) {
	n := a.window.steps()
	if n < 2 {
		return
	}
	lastStart := a.window.From.Add(time.Duration(n-1) * a.window.Step)
	if a.window.To.Sub(lastStart) >= interval.Round(time.Second) {
		return
	}
	for _, g := range a.groups {
		if len(g.steps) < n {
			continue
		}
		g.steps[n-2].merge(g.steps[n-1])
		g.steps = g.steps[:n-1]
	}
	a.mergedTail = true
}

func (a *Accumulator) flushPoint() {
	if !a.hasPending {
		return
	}
	p, conflict := a.pending, a.conflict
	a.hasPending, a.conflict = false, false
	if p.Time.After(a.window.To) || p.Time.Before(a.window.From.Add(-Lookback)) {
		return
	}
	state := a.series[p.SeriesID]
	inWindow := p.Time.After(a.window.From)
	conflict = conflict && inWindow && !state.observer
	if inWindow && !state.observer {
		if p.Time.After(a.lastSample) {
			a.lastSample = p.Time
		}
		if state.producer != nil {
			state.producer.active = true
		}
	}
	switch p.Temporality {
	case Delta:
		a.flushStream()
		a.addDelta(state, p, inWindow, conflict)
	case Cumulative:
		a.addCumulative(state, p, inWindow, conflict)
	default:
		if inWindow && !state.observer {
			a.apply(state, p.Time, func(g *aggregate) {
				g.present, g.invalid = true, true
				g.ambiguous = g.ambiguous || conflict
			})
		}
	}
}

func (a *Accumulator) addDelta(state *seriesState, p Point, inWindow, conflict bool) {
	hasStart := !p.Start.IsZero()
	// A delta states its own interval. The gap to the previous point is used
	// only without one, because sparse series skip idle intervals.
	switch {
	case hasStart && p.Start.Before(p.Time):
		state.observe(p.Time.Sub(p.Start))
	default:
		if !state.deltaEnd.IsZero() {
			state.observe(p.Time.Sub(state.deltaEnd))
		}
		if inWindow && !state.observer && state.producer != nil && state.unmeasured.IsZero() {
			state.unmeasured = p.Time
		}
	}
	overlap := hasStart && p.Start.Before(state.deltaEnd)
	if p.Time.After(state.deltaEnd) {
		state.deltaEnd = p.Time
	}
	if state.observer {
		return
	}
	if !inWindow {
		// Ordered by start, a lookback point can follow the counted point that covers it.
		if hasStart && p.Start.Before(state.countedEnd) {
			state.doubted = true
			a.apply(state, state.countedEnd, func(g *aggregate) { g.ambiguous = true })
		}
		return
	}
	if p.Time.After(state.countedEnd) {
		state.countedEnd = p.Time
	}
	state.doubted = state.doubted || overlap || conflict
	a.apply(state, p.Time, func(g *aggregate) {
		g.present = true
		g.ambiguous = g.ambiguous || overlap || conflict
	})
	a.count(a.groups[state.group], state, increment{at: p.Time, count: p.Count, bounds: p.Bounds, counts: p.Counts,
		invalid: p.State == PointInvalid, doubted: state.doubted})
}

func (a *Accumulator) addCumulative(state *seriesState, p Point, inWindow, conflict bool) {
	if a.stream == nil || a.stream.seriesID != p.SeriesID || !a.stream.start.Equal(p.Start) {
		a.flushStream()
		a.stream = &stream{seriesID: p.SeriesID, start: p.Start, state: state}
		if !state.observer {
			a.stream.sums.steps = make([]aggregate, a.window.steps())
		}
	}
	s := a.stream
	prev := s.prev
	s.prev = &p
	if prev != nil {
		state.observe(p.Time.Sub(prev.Time))
	}
	if !inWindow {
		return
	}
	// A start equal to the time means the start is unknown.
	fromZero := prev == nil && !p.Start.IsZero() && !p.Start.Before(a.window.From) && p.Start.Before(p.Time)
	if pr := state.producer; fromZero && pr != nil {
		if age := p.Time.Sub(p.Start); pr.age == 0 || age < pr.age {
			pr.age = age
		}
	}
	if state.observer {
		return
	}
	// A lower count with the same start is not a restart. The interval adds
	// nothing; the lower point is the baseline for later points.
	dropped := prev != nil && p.Count < prev.Count
	s.doubted = s.doubted || dropped || conflict
	a.applyTo(&s.sums, p.Time, func(g *aggregate) {
		g.present = true
		g.ambiguous = g.ambiguous || dropped || conflict
	})
	if dropped {
		return
	}
	inc := increment{at: p.Time, invalid: p.State == PointInvalid, doubted: s.doubted}
	switch {
	case prev != nil:
		inc.count = p.Count - prev.Count
		inc.invalid = inc.invalid || prev.State == PointInvalid
		if !inc.invalid && slices.Equal(prev.Bounds, p.Bounds) && len(prev.Counts) == len(p.Counts) {
			inc.bounds = p.Bounds
			inc.counts = make([]uint64, len(p.Counts))
			bucketDrop := false
			for i := range p.Counts {
				if p.Counts[i] < prev.Counts[i] {
					bucketDrop = true
					continue
				}
				inc.counts[i] = p.Counts[i] - prev.Counts[i]
			}
			if bucketDrop {
				inc.bounds, inc.counts = nil, nil
			}
		}
	case fromZero:
		inc.count, inc.bounds, inc.counts = p.Count, p.Bounds, p.Counts
	default:
		a.applyTo(&s.sums, p.Time, func(g *aggregate) { g.missingBaseline = true })
		return
	}
	a.count(&s.sums, state, inc)
}

func (a *Accumulator) flushStream() {
	s := a.stream
	if s == nil {
		return
	}
	a.stream = nil
	if s.state.observer {
		return
	}
	// A missing start stays ambiguous for the whole stream. A drop already
	// marked the interval it ended, and counted increments stay in the result.
	ambiguous := s.start.IsZero()
	g := a.groups[s.state.group]
	merge := func(into *aggregate, from aggregate) {
		if !from.present {
			return
		}
		into.present = true
		into.ambiguous = into.ambiguous || ambiguous
		into.merge(from)
	}
	merge(&g.total, s.sums.total)
	for i := range s.sums.steps {
		merge(&g.steps[i], s.sums.steps[i])
	}
}

func (g *aggregate) merge(from aggregate) {
	g.present = g.present || from.present
	g.counted = g.counted || from.counted
	g.requests += from.requests
	g.errors += from.errors
	g.unclassified += from.unclassified
	g.ambiguous = g.ambiguous || from.ambiguous
	g.unsupportedType = g.unsupportedType || from.unsupportedType
	g.unsupportedUnit = g.unsupportedUnit || from.unsupportedUnit
	g.invalid = g.invalid || from.invalid
	g.missingBaseline = g.missingBaseline || from.missingBaseline
	g.unknownInterval = g.unknownInterval || from.unknownInterval
	g.dist.incompatible = g.dist.incompatible || from.dist.incompatible
	g.dist.add(from.dist.bounds, from.dist.counts)
}

func (a *Accumulator) apply(state *seriesState, at time.Time, change func(*aggregate)) {
	a.applyTo(a.groups[state.group], at, change)
}

func (a *Accumulator) applyTo(g *group, at time.Time, change func(*aggregate)) {
	change(&g.total)
	if len(g.steps) > 0 {
		index := int((at.Sub(a.window.From) - 1) / a.window.Step)
		if index >= 0 && index < len(g.steps) {
			change(&g.steps[index])
		}
	}
}

func (a *Accumulator) count(into *group, state *seriesState, inc increment) {
	bounds := inc.bounds
	if state.scale != 0 && state.scale != 1 {
		bounds = make([]float64, len(inc.bounds))
		for i, v := range inc.bounds {
			bounds[i] = v / (1 / state.scale)
		}
	}
	a.applyTo(into, inc.at, func(g *aggregate) {
		g.counted = true
		// A zero increase after an ambiguous interval of the same stream is not verified idle.
		if inc.count == 0 && inc.doubted {
			g.ambiguous = true
		}
		g.requests += inc.count
		switch state.outcome {
		case outcomeError:
			g.errors += inc.count
		case outcomeMissing:
			g.unclassified += inc.count
		}
		switch {
		case inc.invalid:
			g.invalid = true
		case state.scale == 0:
			g.unsupportedUnit = true
		case inc.count > 0 && len(inc.counts) == 0:
			g.dist.incompatible = true
		default:
			g.dist.add(bounds, inc.counts)
		}
	})
}

// Keys returns the result groups in order.
func (a *Accumulator) Keys() []string {
	keys := make([]string, 0, len(a.groups))
	for key := range a.groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// LastSample is the time of the newest point used inside the window.
func (a *Accumulator) LastSample() time.Time { return a.lastSample }

// Summary returns the values of one group over the whole window.
func (a *Accumulator) Summary(key string) Summary {
	g := a.groups[key]
	if g == nil {
		return UnknownSummary(ReasonNoData)
	}
	return g.total.summary(a.window.To.Sub(a.window.From))
}

// Steps returns the time series of one group.
func (a *Accumulator) Steps(key string) []Step {
	n := a.window.steps()
	if a.mergedTail && n > 0 {
		n--
	}
	out := make([]Step, n)
	g := a.groups[key]
	for i := range out {
		start := a.window.From.Add(time.Duration(i) * a.window.Step)
		end := start.Add(a.window.Step)
		if end.After(a.window.To) || (a.mergedTail && i == n-1) {
			end = a.window.To
		}
		summary := UnknownSummary(ReasonNoData)
		if g != nil && i < len(g.steps) {
			summary = g.steps[i].summary(end.Sub(start))
			// The window length is known; a step rate is not, when the sample interval is not.
			if g.steps[i].unknownInterval && summary.Rate.Status != StatusUnknown {
				summary.Rate = unknown(ReasonMissingBaseline)
			}
		}
		out[i] = Step{At: end, Rate: summary.Rate, ErrorRatio: summary.ErrorRatio, P95: summary.P95}
	}
	return out
}

func (g *aggregate) issue() string {
	switch {
	case g.ambiguous:
		return ReasonAmbiguousSeries
	case g.unsupportedType:
		return ReasonUnsupportedType
	case g.missingBaseline:
		return ReasonMissingBaseline
	default:
		return ""
	}
}

func (g *aggregate) summary(length time.Duration) Summary {
	issue := g.issue()
	// Zero counted requests after an ambiguous interval are not a verified idle rate.
	if !g.counted || (g.requests == 0 && g.ambiguous) {
		switch {
		case issue != "":
			return UnknownSummary(issue)
		case g.invalid:
			return UnknownSummary(ReasonInvalidPoints)
		default:
			return UnknownSummary(ReasonNoData)
		}
	}
	countIssue := issue
	if countIssue == "" && g.invalid {
		countIssue = ReasonInvalidPoints
	}
	errorIssue := countIssue
	if errorIssue == "" && g.unclassified > 0 {
		errorIssue = ReasonMissingStatus
	}
	out := Summary{
		Requests: known(float64(g.requests), countIssue),
		Errors:   known(float64(g.errors), errorIssue),
		Rate:     known(float64(g.requests)/length.Seconds(), countIssue),
	}
	if g.requests == 0 {
		out.ErrorRatio = unknown(ReasonNoRequests)
	} else {
		out.ErrorRatio = known(float64(g.errors)/float64(g.requests), errorIssue)
	}
	out.P50, out.P95, out.P99 = g.latency(0.50, countIssue), g.latency(0.95, countIssue), g.latency(0.99, countIssue)
	return out
}

func (g *aggregate) latency(q float64, issue string) Value {
	switch {
	case g.dist.incompatible:
		return unknown(ReasonIncompatibleBuckets)
	case g.unsupportedUnit:
		return unknown(ReasonUnsupportedUnit)
	}
	value, atLeast, ok := quantile(q, g.dist.bounds, g.dist.counts)
	if !ok {
		switch {
		case g.invalid:
			return unknown(ReasonInvalidPoints)
		case g.requests == 0:
			return unknown(ReasonNoRequests)
		default:
			return unknown(ReasonIncompatibleBuckets)
		}
	}
	out := known(value, issue)
	out.AtLeast = atLeast
	return out
}
