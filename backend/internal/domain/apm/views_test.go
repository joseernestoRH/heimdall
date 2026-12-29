package apm

import (
	"fmt"
	"testing"
	"time"
)

var viewStart = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func viewSpan(trace, id string, offset, length time.Duration, status string) Span {
	at := viewStart.Add(offset)
	return Span{TraceID: trace, SpanID: id, Start: at, End: at.Add(length), Status: status, Sanitized: true}
}

// US3.2.
func TestExceptionGroupsCountSpansOnceAndKeepTheLatestStack(t *testing.T) {
	g := NewExceptionGroups()
	add := func(trace string, offset time.Duration, exceptions ...Exception) {
		span := viewSpan(trace, "1", offset, time.Second, SpanError)
		span.Exceptions = exceptions
		g.Add(span)
	}
	boom := Exception{Type: "E", Message: "boom", Stack: "old"}
	add("t1", 0, boom)
	add("t2", time.Minute, Exception{Type: "E", Message: "boom", Stack: "new"})
	add("t2", time.Minute, Exception{Type: "E", Message: "boom", Stack: "new"}) // producer retry
	add("t3", 2*time.Minute, Exception{Type: "F", Message: "other"}, Exception{Type: "F", Message: "other"})

	got, truncated := g.List(10)
	if truncated || len(got) != 2 {
		t.Fatalf("groups=%#v truncated=%t", got, truncated)
	}
	want := ExceptionGroup{Type: "E", Message: "boom", Stack: "new", Count: 2, LastSeen: viewStart.Add(time.Minute), TraceID: "t2", SpanID: "1"}
	if got[0] != want {
		t.Fatalf("first=%#v", got[0])
	}
	if got[1].Count != 1 {
		t.Fatalf("repeated event counted twice: %#v", got[1])
	}
	if limited, cut := g.List(1); !cut || len(limited) != 1 {
		t.Fatalf("limited=%#v cut=%t", limited, cut)
	}
}

func TestExceptionGroupsAreBounded(t *testing.T) {
	g := NewExceptionGroups()
	for i := range MaxViewGroups + 1 {
		span := viewSpan(fmt.Sprint(i), "1", 0, time.Second, SpanError)
		span.Exceptions = []Exception{{Type: fmt.Sprint(i)}}
		g.Add(span)
	}
	got, truncated := g.List(MaxViewGroups + 10)
	if !truncated || len(got) != MaxViewGroups {
		t.Fatalf("groups=%d truncated=%t", len(got), truncated)
	}
}

// US3.3.
func TestDatabaseGroupsOrderByTotalTimeAndLinkTheSlowestCall(t *testing.T) {
	g := NewDatabaseGroups()
	call := func(trace, statement string, length time.Duration, status string) Span {
		span := viewSpan(trace, "1", 0, length, status)
		span.Name = "SELECT orders"
		span.Attributes = map[string]string{"db.system.name": "postgresql", "db.query.text": statement}
		return span
	}
	g.Add(call("fast", "SELECT ?", time.Millisecond, SpanUnset))
	g.Add(call("slow", "SELECT ?", 3*time.Second, SpanError))
	g.Add(call("slow", "SELECT ?", 3*time.Second, SpanError)) // producer retry
	g.Add(call("other", "DELETE ?", time.Second, SpanUnset))
	legacy := call("legacy", "SELECT 'secret'", time.Hour, SpanUnset)
	legacy.Sanitized = false
	g.Add(legacy)
	untimed := call("untimed", "UPDATE ?", 0, SpanUnset)
	untimed.End = time.Time{}
	g.Add(untimed)

	got, _ := g.List(10)
	if len(got) != 3 || got[0].Statement != "SELECT ?" || got[0].Count != 2 || got[0].Errors != 1 || got[0].TraceID != "slow" ||
		*got[0].Average.Value != 1.5005 || *got[0].Maximum.Value != 3 {
		t.Fatalf("groups=%#v", got)
	}
	if got[2].Statement != "UPDATE ?" || got[2].Average.Status != StatusUnknown || got[2].TraceID != "untimed" {
		t.Fatalf("untimed=%#v", got[2])
	}
}

// US3.1 and US3.4.
func TestRuntimeCollectorKeepsTheLatestValuePerStep(t *testing.T) {
	window := Window{From: viewStart, To: viewStart.Add(time.Minute), Step: 30 * time.Second}
	c := NewRuntimeCollector(window, 2)
	point := func(id, name, pool string, offset time.Duration, value float64) RuntimePoint {
		return RuntimePoint{SeriesID: id, Name: name, Unit: "By", Type: TypeGauge, Time: viewStart.Add(offset), Value: value,
			Attributes: map[string]string{"jvm.memory.pool.name": pool, "service.instance.id": "i-1", "host.name": "private"}}
	}
	c.Add(point("b", "jvm.memory.used", "old", 5*time.Second, 1))
	c.Add(point("a", "jvm.memory.used", "eden", 20*time.Second, 3))
	c.Add(point("a", "jvm.memory.used", "eden", 10*time.Second, 2)) // late point
	c.Add(point("a", "jvm.memory.used", "eden", 60*time.Second, 4))
	c.Add(point("a", "jvm.memory.used", "eden", 61*time.Second, 9)) // outside
	c.Add(point("c", "jvm.threads", "", 0, 1))                      // over the limit

	got, truncated := c.Series()
	if !truncated || len(got) != 2 || got[0].Labels["jvm.memory.pool.name"] != "eden" || got[0].Instance != "i-1" || len(got[0].Labels) != 1 {
		t.Fatalf("series=%#v truncated=%t", got, truncated)
	}
	if s := got[0].Samples; len(s) != 2 || s[0].Value != 3 || s[1].Value != 4 {
		t.Fatalf("samples=%#v", s)
	}
	if empty, cut := NewRuntimeCollector(window, 2).Series(); len(empty) != 0 || cut {
		t.Fatalf("empty=%#v", empty)
	}
}

// Extremes cover every observation, and delta intervals of a step are added.
func TestRuntimeCollectorKeepsExtremesAndAddsDeltaIntervals(t *testing.T) {
	c := NewRuntimeCollector(Window{From: viewStart, To: viewStart.Add(time.Minute), Step: time.Minute}, 5)
	for i, value := range []float64{100, 4000, 1, 50} {
		at := viewStart.Add(time.Duration(i+1) * time.Second)
		c.Add(RuntimePoint{SeriesID: "g", Name: "a", Type: TypeGauge, Time: at, Value: value,
			Attributes: map[string]string{"pool": "eden"}})
		delta := RuntimePoint{SeriesID: "d", Name: "b", Type: TypeSum, Temporality: Delta, Time: at, Value: value}
		c.Add(delta)
		c.Add(delta) // producer retry
	}
	got, _ := c.Series()
	gauge, delta := got[0], got[1]
	if gauge.Minimum != 1 || gauge.Maximum != 4000 || gauge.Latest.Value != 50 || gauge.Samples[0].Value != 50 ||
		gauge.ID != "g" || gauge.Labels["pool"] != "eden" {
		t.Fatalf("gauge=%#v", gauge)
	}
	if len(delta.Samples) != 1 || delta.Samples[0].Value != 4151 || delta.Maximum != 4000 || delta.Latest.Value != 50 {
		t.Fatalf("delta=%#v", delta)
	}
}
