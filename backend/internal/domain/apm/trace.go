package apm

import (
	"cmp"
	"context"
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
	view, _ := BuildTraceContext(context.Background(), spans)
	return view
}

// BuildTraceContext is BuildTrace and stops when ctx is cancelled.
func BuildTraceContext(ctx context.Context, spans []Span) (TraceView, error) {
	if err := ctx.Err(); err != nil {
		return TraceView{}, err
	}
	kept, conflict, err := dedupSpans(ctx, spans)
	if err != nil {
		return TraceView{}, err
	}
	byID := make(map[string]Span, len(kept))
	for _, item := range kept {
		byID[item.SpanID] = item
	}
	cycle, err := cycleMembers(ctx, byID)
	if err != nil {
		return TraceView{}, err
	}
	depths := map[string]int{}
	view := TraceView{Spans: make([]LinkedSpan, 0, len(kept))}
	reasons := map[string]bool{}
	if conflict {
		reasons[ReasonDuplicateSpan] = true
	}
	for i, item := range kept {
		if i%64 == 0 {
			if err := ctx.Err(); err != nil {
				return TraceView{}, err
			}
		}
		linked := LinkedSpan{Span: item, ParentStatus: ParentRoot}
		switch {
		case item.ParentID == "":
			linked.ParentStatus = ParentRoot
			view.Roots = append(view.Roots, item.SpanID)
		case cycle[item.SpanID]:
			linked.ParentStatus = ParentCycle
			reasons[ReasonCycle] = true
		case byID[item.ParentID].SpanID == "":
			linked.ParentStatus = ParentMissing
			reasons[ReasonMissingParent] = true
			view.Roots = append(view.Roots, item.SpanID)
		default:
			linked.ParentStatus = ParentResolved
			parent := byID[item.ParentID]
			linked.Depth = depthOf(item.SpanID, byID, cycle, depths)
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
	return view, nil
}

// SummarizeTrace describes one trace for search.
func SummarizeTrace(spans []Span) TraceSummary {
	summary, _ := SummarizeTraceContext(context.Background(), spans)
	return summary
}

// SummarizeTraceContext is SummarizeTrace and stops when ctx is cancelled.
func SummarizeTraceContext(ctx context.Context, spans []Span) (TraceSummary, error) {
	view, err := BuildTraceContext(ctx, spans)
	if err != nil {
		return TraceSummary{}, err
	}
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
	return out, nil
}

func dedupSpans(ctx context.Context, spans []Span) ([]Span, bool, error) {
	grouped := map[string][]Span{}
	order := []string{}
	for i, item := range spans {
		if i%64 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, false, err
			}
		}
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
		slices.SortFunc(copies, compareKeptSpan)
		kept := copies[0]
		for _, other := range copies[1:] {
			if other.ParentID != kept.ParentID || other.Kind != kept.Kind || other.Status != kept.Status || other.Service != kept.Service {
				conflict = true
			}
		}
		out = append(out, kept)
	}
	return out, conflict, nil
}

func compareKeptSpan(a, b Span) int {
	return cmp.Or(
		a.Start.Compare(b.Start),
		b.End.Compare(a.End),
		strings.Compare(a.Name, b.Name),
		strings.Compare(a.ParentID, b.ParentID),
		strings.Compare(a.Kind, b.Kind),
		strings.Compare(a.Status, b.Status),
		compareService(a.Service, b.Service),
		strings.Compare(a.TraceID, b.TraceID),
		cmp.Compare(boolRank(a.Sanitized), boolRank(b.Sanitized)),
		compareAttributes(a.Attributes, b.Attributes),
		compareExceptions(a.Exceptions, b.Exceptions),
	)
}

func boolRank(v bool) int {
	if v {
		return 1
	}
	return 0
}

func compareAttributes(a, b map[string]string) int {
	keys := make([]string, 0, len(a)+len(b))
	seen := map[string]bool{}
	for key := range a {
		seen[key] = true
		keys = append(keys, key)
	}
	for key := range b {
		if !seen[key] {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, key := range keys {
		if c := strings.Compare(a[key], b[key]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a), len(b))
}

func compareExceptions(a, b []Exception) int {
	if c := cmp.Compare(len(a), len(b)); c != 0 {
		return c
	}
	for i := range a {
		if c := cmp.Or(strings.Compare(a[i].Type, b[i].Type), strings.Compare(a[i].Message, b[i].Message), strings.Compare(a[i].Stack, b[i].Stack)); c != 0 {
			return c
		}
	}
	return 0
}

func cycleMembers(ctx context.Context, byID map[string]Span) (map[string]bool, error) {
	const (
		visiting = 1
		done     = 2
	)
	state := map[string]int{}
	cycle := map[string]bool{}
	for id := range byID {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if state[id] == done {
			continue
		}
		path := make([]string, 0, 8)
		index := map[string]int{}
		cur := id
		for cur != "" {
			if state[cur] == done {
				break
			}
			if state[cur] == visiting {
				for _, member := range path[index[cur]:] {
					cycle[member] = true
				}
				break
			}
			next, ok := byID[cur]
			if !ok {
				break
			}
			state[cur] = visiting
			index[cur] = len(path)
			path = append(path, cur)
			cur = next.ParentID
		}
		for _, member := range path {
			state[member] = done
		}
	}
	return cycle, nil
}

func depthOf(id string, byID map[string]Span, cycle map[string]bool, memo map[string]int) int {
	if depth, ok := memo[id]; ok {
		return depth
	}
	path := make([]string, 0, 8)
	cur := id
	base := 0
	for {
		if depth, ok := memo[cur]; ok {
			base = depth
			break
		}
		item, ok := byID[cur]
		if !ok || item.ParentID == "" || cycle[cur] {
			memo[cur] = 0
			base = 0
			break
		}
		parent, exists := byID[item.ParentID]
		if !exists {
			memo[cur] = 0
			base = 0
			break
		}
		if cycle[parent.SpanID] {
			memo[cur] = 1
			base = 1
			break
		}
		path = append(path, cur)
		cur = parent.SpanID
	}
	for i := len(path) - 1; i >= 0; i-- {
		base++
		memo[path[i]] = base
	}
	return memo[id]
}

func sortedReasons(reasons map[string]bool) []string {
	out := make([]string, 0, len(reasons))
	for reason := range reasons {
		out = append(out, reason)
	}
	slices.Sort(out)
	return out
}
