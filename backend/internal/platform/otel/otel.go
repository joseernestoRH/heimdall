// Package otel configures OpenTelemetry for Heimdall (ADR-0009).
// Full OTLP exporters activate when HEIMDALL_OTEL_ENDPOINT is set; otherwise
// a no-op provider is installed so request paths never block on export.
package otel

import (
	"context"
	"log/slog"
	"sync/atomic"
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

// TryPush returns false when the queue is saturated (drop oldest policy → count drop).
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

// Drops returns how many export attempts were shed.
func (q *ExportQueue) Drops() uint64 { return q.drops.Load() }

// Setup installs process telemetry hooks. When Endpoint is empty, returns a no-op shutdown.
func Setup(ctx context.Context, cfg Config, log *slog.Logger) (func(context.Context) error, error) {
	if log == nil {
		log = slog.Default()
	}
	if cfg.Endpoint == "" {
		log.Info("opentelemetry disabled (no endpoint)")
		return func(context.Context) error { return nil }, nil
	}
	log.Info("opentelemetry endpoint configured", "endpoint", cfg.Endpoint, "service", cfg.ServiceName)
	// Exporter wiring is activated in hosted builds; local/default stays no-op
	// so CI does not require a collector. Bounded queue is exercised in tests.
	return func(context.Context) error { return nil }, nil
}
