package otel

import (
	"context"
	"fmt"
	stdhttp "net/http"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const meterScope = "github.com/joseernestoRH/heimdall/backend"

// Instruments use route templates and status classes only.
// Owner IDs, raw URLs, and query strings are not metric attributes.
type instruments struct {
	duration       metric.Float64Histogram
	count          metric.Int64Counter
	lag            metric.Float64Gauge
	ticks          metric.Int64Counter
	outbox         metric.Int64Gauge
	probeDuration  metric.Float64Histogram
	reconcileTicks metric.Int64Counter
	migrateExamined metric.Int64Counter
	migrateUpdated  metric.Int64Counter
	migrateConflicts metric.Int64Counter
}

var (
	instOnce sync.Once
	inst     instruments
)

func ensureInstruments() {
	instOnce.Do(func() {
		m := otel.Meter(meterScope)
		inst.duration, _ = m.Float64Histogram(
			"http.server.request.duration",
			metric.WithUnit("s"),
			metric.WithDescription("HTTP server request duration by route template and status class."),
			metric.WithExplicitBucketBoundaries(0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10),
		)
		inst.count, _ = m.Int64Counter(
			"http.server.request.count",
			metric.WithDescription("HTTP server requests by route template and status class."),
		)
		inst.lag, _ = m.Float64Gauge(
			"heimdall.scheduler.lag",
			metric.WithUnit("s"),
			metric.WithDescription("Oldest due-monitor lag observed on the latest scheduler poll."),
		)
		inst.ticks, _ = m.Int64Counter(
			"heimdall.scheduler.ticks",
			metric.WithDescription("Scheduler due-poll ticks."),
		)
		inst.outbox, _ = m.Int64Gauge(
			"heimdall.outbox.due_batch",
			metric.WithDescription("Due alert events returned by the last outbox poll. Capped by the delivery batch limit."),
		)
		inst.probeDuration, _ = m.Float64Histogram(
			"heimdall.probe.duration",
			metric.WithUnit("s"),
			metric.WithDescription("Outbound probe duration by outcome class (healthy/unhealthy). No URL or owner labels."),
			metric.WithExplicitBucketBoundaries(0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30),
		)
		inst.reconcileTicks, _ = m.Int64Counter(
			"heimdall.reconcile.ticks",
			metric.WithDescription("Incident reconciliation ticks."),
		)
		inst.migrateExamined, _ = m.Int64Counter(
			"heimdall.migration.examined",
			metric.WithDescription("Incident-owner migration rows examined."),
		)
		inst.migrateUpdated, _ = m.Int64Counter(
			"heimdall.migration.updated",
			metric.WithDescription("Incident-owner migration rows updated."),
		)
		inst.migrateConflicts, _ = m.Int64Counter(
			"heimdall.migration.conflicts",
			metric.WithDescription("Incident-owner migration conflicts."),
		)
	})
}

// WrapHTTP records one server span and RED metrics per request.
// The span name and http.route attribute are the ServeMux route template
// (for example /api/v1/monitors/{monitorId}), never the request URL.
func WrapHTTP(next stdhttp.Handler) stdhttp.Handler {
	tracer := otel.Tracer(meterScope + "/http")
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		ensureInstruments()
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: stdhttp.StatusOK}
		ctx := otel.GetTextMapPropagator().Extract(r.Context(), propagation.HeaderCarrier(r.Header))
		ctx, span := tracer.Start(ctx, "http.server.request", trace.WithSpanKind(trace.SpanKindServer))
		otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(w.Header()))
		// ServeMux writes Pattern onto the request it receives; keep that
		// clone so route templates are visible after next returns.
		req := r.WithContext(ctx)
		defer func() {
			route := routeTemplate(req)
			class := statusClass(rec.status)
			span.SetName(route)
			span.SetAttributes(
				attribute.String("http.route", route),
				attribute.String("http.status_class", class),
				attribute.String("http.request.method", methodLabel(req.Method)),
			)
			if rec.status >= 500 {
				span.SetStatus(codes.Error, class)
			}
			recordHTTP(ctx, time.Since(start), route, class, req.Method)
			span.End()
		}()
		next.ServeHTTP(rec, req)
	})
}

