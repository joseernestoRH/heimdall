// Package otel configures OpenTelemetry for Heimdall (ADR-0009).
// Full OTLP exporters activate when HEIMDALL_OTEL_ENDPOINT is set; otherwise
// a no-op provider is installed so request paths never block on export.
package otel

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.24.0"
)

// Config enables OTLP export when Endpoint is non-empty.
type Config struct {
	ServiceName string
	Endpoint    string
}

// ExportQueue tracks bounded export pressure for tests (AC-13 exercise).
type ExportQueue struct {
	max   int
	depth atomic.Int64
	drops atomic.Uint64
}

// NewExportQueue bounds in-flight export jobs.
func NewExportQueue(max int) *ExportQueue {
	if max <= 0 {
		max = 64
	}
	return &ExportQueue{max: max}
}

// TryPush reserves a slot. It returns false when the queue is saturated;
// the incoming export is dropped and counted, and the caller does not block.
func (q *ExportQueue) TryPush() bool {
	for {
		cur := q.depth.Load()
		if cur >= int64(q.max) {
			q.drops.Add(1)
			return false
		}
		if q.depth.CompareAndSwap(cur, cur+1) {
			return true
		}
	}
}

// Pop releases a slot.
func (q *ExportQueue) Pop() { q.depth.Add(-1) }

// RecordDrop increments the drop counter (exporter failure path).
func (q *ExportQueue) RecordDrop() { q.drops.Add(1) }

// Drops returns how many export attempts were shed.
func (q *ExportQueue) Drops() uint64 { return q.drops.Load() }

const (
	exportQueueMax       = 64
	exportBatchMax       = 32
	exportTimeout        = 5 * time.Second
	spanBatchDelay       = 5 * time.Second
	metricExportInterval = 30 * time.Second
)

// Setup installs process telemetry. An empty or invalid endpoint returns a
// no-op shutdown and does not panic. A usable endpoint installs a TracerProvider
// and a MeterProvider with OTLP HTTP exporters and a bounded, non-blocking batcher.
// Export failures are counted on an ExportQueue and dropped so the request path
// does not block. http:// endpoints stay plaintext; https:// endpoints stay TLS.
func Setup(ctx context.Context, cfg Config, log *slog.Logger) (func(context.Context) error, error) {
	log = loggerOrDefault(log)
	noop := func(context.Context) error { return nil }
	service := strings.TrimSpace(cfg.ServiceName)
	if service == "" {
		service = "heimdall"
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		log.Info("opentelemetry disabled (no endpoint)")
		ensureInstruments()
		return noop, nil
	}
	otlpURL, err := normalizeOTLPURL(endpoint)
	if err != nil {
		log.Warn("opentelemetry disabled (invalid endpoint)", "err", err.Error())
		ensureInstruments()
		return noop, nil
	}

	res, err := resource.New(ctx, resource.WithAttributes(semconv.ServiceName(service)))
	if err != nil {
		log.Warn("opentelemetry disabled (resource)", "err", err.Error())
		ensureInstruments()
		return noop, nil
	}

	traceExp, err := otlptracehttp.New(ctx, traceExporterOptions(otlpURL)...)
	if err != nil {
		log.Warn("opentelemetry disabled (trace exporter)", "err", err.Error())
		ensureInstruments()
		return noop, nil
	}
	metricExp, err := otlpmetrichttp.New(ctx, metricExporterOptions(otlpURL)...)
	if err != nil {
		log.Warn("opentelemetry disabled (metric exporter)", "err", err.Error())
		ensureInstruments()
		return func(shutdownCtx context.Context) error { return traceExp.Shutdown(shutdownCtx) }, nil
	}

	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(1.0))),
		sdktrace.WithBatcher(
			&droppingSpanExporter{inner: traceExp, queue: NewExportQueue(exportQueueMax), log: log},
			sdktrace.WithMaxQueueSize(exportQueueMax),
			sdktrace.WithMaxExportBatchSize(exportBatchMax),
			sdktrace.WithBatchTimeout(spanBatchDelay),
			sdktrace.WithExportTimeout(exportTimeout),
		),
	)
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(
			&droppingMetricExporter{inner: metricExp, queue: NewExportQueue(exportQueueMax), log: log},
			sdkmetric.WithInterval(metricExportInterval),
			sdkmetric.WithTimeout(exportTimeout),
		)),
	)
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	ensureInstruments()

	log.Info("opentelemetry exporters active",
		"endpoint", endpointForLog(otlpURL),
		"service", service,
		"export_queue", exportQueueMax,
	)
	return func(shutdownCtx context.Context) error {
		return errors.Join(tp.Shutdown(shutdownCtx), mp.Shutdown(shutdownCtx))
	}, nil
}

// normalizeOTLPURL accepts an http(s) URL or host:port. host:port is treated as
// plaintext HTTP, which matches a local collector on 4318. Userinfo and query
// strings are rejected so credentials are not sent to the exporter.
func normalizeOTLPURL(endpoint string) (string, error) {
	raw := endpoint
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", fmt.Errorf("want http(s) URL or host:port")
	}
	if strings.ContainsAny(u.Host, " \t") {
		return "", fmt.Errorf("want http(s) URL or host:port")
	}
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func endpointForLog(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "invalid"
	}
	return u.Scheme + "://" + u.Host
}

func traceExporterOptions(otlpURL string) []otlptracehttp.Option {
	return []otlptracehttp.Option{
		otlptracehttp.WithEndpointURL(otlpURL),
		otlptracehttp.WithRetry(otlptracehttp.RetryConfig{Enabled: false}),
	}
}

func metricExporterOptions(otlpURL string) []otlpmetrichttp.Option {
	return []otlpmetrichttp.Option{
		otlpmetrichttp.WithEndpointURL(otlpURL),
		otlpmetrichttp.WithRetry(otlpmetrichttp.RetryConfig{Enabled: false}),
	}
}

func loggerOrDefault(log *slog.Logger) *slog.Logger {
	if log == nil {
		return slog.Default()
	}
	return log
}
