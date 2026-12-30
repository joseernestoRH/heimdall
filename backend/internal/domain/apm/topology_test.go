package apm

import (
	"context"
	"testing"
	"time"
)

func TestBuildServiceMapCountsAPairedCallOnce(t *testing.T) {
	client := span("client", "root", "java", 0, 20*time.Millisecond)
	client.Kind = KindClient
	server := span("server", "client", "go", time.Millisecond, 10*time.Millisecond)
	server.Kind = KindServer
	got := BuildServiceMap([]Span{span("root", "", "java", 0, 30*time.Millisecond), client, server}, 200, 500)
	if got.Truncated || got.Incomplete || got.Coverage != ReasonUnknownCoverage || len(got.Nodes) != 2 || len(got.Edges) != 1 {
		t.Fatalf("map=%+v", got)
	}
	if got.Edges[0].From.Name != "java" || got.Edges[0].To.Name != "go" || got.Edges[0].Observations != 1 {
		t.Fatalf("edge=%+v", got.Edges[0])
	}
}

func TestBuildServiceMapIgnoresPeerAttributes(t *testing.T) {
	item := span("client", "", "java", 0, time.Millisecond)
	item.Kind = KindClient
	item.Attributes = map[string]string{"peer.service": "payments", "server.address": "10.0.0.8"}
	got := BuildServiceMap([]Span{item}, 200, 500)
	if len(got.Nodes) != 1 || got.Nodes[0].Name != "java" || len(got.Edges) != 0 {
		t.Fatalf("map=%+v", got)
	}
}

func TestBuildServiceMapKeepsALoneService(t *testing.T) {
	got := BuildServiceMap([]Span{span("only", "", "checkout", 0, time.Millisecond)}, 200, 500)
	if len(got.Nodes) != 1 || len(got.Edges) != 0 || got.Coverage != ReasonUnknownCoverage {
		t.Fatalf("map=%+v", got)
	}
}

func TestBuildServiceMapKeepsEnvironmentsDistinct(t *testing.T) {
	devParent := span("dev-pay", "", "pay", 0, time.Millisecond)
	devParent.Service.Environment = "dev"
	devChild := span("dev-ledger", "dev-pay", "ledger", time.Millisecond, time.Millisecond)
	devChild.Service.Environment = "dev"
	prodParent := span("prod-pay", "", "pay", 0, time.Millisecond)
	prodParent.TraceID = "trace-prod"
	prodParent.Service.Environment = "prod"
	prodChild := span("prod-ledger", "prod-pay", "ledger", time.Millisecond, time.Millisecond)
	prodChild.TraceID = "trace-prod"
	prodChild.Service.Environment = "prod"
	got := BuildServiceMap([]Span{devParent, devChild, prodParent, prodChild}, 200, 500)
	if len(got.Nodes) != 4 || len(got.Edges) != 2 {
		t.Fatalf("map=%+v", got)
	}
	if got.Edges[0].From.Environment != "dev" || got.Edges[1].From.Environment != "prod" {
		t.Fatalf("edges=%+v", got.Edges)
	}
}

func TestBuildServiceMapHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got, err := BuildServiceMapContext(ctx, []Span{span("only", "", "checkout", 0, time.Millisecond)}, 200, 500)
	if err == nil || len(got.Nodes) != 0 {
		t.Fatalf("cancelled map=%+v err=%v", got, err)
	}
}

func TestBuildServiceMapTruncates(t *testing.T) {
	spans := []Span{
		span("a", "", "alpha", 0, time.Millisecond),
		span("b", "a", "bravo", time.Millisecond, time.Millisecond),
		span("c", "b", "charlie", 2*time.Millisecond, time.Millisecond),
	}
	got := BuildServiceMap(spans, 2, 1)
	if !got.Truncated || len(got.Nodes) != 2 || len(got.Edges) != 1 {
		t.Fatalf("map=%+v", got)
	}
}
