package apm

import (
	"context"
	"fmt"
	"testing"
	"time"
)

var traceStart = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func span(id, parent, service string, start time.Duration, length time.Duration) Span {
	return Span{
		TraceID: "trace", SpanID: id, ParentID: parent, Service: Service{Name: service},
		Name: id, Kind: KindServer, Status: SpanOK,
		Start: traceStart.Add(start), End: traceStart.Add(start + length), Sanitized: true,
	}
}

func TestBuildTraceKeepsParentLinks(t *testing.T) {
	view := BuildTrace([]Span{
		span("root", "", "java", 0, 40*time.Millisecond),
		span("child", "root", "go", 5*time.Millisecond, 10*time.Millisecond),
	})
	if view.Incomplete || len(view.Spans) != 2 || len(view.Roots) != 1 || view.Roots[0] != "root" {
		t.Fatalf("view=%+v", view)
	}
	if view.Spans[0].ParentStatus != ParentRoot || view.Spans[1].ParentStatus != ParentResolved || view.Spans[1].Depth != 1 {
		t.Fatalf("links=%+v", view.Spans)
	}
	if view.Spans[1].Duration().Value == nil || *view.Spans[1].Duration().Value != 0.01 {
		t.Fatalf("duration=%+v", view.Spans[1].Duration())
	}
}

func TestBuildTraceLabelsIncompleteEvidence(t *testing.T) {
	cases := map[string]struct {
		spans  []Span
		reason string
		check  func(TraceView) bool
	}{
		"orphan": {
			spans:  []Span{span("child", "missing", "go", 0, time.Millisecond)},
			reason: ReasonMissingParent,
			check:  func(v TraceView) bool { return v.Spans[0].ParentStatus == ParentMissing && v.Spans[0].Depth == 0 },
		},
		"clock skew": {
			spans: []Span{
				span("root", "", "java", 10*time.Millisecond, 20*time.Millisecond),
				span("child", "root", "go", 0, 5*time.Millisecond),
			},
			reason: ReasonClockSkew,
			check: func(v TraceView) bool {
				return v.Spans[0].SpanID == "child" && v.Spans[0].ClockSkew && v.Spans[0].Duration().Value != nil && *v.Spans[0].Duration().Value >= 0
			},
		},
		"self parent": {
			spans:  []Span{span("loop", "loop", "java", 0, time.Millisecond)},
			reason: ReasonCycle,
			check:  func(v TraceView) bool { return v.Spans[0].ParentStatus == ParentCycle },
		},
		"cycle": {
			spans: []Span{
				span("a", "b", "java", 0, time.Millisecond),
				span("b", "a", "go", time.Millisecond, time.Millisecond),
			},
			reason: ReasonCycle,
			check: func(v TraceView) bool {
				return len(v.Spans) == 2 && v.Spans[0].ParentStatus == ParentCycle && v.Spans[1].ParentStatus == ParentCycle
			},
		},
		"several roots": {
			spans: []Span{
				span("a", "", "java", 0, time.Millisecond),
				span("b", "", "go", time.Millisecond, time.Millisecond),
			},
			reason: ReasonMultipleRoots,
			check:  func(v TraceView) bool { return len(v.Roots) == 2 },
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			view := BuildTrace(tc.spans)
			if !view.Incomplete || !containsReason(view.Reasons, tc.reason) || !tc.check(view) {
				t.Fatalf("view=%+v", view)
			}
			for _, item := range view.Spans {
				if d := item.Duration(); d.Value != nil && *d.Value < 0 {
					t.Fatalf("negative duration %+v", d)
				}
			}
		})
	}
}

func TestBuildTraceDeduplicatesSpanIDs(t *testing.T) {
	first := span("same", "", "java", 0, time.Millisecond)
	later := first
	later.Start = first.Start.Add(time.Millisecond)
	later.Name = "other"
	view := BuildTrace([]Span{later, first})
	if len(view.Spans) != 1 || view.Spans[0].Name != "same" || view.Incomplete {
		t.Fatalf("view=%+v", view)
	}

	conflict := first
	conflict.Status = SpanError
	view = BuildTrace([]Span{first, conflict})
	if len(view.Spans) != 1 || !view.Incomplete || !containsReason(view.Reasons, ReasonDuplicateSpan) {
		t.Fatalf("conflict=%+v", view)
	}
}

