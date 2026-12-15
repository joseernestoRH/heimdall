package otel

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

func TestDroppingSpanExporter_ExportErrorDrops(t *testing.T) {
	t.Parallel()
	q := NewExportQueue(2)
	exp := &droppingSpanExporter{
		inner: errSpanExporter{},
		queue: q,
		log:   discardLog(),
	}
	if err := exp.ExportSpans(context.Background(), nil); err != nil {
		t.Fatalf("export error must be dropped, got %v", err)
	}
	if q.Drops() != 1 {
		t.Fatalf("drops=%d", q.Drops())
	}
}

func TestDroppingSpanExporter_SaturatedDrops(t *testing.T) {
	t.Parallel()
	q := NewExportQueue(1)
	if !q.TryPush() {
		t.Fatal("expected prime push")
	}
	called := false
	exp := &droppingSpanExporter{
		inner: spanExporterFunc(func(context.Context, []sdktrace.ReadOnlySpan) error {
			called = true
			return nil
		}),
		queue: q,
		log:   discardLog(),
	}
	if err := exp.ExportSpans(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if called {
		t.Fatal("saturated export must not call the inner exporter")
	}
	if q.Drops() != 1 {
		t.Fatalf("drops=%d", q.Drops())
	}
}

func discardLog() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type errSpanExporter struct{}

func (errSpanExporter) ExportSpans(context.Context, []sdktrace.ReadOnlySpan) error {
	return errors.New("collector unavailable")
}

func (errSpanExporter) Shutdown(context.Context) error { return nil }

type spanExporterFunc func(context.Context, []sdktrace.ReadOnlySpan) error

func (f spanExporterFunc) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	return f(ctx, spans)
}

func (spanExporterFunc) Shutdown(context.Context) error { return nil }
