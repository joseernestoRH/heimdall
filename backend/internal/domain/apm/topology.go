package apm

import (
	"cmp"
	"context"
	"slices"
	"strings"
)

// MapNode is one observed service identity.
type MapNode struct {
	Service
}

// MapEdge is one directed dependency counted from stored parent-child spans.
type MapEdge struct {
	From         Service
	To           Service
	Observations int
}

// ServiceMap is the observed topology of one owner window.
type ServiceMap struct {
	Nodes      []MapNode
	Edges      []MapEdge
	Truncated  bool
	Incomplete bool
	Coverage   string
}

// BuildServiceMap draws nodes from observed services and edges only from stored
// parent-child spans of different services. Peer attributes never create a node
// or an edge. Each deduplicated parent-child pair counts once.
func BuildServiceMap(spans []Span, nodeLimit, edgeLimit int) ServiceMap {
	out, _ := BuildServiceMapContext(context.Background(), spans, nodeLimit, edgeLimit)
	return out
}

// BuildServiceMapContext is BuildServiceMap and stops when ctx is cancelled.
func BuildServiceMapContext(ctx context.Context, spans []Span, nodeLimit, edgeLimit int) (ServiceMap, error) {
	if err := ctx.Err(); err != nil {
		return ServiceMap{}, err
	}
	grouped := map[string][]Span{}
	for i, item := range spans {
		if i%64 == 0 {
			if err := ctx.Err(); err != nil {
				return ServiceMap{}, err
			}
		}
		if item.TraceID == "" || item.SpanID == "" {
			continue
		}
		grouped[item.TraceID] = append(grouped[item.TraceID], item)
	}
	nodes := map[Service]bool{}
	edges := map[string]MapEdge{}
	incomplete := false
	for _, group := range grouped {
		if err := ctx.Err(); err != nil {
			return ServiceMap{}, err
		}
		view, err := BuildTraceContext(ctx, group)
		if err != nil {
			return ServiceMap{}, err
		}
		if view.Incomplete {
			incomplete = true
		}
		byID := map[string]LinkedSpan{}
		for _, item := range view.Spans {
			byID[item.SpanID] = item
			if item.Service.Name != "" {
				nodes[item.Service] = true
			}
		}
		for _, child := range view.Spans {
			if child.ParentStatus != ParentResolved {
				continue
			}
			parent := byID[child.ParentID]
			if parent.Service == child.Service || parent.Service.Name == "" || child.Service.Name == "" {
				continue
			}
			key := serviceKey(parent.Service) + "\x00" + serviceKey(child.Service)
			edge := edges[key]
			edge.From, edge.To = parent.Service, child.Service
			edge.Observations++
			edges[key] = edge
		}
	}
	out := ServiceMap{Coverage: ReasonUnknownCoverage, Incomplete: incomplete}
	for service := range nodes {
		out.Nodes = append(out.Nodes, MapNode{Service: service})
	}
	slices.SortFunc(out.Nodes, func(a, b MapNode) int {
		return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Name, b.Name), strings.Compare(a.Environment, b.Environment))
	})
	for _, edge := range edges {
		out.Edges = append(out.Edges, edge)
	}
	slices.SortFunc(out.Edges, func(a, b MapEdge) int {
		return cmp.Or(compareService(a.From, b.From), compareService(a.To, b.To))
	})
	if nodeLimit > 0 && len(out.Nodes) > nodeLimit {
		kept := map[Service]bool{}
		out.Nodes = out.Nodes[:nodeLimit]
		for _, node := range out.Nodes {
			kept[node.Service] = true
		}
		out.Edges = slices.DeleteFunc(out.Edges, func(edge MapEdge) bool {
			return !kept[edge.From] || !kept[edge.To]
		})
		out.Truncated = true
	}
	if edgeLimit > 0 && len(out.Edges) > edgeLimit {
		out.Edges = out.Edges[:edgeLimit]
		out.Truncated = true
	}
	if out.Truncated {
		out.Incomplete = true
	}
	return out, nil
}

func serviceKey(s Service) string {
	return s.Namespace + "\x00" + s.Name + "\x00" + s.Environment
}

func compareService(a, b Service) int {
	return cmp.Or(strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Name, b.Name), strings.Compare(a.Environment, b.Environment))
}