func recordHTTP(ctx context.Context, elapsed time.Duration, route, class, method string) {
	ensureInstruments()
	attrs := metric.WithAttributes(
		attribute.String("http.route", route),
		attribute.String("http.status_class", class),
		attribute.String("http.request.method", methodLabel(method)),
	)
	if inst.duration != nil {
		inst.duration.Record(ctx, elapsed.Seconds(), attrs)
	}
	if inst.count != nil {
		inst.count.Add(ctx, 1, attrs)
	}
}

// ObserveSchedulerLag records the oldest due-monitor lag for this poll and
// counts the poll. Labels are intentionally empty.
func ObserveSchedulerLag(ctx context.Context, lag time.Duration) {
	ensureInstruments()
	if lag < 0 {
		lag = 0
	}
	if inst.lag != nil {
		inst.lag.Record(ctx, lag.Seconds())
	}
	if inst.ticks != nil {
		inst.ticks.Add(ctx, 1)
	}
}

// ObserveOutboxBacklog records the last due-batch size. The value is capped
// by the poller's batch limit and is not a full table count.
func ObserveOutboxBacklog(ctx context.Context, n int64) {
	ensureInstruments()
	if n < 0 {
		n = 0
	}
	if inst.outbox != nil {
		inst.outbox.Record(ctx, n)
	}
}

// ObserveProbeDuration records one probe. outcome is "healthy" or "unhealthy" only.
func ObserveProbeDuration(ctx context.Context, d time.Duration, outcome string) {
	ensureInstruments()
	if inst.probeDuration == nil {
		return
	}
	if outcome != "healthy" {
		outcome = "unhealthy"
	}
	if d < 0 {
		d = 0
	}
	inst.probeDuration.Record(ctx, d.Seconds(), metric.WithAttributes(attribute.String("probe.outcome", outcome)))
}

// ObserveReconcileTick counts one incident reconciliation batch.
func ObserveReconcileTick(ctx context.Context) {
	ensureInstruments()
	if inst.reconcileTicks != nil {
		inst.reconcileTicks.Add(ctx, 1)
	}
}

// ObserveMigrationProgress adds examined/updated/conflicts from a migration page or summary.
func ObserveMigrationProgress(ctx context.Context, examined, updated, conflicts int64) {
	ensureInstruments()
	if examined > 0 && inst.migrateExamined != nil {
		inst.migrateExamined.Add(ctx, examined)
	}
	if updated > 0 && inst.migrateUpdated != nil {
		inst.migrateUpdated.Add(ctx, updated)
	}
	if conflicts > 0 && inst.migrateConflicts != nil {
		inst.migrateConflicts.Add(ctx, conflicts)
	}
}

func routeTemplate(r *stdhttp.Request) string {
	p := r.Pattern
	if p == "" {
		return "unmatched"
	}
	if _, rest, ok := strings.Cut(p, " "); ok {
		p = rest
	}
	if p == "" || strings.ContainsAny(p, "?#") {
		return "unmatched"
	}
	return p
}

func statusClass(code int) string {
	if code < 100 || code > 599 {
		return "unknown"
	}
	return fmt.Sprintf("%dxx", code/100)
}

func methodLabel(method string) string {
	switch method {
	case stdhttp.MethodGet, stdhttp.MethodHead, stdhttp.MethodPost, stdhttp.MethodPut, stdhttp.MethodPatch, stdhttp.MethodDelete, stdhttp.MethodOptions:
		return method
	default:
		return "other"
	}
}

type statusRecorder struct {
	stdhttp.ResponseWriter
	status int
	wrote  bool
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.wrote {
		return
	}
	s.status = code
	s.wrote = true
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if !s.wrote {
		s.WriteHeader(stdhttp.StatusOK)
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusRecorder) Unwrap() stdhttp.ResponseWriter { return s.ResponseWriter }
