package apm

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Exception is one exception event of a span, sanitized before storage.
type Exception struct {
	Type    string
	Message string
	Stack   string
}

// MaxViewGroups bounds the distinct groups or series tracked by one query.
const MaxViewGroups = 1000

// ExceptionGroup counts the spans that raised one type and message.
type ExceptionGroup struct {
	Type     string
	Message  string
	Stack    string // of the latest occurrence
	Count    int
	LastSeen time.Time
	TraceID  string // of the latest occurrence
	SpanID   string
}

// ExceptionGroups groups the exceptions of spans. Producer retries of a span
// count once.
type ExceptionGroups struct {
	groups    map[[2]string]*ExceptionGroup
	seen      map[[2]string]bool
	truncated bool
}

// NewExceptionGroups returns an empty grouping.
func NewExceptionGroups() *ExceptionGroups {
	return &ExceptionGroups{groups: map[[2]string]*ExceptionGroup{}, seen: map[[2]string]bool{}}
}

// Add counts the exceptions of one span.
func (g *ExceptionGroups) Add(span Span) {
	id := [2]string{span.TraceID, span.SpanID}
	if g.seen[id] {
		return
	}
	g.seen[id] = true
	counted := map[[2]string]bool{} // Count is of spans, not events
	for _, e := range span.Exceptions {
		key := [2]string{e.Type, e.Message}
		if counted[key] {
			continue
		}
		counted[key] = true
		group := g.groups[key]
		if group == nil {
			if len(g.groups) >= MaxViewGroups {
				g.truncated = true
				continue
			}
			group = &ExceptionGroup{Type: e.Type, Message: e.Message}
			g.groups[key] = group
		}
		group.Count++
		if newer(span.Start, span.TraceID, group.LastSeen, group.TraceID) {
			group.LastSeen, group.TraceID, group.SpanID, group.Stack = span.Start, span.TraceID, span.SpanID, e.Stack
		}
	}
}

// List returns at most limit groups, the most frequent and recent first, and
// whether some were left out.
func (g *ExceptionGroups) List(limit int) ([]ExceptionGroup, bool) {
	out := make([]ExceptionGroup, 0, len(g.groups))
	for _, group := range g.groups {
		out = append(out, *group)
	}
	slices.SortFunc(out, func(a, b ExceptionGroup) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), b.LastSeen.Compare(a.LastSeen),
			strings.Compare(a.Type, b.Type), strings.Compare(a.Message, b.Message))
	})
	if len(out) > limit {
		return out[:limit], true
	}
	return out, g.truncated
}

func newer(at time.Time, id string, than time.Time, thanID string) bool {
	return than.IsZero() || at.After(than) || (at.Equal(than) && id > thanID)
}

// DatabaseKeys are the span attributes the database view reads.
func DatabaseKeys() []string {
	return []string{"db.system.name", "db.system", "db.query.text", "db.statement"}
}

// DatabaseGroup summarizes the calls of one statement. Spans can be sampled by
// the producer, so counts are of stored spans.
type DatabaseGroup struct {
	System    string
	Operation string
	Statement string // empty when it could not be stored safely
	Count     int
	Errors    int
	Average   Value  // seconds
	Maximum   Value  // seconds
	TraceID   string // of the slowest call
	SpanID    string

	total, max float64
	timed      int
}

// DatabaseGroups groups database client spans.
type DatabaseGroups struct {
	groups    map[[3]string]*DatabaseGroup
	seen      map[[2]string]bool
	truncated bool
}

// NewDatabaseGroups returns an empty grouping.
func NewDatabaseGroups() *DatabaseGroups {
	return &DatabaseGroups{groups: map[[3]string]*DatabaseGroup{}, seen: map[[2]string]bool{}}
}

// Add counts one database span. Spans stored without the sanitizing policy are
// ignored, so their statements are never shown.
func (g *DatabaseGroups) Add(span Span) {
	system := firstAttr(span.Attributes, "db.system.name", "db.system")
	id := [2]string{span.TraceID, span.SpanID}
	if !span.Sanitized || system == "" || g.seen[id] {
		return
	}
	g.seen[id] = true
	statement := firstAttr(span.Attributes, "db.query.text", "db.statement")
	operation := span.DisplayName()
	key := [3]string{system, operation, statement}
	group := g.groups[key]
	if group == nil {
		if len(g.groups) >= MaxViewGroups {
			g.truncated = true
			return
		}
		group = &DatabaseGroup{System: system, Operation: operation, Statement: statement}
		g.groups[key] = group
	}
	group.Count++
	if span.Status == SpanError {
		group.Errors++
	}
	duration := span.Duration().Value
	if duration != nil {
		group.total += *duration
		group.timed++
	}
	slower := duration != nil && (*duration > group.max || group.timed == 1)
	if slower {
		group.max = *duration
	}
	if slower || group.TraceID == "" {
		group.TraceID, group.SpanID = span.TraceID, span.SpanID
	}
}

// List returns at most limit statements, those with most total time first.
func (g *DatabaseGroups) List(limit int) ([]DatabaseGroup, bool) {
	out := make([]DatabaseGroup, 0, len(g.groups))
	for _, group := range g.groups {
		done := *group
		done.Average, done.Maximum = unknown(ReasonNoData), unknown(ReasonNoData)
		if done.timed > 0 {
			reason := ""
			if done.timed < done.Count {
				reason = ReasonInvalidPoints
			}
			done.Average = known(done.total/float64(done.timed), reason)
			done.Maximum = known(done.max, reason)
		}
		out = append(out, done)
	}
	slices.SortFunc(out, func(a, b DatabaseGroup) int {
		return cmp.Or(cmp.Compare(b.total, a.total), cmp.Compare(b.Count, a.Count), strings.Compare(a.System, b.System),
			strings.Compare(a.Operation, b.Operation), strings.Compare(a.Statement, b.Statement))
	})
	if len(out) > limit {
		return out[:limit], true
	}
	return out, g.truncated
}

