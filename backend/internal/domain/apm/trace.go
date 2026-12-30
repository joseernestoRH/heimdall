package apm

import (
	"cmp"
	"slices"
	"strings"
	"time"
)

// Parent status of one span inside its trace.
const (
	ParentRoot     = "root"
	ParentResolved = "resolved"
	ParentMissing  = "missing"
	ParentCycle    = "cycle"
)

// Reasons that make a trace incomplete.
const (
	ReasonMissingParent   = "missing_parent"
	ReasonDuplicateSpan   = "duplicate_span"
	ReasonCycle           = "cycle"
	ReasonClockSkew       = "clock_skew"
	ReasonMultipleRoots   = "multiple_roots"
	ReasonTruncated       = "truncated"
	ReasonUnknownCoverage = "unknown"
)

// LinkedSpan is one deduplicated span with its place in the observed hierarchy.
type LinkedSpan struct {
	Span
	ParentStatus string
	Depth        int
	ClockSkew    bool
}

// TraceView is the hierarchy of one owner trace. Arrival order does not change it.
type TraceView struct {
	Spans      []LinkedSpan
	Roots      []string
	Incomplete bool
	Reasons    []string
}

// TraceSummary is one search hit.
type TraceSummary struct {
	TraceID      string
	StartedAt    time.Time
	Duration     Value
	Status       string
	SpanCount    int
	ServiceCount int
	Incomplete   bool
}

// EnrichmentKeys are the only span attributes trace detail may return.
func EnrichmentKeys() []string {
	return []string{"peer.service", "server.address"}
}

// BuildTrace deduplicates spans and labels parents, cycles, roots and clock skew.
func BuildTrace(spans []Span) TraceView {
	kept, conflict := dedupSpans(spans)
	byID := make(map[string]Span, len(kept))
	for _, item := range kept {
		byID[item.SpanID] = item
	}
	view := TraceView{Spans: make([]LinkedSpan, 0, len(kept))}
	reasons := map[string]bool{}
	if conflict {
		reasons[ReasonDuplicateSpan] = true
	}
	for _, item := range kept {
		linked := LinkedSpan{Span: item, ParentStatus: ParentRoot}
		switch {
		case item.ParentID == "":
			linked.ParentStatus = ParentRoot
			view.Roots = append(view.Roots, item.SpanID)
		case item.ParentID == item.SpanID || reaches(item.SpanID, item.ParentID, byID):
			linked.ParentStatus = ParentCycle
			reasons[ReasonCycle] = true
		case byID[item.ParentID].SpanID == "":
			linked.ParentStatus = ParentMissing
			reasons[ReasonMissingParent] = true
			view.Roots = append(view.Roots, item.SpanID)
		default:
			linked.ParentStatus = ParentResolved
			parent := byID[item.ParentID]
			linked.Depth = depthOf(item, byID)
			if item.Start.Before(parent.Start) {
				linked.ClockSkew = true
				reasons[ReasonClockSkew] = true
			}
		}
		view.Spans = append(view.Spans, linked)
	}
	if len(view.Roots) > 1 {
		reasons[ReasonMultipleRoots] = true
	}
	slices.SortFunc(view.Spans, func(a, b LinkedSpan) int {
		return cmp.Or(a.Start.Compare(b.Start), strings.Compare(a.SpanID, b.SpanID))
	})
	slices.Sort(view.Roots)
	view.Reasons = sortedReasons(reasons)
	view.Incomplete = len(view.Reasons) > 0
	return view
}

// SummarizeTrace describes one trace for search.
func SummarizeTrace(spans []Span) TraceSummary {
	view := BuildTrace(spans)
	out := TraceSummary{Incomplete: view.Incomplete, SpanCount: len(view.Spans), Status: SpanUnset, Duration: unknown(ReasonNoData)}
	services := map[Service]bool{}
	var start, end time.Time
	for _, item := range view.Spans {
		if out.TraceID == "" {
			out.TraceID = item.TraceID
		}
		services[item.Service] = true
		if start.IsZero() || item.Start.Before(start) {
			start = item.Start
		}
		if !item.End.IsZero() && (end.IsZero() || item.End.After(end)) {
			end = item.End
		}
		if item.Status == SpanError {
			out.Status = SpanError
		} else if out.Status == SpanUnset && item.Status == SpanOK {
			out.Status = SpanOK
		}
	}
	out.StartedAt = start
	out.ServiceCount = len(services)
	if !start.IsZero() && !end.IsZero() && !end.Before(start) {
		out.Duration = known(end.Sub(start).Seconds(), "")
	} else if !end.IsZero() && end.Before(start) {
		out.Duration = unknown(ReasonInvalidPoints)
	}
	return out
}

func dedupSpans(spans []Span) ([]Span, bool) {
	grouped := map[string][]Span{}
	order := []string{}
	for _, item := range spans {
		if item.SpanID == "" {
			continue
		}
		if _, ok := grouped[item.SpanID]; !ok {
			order = append(order, item.SpanID)
		}
		grouped[item.SpanID] = append(grouped[item.SpanID], item)
	}
	out := make([]Span, 0, len(order))
	conflict := false
	for _, id := range order {
		copies := grouped[id]
		slices.SortStableFunc(copies, func(a, b Span) int {
			return cmp.Or(a.Start.Compare(b.Start), b.End.Compare(a.End), strings.Compare(a.Name, b.Name))
		})
		kept := copies[0]
		for _, other := range copies[1:] {
			if other.ParentID != kept.ParentID || other.Kind != kept.Kind || other.Status != kept.Status || other.Service != kept.Service {
				conflict = true
			}
		}
		out = append(out, kept)
	}
	return out, conflict
}

func reaches(start, parent string, byID map[string]Span) bool {
	seen := map[string]bool{start: true}
	for parent != "" {
		if seen[parent] {
			return true
		}
		seen[parent] = true
		next, ok := byID[parent]
		if !ok {
			return false
		}
		parent = next.ParentID
	}
	return false
}

func depthOf(item Span, byID map[string]Span) int {
	depth := 0
	seen := map[string]bool{item.SpanID: true}
	parent := item.ParentID
	for parent != "" && !seen[parent] {
		next, ok := byID[parent]
		if !ok {
			break
		}
		seen[parent] = true
		depth++
		parent = next.ParentID
	}
	return depth
}

func sortedReasons(reasons map[string]bool) []string {
	out := make([]string, 0, len(reasons))
	for reason := range reasons {
		out = append(out, reason)
	}
	slices.Sort(out)
	return out
}
