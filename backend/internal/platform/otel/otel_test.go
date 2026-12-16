package otel_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
	otelapi "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestExportQueue_DropsWhenSaturated(t *testing.T) {
	t.Parallel()
	q := otel.NewExportQueue(2)
	if !q.TryPush() || !q.TryPush() {
		t.Fatal("expected first two pushes to succeed")
	}
	if q.TryPush() {
		t.Fatal("expected drop when saturated")
	}
	if q.Drops() != 1 {
		t.Fatalf("drops=%d", q.Drops())
	}
	q.Pop()
	if !q.TryPush() {
		t.Fatal("expected push after pop")
	}
}

func TestSetup_EmptyEndpointNoop(t *testing.T) {
	log := discardTestLog()
	shutdown, err := otel.Setup(context.Background(), otel.Config{}, log)
	if err != nil {
		t.Fatal(err)
	}
	if shutdown == nil {
		t.Fatal("nil shutdown")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	_, span := otelapi.Tracer("heimdall-test").Start(context.Background(), "noop")
	span.End()
	if span.SpanContext().IsValid() {
		t.Fatal("empty endpoint installed a recording tracer")
	}
}

func TestSetup_InvalidEndpointReturnsShutdown(t *testing.T) {
	log := discardTestLog()
	for _, endpoint := range []string{"http://[", "ftp://127.0.0.1:9", "http://user:pass@127.0.0.1:4318", "not a url"} {
		t.Run(endpoint, func(t *testing.T) {
			shutdown, err := otel.Setup(context.Background(), otel.Config{
				ServiceName: "heimdall",
				Endpoint:    endpoint,
			}, log)
			if err != nil {
				t.Fatal(err)
			}
			if shutdown == nil {
				t.Fatal("nil shutdown")
			}
			mustNotPanic(t, func() {
				_ = shutdown(context.Background())
				_ = shutdown(context.Background())
			})
			_, span := otelapi.Tracer("heimdall-test").Start(context.Background(), "still-noop")
			span.End()
			if span.SpanContext().IsValid() {
				t.Fatal("invalid endpoint installed a recording tracer")
			}
		})
	}
}

func TestSetup_UnreachableEndpointShutdownNoPanic(t *testing.T) {
	prevTP := otelapi.GetTracerProvider()
	prevMP := otelapi.GetMeterProvider()
	shutdown, err := otel.Setup(context.Background(), otel.Config{
		ServiceName: "heimdall",
		Endpoint:    "http://127.0.0.1:1",
	}, discardTestLog())
	t.Cleanup(func() {
		if shutdown != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			_ = shutdown(ctx)
		}
		otelapi.SetTracerProvider(prevTP)
		otelapi.SetMeterProvider(prevMP)
	})
	if err != nil {
		t.Fatal(err)
	}
	if shutdown == nil {
		t.Fatal("nil shutdown")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	mustNotPanic(t, func() {
		_ = shutdown(ctx)
	})
}

func TestWrapHTTP_RouteTemplateNotRawURL(t *testing.T) {
	prevTP := otelapi.GetTracerProvider()
	rec := tracetest.NewSpanRecorder()
	tp := trace.NewTracerProvider(trace.WithSpanProcessor(rec))
	otelapi.SetTracerProvider(tp)
	t.Cleanup(func() {
		_ = tp.Shutdown(context.Background())
		otelapi.SetTracerProvider(prevTP)
	})

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/monitors/{monitorId}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	h := otel.WrapHTTP(mux)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors/owner-secret-id", nil)
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusNoContent {
		t.Fatalf("status=%d", rr.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/secret-token-path", nil)
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, req)

	spans := rec.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans=%d", len(spans))
	}
	assertNoSecret(t, spans[0], "owner-secret-id")
	if got := attr(spans[0], "http.route"); got != "/api/v1/monitors/{monitorId}" {
		t.Fatalf("route=%q", got)
	}
	if got := attr(spans[0], "http.status_class"); got != "2xx" {
		t.Fatalf("class=%q", got)
	}
	assertNoSecret(t, spans[1], "secret-token-path")
	if got := attr(spans[1], "http.route"); got != "unmatched" {
		t.Fatalf("unmatched route=%q", got)
	}
}

func assertNoSecret(t *testing.T, span trace.ReadOnlySpan, secret string) {
	t.Helper()
	if strings.Contains(span.Name(), secret) {
		t.Fatalf("span name %q contains %s", span.Name(), secret)
	}
	for _, a := range span.Attributes() {
		if strings.Contains(a.Value.Emit(), secret) {
			t.Fatalf("attribute %s contains %s", a.Key, secret)
		}
	}
}

func attr(span trace.ReadOnlySpan, key string) string {
	for _, a := range span.Attributes() {
		if string(a.Key) == key {
			return a.Value.AsString()
		}
	}
	return ""
}

func discardTestLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func mustNotPanic(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if rec := recover(); rec != nil {
			t.Fatalf("panic: %v", rec)
		}
	}()
	fn()
}
