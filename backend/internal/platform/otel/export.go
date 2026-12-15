package otel

import (
	"context"
	"log/slog"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// droppingSpanExporter sheds a batch when the queue is saturated or the
// upstream exporter returns an error. The SDK batcher treats a nil error as
// success, so a failed export is not retried and does not block the request path.
type droppingSpanExporter struct {
	inner sdktrace.SpanExporter
	queue *ExportQueue
	log   *slog.Logger
}

func (e *droppingSpanExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	if !e.queue.TryPush() {
		e.log.Warn("opentelemetry export dropped",
			"signal", "traces",
			"reason", "queue_saturated",
			"drops", e.queue.Drops(),
		)
		return nil
	}
	defer e.queue.Pop()
	if err := e.inner.ExportSpans(ctx, spans); err != nil {
		e.queue.RecordDrop()
		e.log.Warn("opentelemetry export dropped",
			"signal", "traces",
			"reason", "export_failed",
			"err", err.Error(),
			"drops", e.queue.Drops(),
		)
		return nil
	}
	return nil
}

func (e *droppingSpanExporter) Shutdown(ctx context.Context) error {
	return e.inner.Shutdown(ctx)
}

type droppingMetricExporter struct {
	inner sdkmetric.Exporter
	queue *ExportQueue
	log   *slog.Logger
}

func (e *droppingMetricExporter) Temporality(kind sdkmetric.InstrumentKind) metricdata.Temporality {
	return e.inner.Temporality(kind)
}

func (e *droppingMetricExporter) Aggregation(kind sdkmetric.InstrumentKind) sdkmetric.Aggregation {
	return e.inner.Aggregation(kind)
}

func (e *droppingMetricExporter) Export(ctx context.Context, rm *metricdata.ResourceMetrics) error {
	if !e.queue.TryPush() {
		e.log.Warn("opentelemetry export dropped",
			"signal", "metrics",
			"reason", "queue_saturated",
			"drops", e.queue.Drops(),
		)
		return nil
	}
	defer e.queue.Pop()
	if err := e.inner.Export(ctx, rm); err != nil {
		e.queue.RecordDrop()
		e.log.Warn("opentelemetry export dropped",
			"signal", "metrics",
			"reason", "export_failed",
			"err", err.Error(),
			"drops", e.queue.Drops(),
		)
		return nil
	}
	return nil
}

func (e *droppingMetricExporter) ForceFlush(ctx context.Context) error {
	return e.inner.ForceFlush(ctx)
}

func (e *droppingMetricExporter) Shutdown(ctx context.Context) error {
	return e.inner.Shutdown(ctx)
}