func TestBuildTraceUnknownDuration(t *testing.T) {
	missingEnd := span("open", "", "java", 0, time.Millisecond)
	missingEnd.End = time.Time{}
	earlyEnd := span("bad", "", "java", 5*time.Millisecond, 0)
	earlyEnd.End = earlyEnd.Start.Add(-time.Millisecond)
	view := BuildTrace([]Span{missingEnd, earlyEnd})
	for _, item := range view.Spans {
		if item.Duration().Status != StatusUnknown || item.Duration().Value != nil {
			t.Fatalf("duration=%+v", item.Duration())
		}
	}
}

func TestSummarizeTrace(t *testing.T) {
	summary := SummarizeTrace([]Span{
		span("root", "", "java", 0, 30*time.Millisecond),
		span("child", "root", "go", 5*time.Millisecond, 10*time.Millisecond),
	})
	if summary.TraceID != "trace" || summary.SpanCount != 2 || summary.ServiceCount != 2 || summary.Incomplete {
		t.Fatalf("summary=%+v", summary)
	}
	if summary.Duration.Value == nil || *summary.Duration.Value != 0.03 {
		t.Fatalf("duration=%+v", summary.Duration)
	}
}

func TestBuildTraceDeepChainStaysLinear(t *testing.T) {
	const n = 8000
	spans := make([]Span, n)
	spans[0] = span("s0", "", "java", 0, time.Millisecond)
	for i := 1; i < n; i++ {
		spans[i] = span(fmt.Sprintf("s%d", i), fmt.Sprintf("s%d", i-1), "java", time.Duration(i)*time.Millisecond, time.Millisecond)
	}
	start := time.Now()
	view := BuildTrace(spans)
	elapsed := time.Since(start)
	if len(view.Spans) != n || view.Spans[n-1].Depth != n-1 || view.Incomplete {
		t.Fatalf("deep view spans=%d depth=%d incomplete=%t", len(view.Spans), view.Spans[n-1].Depth, view.Incomplete)
	}
	if elapsed > time.Second {
		t.Fatalf("deep reconstruction took %s", elapsed)
	}
}

func TestBuildTraceHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	view, err := BuildTraceContext(ctx, []Span{span("root", "", "java", 0, time.Millisecond)})
	if err == nil || len(view.Spans) != 0 {
		t.Fatalf("cancelled view=%+v err=%v", view, err)
	}
}

func TestBuildTraceDedupIgnoresArrivalOrderOnCompleteTies(t *testing.T) {
	first := span("same", "p1", "java", 0, time.Millisecond)
	first.Name = "same"
	second := first
	second.ParentID = "p2"
	left := BuildTrace([]Span{first, second})
	right := BuildTrace([]Span{second, first})
	if len(left.Spans) != 1 || len(right.Spans) != 1 || left.Spans[0].ParentID != right.Spans[0].ParentID {
		t.Fatalf("left=%+v right=%+v", left.Spans, right.Spans)
	}
	if !left.Incomplete || !containsReason(left.Reasons, ReasonDuplicateSpan) {
		t.Fatalf("conflict=%+v", left)
	}
}

func TestBuildTraceSeparatesCycleMembersFromDescendants(t *testing.T) {
	view := BuildTrace([]Span{
		span("a", "b", "java", 0, time.Millisecond),
		span("b", "a", "go", time.Millisecond, time.Millisecond),
		span("c", "b", "go", 2*time.Millisecond, time.Millisecond),
	})
	byID := map[string]LinkedSpan{}
	for _, item := range view.Spans {
		byID[item.SpanID] = item
	}
	if byID["a"].ParentStatus != ParentCycle || byID["b"].ParentStatus != ParentCycle {
		t.Fatalf("members=%+v", view.Spans)
	}
	if byID["c"].ParentStatus != ParentResolved || byID["c"].Depth != 1 {
		t.Fatalf("descendant=%+v", byID["c"])
	}
	if !view.Incomplete || !containsReason(view.Reasons, ReasonCycle) {
		t.Fatalf("view=%+v", view)
	}
}

func containsReason(reasons []string, want string) bool {
	for _, reason := range reasons {
		if reason == want {
			return true
		}
	}
	return false
}
