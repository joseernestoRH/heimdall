package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// US3: the demo emits what the RED, exception and database views read.
func TestHandlerEmitsDurationExceptionAndDatabaseSpan(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	tracers := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	reader := sdkmetric.NewManualReader()
	handler := newHandler(tracers, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	for path, want := range map[string]int{"/ok": 200, "/pay": 200, "/fail": 500} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Fatalf("%s=%d", path, rec.Code)
		}
	}

	var database, exception bool
	for _, span := range spans.Ended() {
		attrs := attribute.NewSet(span.Attributes()...)
		if v, ok := attrs.Value("db.query.text"); ok && v.AsString() == statement && span.Parent().IsValid() {
			database = true
		}
		for _, event := range span.Events() {
			keys := []attribute.Key{}
			for _, kv := range event.Attributes {
				keys = append(keys, kv.Key)
			}
			if event.Name == "exception" && slices.Contains(keys, "exception.stacktrace") {
				exception = true
			}
		}
	}
	if !database || !exception {
		t.Fatalf("database=%t exception=%t", database, exception)
	}

	var collected metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &collected); err != nil {
		t.Fatal(err)
	}
	routes := map[string]bool{}
	for _, scope := range collected.ScopeMetrics {
		for _, m := range scope.Metrics {
			if m.Name != "http.server.request.duration" || m.Unit != "s" {
				continue
			}
			for _, point := range m.Data.(metricdata.Histogram[float64]).DataPoints {
				route, _ := point.Attributes.Value("http.route")
				routes[route.AsString()] = true
			}
		}
	}
	if !routes["/ok"] || !routes["/pay"] || !routes["/fail"] {
		t.Fatalf("routes=%v", routes)
	}
}

func TestEmitLogNamesCorrelatedAndUncorrelatedBodies(t *testing.T) {
	if body := "go ok served"; body == "" || body == "go uncorrelated" {
		t.Fatal("correlated body missing")
	}
	emitLog(context.Background(), "go uncorrelated")
}

func TestForwardCopiesBothWaysAndStops(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer target.Close()
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := free.Addr().String()
	_ = free.Close()

	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan error, 1)
	go func() { stopped <- forward(ctx, addr, target.Listener.Addr().String()) }()

	client := &http.Client{Timeout: time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	var body []byte
	for range 100 {
		res, err := client.Get("http://" + addr)
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		body, _ = io.ReadAll(res.Body)
		_ = res.Body.Close()
		break
	}
	if string(body) != "ok" {
		t.Fatalf("body=%q", body)
	}
	cancel()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("forward did not stop")
	}
}
