package ports

import (
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
)

// APMFilter selects metric series of one owner between From and To, inclusive.
type APMFilter struct {
	Services []apm.Service
	Metrics  []string
	From     time.Time
	To       time.Time
}

// SpanFilter selects the server spans of one service that start between From
// and To, inclusive.
type SpanFilter struct {
	Service apm.Service
	From    time.Time
	To      time.Time
}

// RuntimeFilter selects gauge and sum points of one service whose metric name
// starts with a prefix, between From and To, inclusive.
type RuntimeFilter struct {
	Service  apm.Service
	Prefixes []string
	From     time.Time
	To       time.Time
}

// TraceScanFilter selects span rows of one owner between From and To, inclusive.
// An empty service name selects every service. TraceID, when set, selects one trace.
type TraceScanFilter struct {
	From       time.Time
	To         time.Time
	Service    apm.Service
	AnyService bool
	TraceID    string
}

// APMStore reads owner-scoped telemetry for application performance views.
// Every method requires ownerID and never returns data of another owner.
type APMStore interface {
	// ListServices returns services with any record in [from, to], ordered by
	// namespace, name and environment, strictly after the given one.
	ListServices(ctx context.Context, ownerID string, from, to time.Time, after apm.Service, limit int) ([]apm.Service, error)
	// CountUnidentified returns how many stored records of the owner in [from, to]
	// have an empty service name.
	CountUnidentified(ctx context.Context, ownerID string, from, to time.Time) (int, error)
	// ServiceExists reports whether the owner has any record of the service.
	ServiceExists(ctx context.Context, ownerID string, service apm.Service) (bool, error)
	// MetricSeries returns at most limit histogram, exponential histogram and
	// summary series with their point counts.
	MetricSeries(ctx context.Context, ownerID string, filter APMFilter, limit int) ([]apm.Series, error)
	// SeriesCounts returns how many of those series each selected service has.
	SeriesCounts(ctx context.Context, ownerID string, filter APMFilter) (map[apm.Service]int, error)
	// ScanPoints visits histogram points with those of one series together,
	// ordered by start time and time. An error from visit stops the scan and is
	// returned.
	ScanPoints(ctx context.Context, ownerID string, filter APMFilter, visit func(apm.Point) error) error
	// ScanServerSpans visits matching server spans in no particular order, with
	// only the endpoint attributes. Producer retries may repeat a span.
	ScanServerSpans(ctx context.Context, ownerID string, filter SpanFilter, visit func(apm.Span) error) error
	// TraceSpans returns at most limit spans of a trace, one per span id,
	// ordered by start time and span id, without attributes. Among repeats of a
	// span id the earliest start, then the latest end, then the lowest name wins.
	TraceSpans(ctx context.Context, ownerID, traceID string, limit int) ([]apm.Span, error)
	// TraceRows returns at most limit stored span rows of one trace, including
	// producer retries, ordered by start time and span id. Attributes contain
	// only the enrichment keys.
	TraceRows(ctx context.Context, ownerID, traceID string, limit int) ([]apm.Span, error)
	// ScanTraceSpans visits span rows of one owner in the window. Producer
	// retries may repeat a span. Attributes contain only the enrichment keys.
	ScanTraceSpans(ctx context.Context, ownerID string, filter TraceScanFilter, visit func(apm.Span) error) error
	// ScanExceptionSpans visits the spans of any kind that recorded exceptions,
	// without attributes. Producer retries may repeat a span.
	ScanExceptionSpans(ctx context.Context, ownerID string, filter SpanFilter, visit func(apm.Span) error) error
	// ScanDatabaseSpans visits client spans of a database system stored under
	// the sanitizing policy, with only the database attributes.
	ScanDatabaseSpans(ctx context.Context, ownerID string, filter SpanFilter, visit func(apm.Span) error) error
	// ScanRuntimePoints visits recorded values ordered by metric, series and
	// time.
	ScanRuntimePoints(ctx context.Context, ownerID string, filter RuntimeFilter, visit func(apm.RuntimePoint) error) error
}
