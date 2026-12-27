package ports

import (
	"context"
	"time"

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

// OverloadSnapshot counts ingest outcomes.
type OverloadSnapshot struct {
	Accepted uint64
	Rejected uint64
	Retried  uint64
	Dropped  uint64
}
