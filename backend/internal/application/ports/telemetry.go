package ports

import (
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
)

// IngestCredentialRepository stores hashed owner ingest credentials.
type IngestCredentialRepository interface {
	Put(ctx context.Context, cred ingestcred.Credential) error
	Get(ctx context.Context, ownerID, id string) (ingestcred.Credential, error)
	FindByHash(ctx context.Context, secretHash string) (ingestcred.Credential, error)
	List(ctx context.Context, ownerID string) ([]ingestcred.Credential, error)
}

// Record is one telemetry item after tenant binding and redaction.
type Record struct {
	OwnerID        string
	Signal         string
	ServiceName    string
	TraceID        string
	SpanID         string
	Timestamp      time.Time
	Attributes     map[string]string
	Body           string
	MetricValue    float64
	HasMetricValue bool
	BatchID        string
	SeverityText   string
	SeverityNumber int32
	BodyTruncated  bool

	// ServiceNamespace and Environment come from resource attributes only.
	ServiceNamespace string
	Environment      string
	// Metric is the typed point data; nil for other signals and legacy rows.
	Metric *MetricData
	// Sanitized marks records written under the database statement policy.
	Sanitized bool
	// Span is the timing and position of a span; nil for other signals and
	// legacy rows.
	Span *SpanData
	// Infra classifies an infrastructure metric; nil for other records.
	Infra *infra.Class
}

// SpanData is the OTLP span information beyond name and attributes.
type SpanData struct {
	End      time.Time // zero when unknown
	Kind     string
	Status   string
	ParentID string
	// Exceptions are the exception events, at most apm.Exception bounds after
	// ingest sanitizing.
	Exceptions []apm.Exception
}

// MetricData is the OTLP type information of one metric point.
type MetricData struct {
	SeriesID    string
	SourceID    string
	Type        string
	Temporality apm.Temporality
	Monotonic   bool
	Unit        string
	StartTime   time.Time
	Count       uint64
	Sum         float64
	HasSum      bool
	Bounds      []float64
	Counts      []uint64
	State       apm.PointState
}

// Size is the OTLP data this point adds to the normalized batch budget. Derived
// identifiers are not counted.
func (m *MetricData) Size() int {
	if m == nil {
		return 0
	}
	return len(m.Unit) + 16 + 8*(len(m.Bounds)+len(m.Counts))
}

// BatchLookup reports whether one ingest batch identity is already stored.
type BatchLookup interface {
	HasBatch(ctx context.Context, ownerID, batchID string) (bool, error)
}

// Trace is an owner-scoped set of spans.
type Trace struct {
	OwnerID string
	TraceID string
	Spans   []Record
}

// TelemetryStore persists and retrieves tenant-scoped telemetry.
type TelemetryStore interface {
	Write(ctx context.Context, rec Record) error
	WriteBatch(ctx context.Context, recs []Record) error
	GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (Trace, error)
	ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]Record, error)
	Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error)
}

// LogStore lists owner logs and reports whether a trace id is stored for that owner.
type LogStore interface {
	CountLogs(ctx context.Context, ownerID string, from, to time.Time) (int, error)
	ScanLogs(ctx context.Context, ownerID string, from, to time.Time, visit func(Record) error) error
	HasTrace(ctx context.Context, ownerID, traceID string) (bool, error)
}

// OverloadSnapshot counts ingest outcomes.
type OverloadSnapshot struct {
	Accepted uint64
	Rejected uint64
	Retried  uint64
	Dropped  uint64
}