// RuntimePrefixes are the metric name prefixes of the runtime view.
func RuntimePrefixes() []string { return []string{"jvm.", "go.", "process.runtime."} }

// RuntimeLabelPrefixes and RuntimeLabelKeys select the attributes that tell
// runtime series apart.
func RuntimeLabelPrefixes() []string { return []string{"jvm.", "go.", "cpu."} }

// RuntimeLabelKeys are the unprefixed attributes of process.runtime metrics.
func RuntimeLabelKeys() []string { return []string{"type", "pool", "state", "gc", "area"} }

// RuntimePoint is one gauge or sum observation of a runtime metric.
type RuntimePoint struct {
	SeriesID    string
	SourceID    string
	Name        string
	Unit        string
	Type        string
	Temporality Temporality
	Monotonic   bool
	Attributes  map[string]string
	Time        time.Time
	Value       float64
}

// RuntimeSample is the latest value of one step, at its observation time.
type RuntimeSample struct {
	At    time.Time
	Value float64
}

// RuntimeSeries is one runtime metric of one instance. Values are shown as
// reported: a monotonic sum is a total, and a delta sum is per interval.
// Latest, Minimum and Maximum cover every observation; a sample of a delta sum
// adds the intervals of its step, and any other sample is the latest one.
type RuntimeSeries struct {
	ID          string
	Latest      RuntimeSample
	Minimum     float64
	Maximum     float64
	Name        string
	Unit        string
	Type        string
	Temporality Temporality
	Monotonic   bool
	Instance    string
	Labels      map[string]string
	Samples     []RuntimeSample
}

// RuntimeCollector keeps one sample per series and step.
type RuntimeCollector struct {
	window    Window
	series    map[string]*runtimeState
	limit     int
	truncated bool
}

type runtimeState struct {
	RuntimeSeries
	buckets map[int]RuntimeSample
	seen    map[int64]bool // observation times; producers retry
}

// NewRuntimeCollector collects at most limit series over the window.
func NewRuntimeCollector(window Window, limit int) *RuntimeCollector {
	return &RuntimeCollector{window: window, series: map[string]*runtimeState{}, limit: limit}
}

// Add records a point inside the window. Repeated points keep one value.
func (c *RuntimeCollector) Add(p RuntimePoint) {
	if c.window.Step <= 0 || p.Time.Before(c.window.From) || p.Time.After(c.window.To) {
		return
	}
	state := c.series[p.SeriesID]
	if state == nil {
		if len(c.series) >= c.limit {
			c.truncated = true
			return
		}
		state = &runtimeState{buckets: map[int]RuntimeSample{}, seen: map[int64]bool{}, RuntimeSeries: RuntimeSeries{
			ID: p.SeriesID, Minimum: p.Value, Maximum: p.Value,
			Name: p.Name, Unit: p.Unit, Type: p.Type, Temporality: p.Temporality, Monotonic: p.Monotonic,
			Instance: cmp.Or(p.Attributes["service.instance.id"], p.SourceID), Labels: runtimeAttributes(p.Attributes),
		}}
		c.series[p.SeriesID] = state
	}
	at := p.Time.UnixNano()
	if state.seen[at] {
		return
	}
	state.seen[at] = true
	state.Minimum, state.Maximum = min(state.Minimum, p.Value), max(state.Maximum, p.Value)
	if state.Latest.At.IsZero() || p.Time.After(state.Latest.At) {
		state.Latest = RuntimeSample{At: p.Time, Value: p.Value}
	}
	bucket := min(int(p.Time.Sub(c.window.From)/c.window.Step), max(c.window.steps()-1, 0))
	last, ok := state.buckets[bucket]
	later := !ok || p.Time.After(last.At)
	switch {
	case p.Type == TypeSum && p.Temporality == Delta:
		if later {
			last.At = p.Time
		}
		state.buckets[bucket] = RuntimeSample{At: last.At, Value: last.Value + p.Value}
	case later:
		state.buckets[bucket] = RuntimeSample{At: p.Time, Value: p.Value}
	}
}

func runtimeAttributes(attrs map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range attrs {
		if slices.Contains(RuntimeLabelKeys(), key) ||
			slices.ContainsFunc(RuntimeLabelPrefixes(), func(p string) bool { return strings.HasPrefix(key, p) }) {
			out[key] = value
		}
	}
	return out
}

// Series returns the collected series ordered by name, labels and instance.
func (c *RuntimeCollector) Series() ([]RuntimeSeries, bool) {
	ids := make([]string, 0, len(c.series))
	for id := range c.series {
		ids = append(ids, id)
	}
	labels := func(s *runtimeState) string {
		keys := make([]string, 0, len(s.Labels))
		for key := range s.Labels {
			keys = append(keys, key+"="+s.Labels[key])
		}
		slices.Sort(keys)
		return strings.Join(keys, ",")
	}
	slices.SortFunc(ids, func(a, b string) int {
		x, y := c.series[a], c.series[b]
		return cmp.Or(strings.Compare(x.Name, y.Name), strings.Compare(labels(x), labels(y)),
			strings.Compare(x.Instance, y.Instance), strings.Compare(a, b))
	})
	out := make([]RuntimeSeries, 0, len(ids))
	for _, id := range ids {
		state := c.series[id]
		series := state.RuntimeSeries
		for _, sample := range state.buckets {
			series.Samples = append(series.Samples, sample)
		}
		slices.SortFunc(series.Samples, func(a, b RuntimeSample) int { return a.At.Compare(b.At) })
		out = append(out, series)
	}
	return out, c.truncated
}
