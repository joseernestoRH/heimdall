package memory

import (
	"context"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// TelemetryRepository is an in-memory owner-scoped telemetry store.
type TelemetryRepository struct {
	mu      sync.Mutex
	records []ports.Record
}

// NewTelemetryRepository constructs an empty store.
func NewTelemetryRepository() *TelemetryRepository {
	return &TelemetryRepository{}
}

// Write appends one record.
func (r *TelemetryRepository) Write(ctx context.Context, rec ports.Record) error {
	return r.WriteBatch(ctx, []ports.Record{rec})
}

// WriteBatch appends every record of one ingest request, or none of them.
func (r *TelemetryRepository) WriteBatch(ctx context.Context, recs []ports.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	copied := make([]ports.Record, 0, len(recs))
	for _, rec := range recs {
		item := rec
		if rec.Attributes != nil {
			item.Attributes = make(map[string]string, len(rec.Attributes))
			for k, v := range rec.Attributes {
				item.Attributes[k] = v
			}
		}
		copied = append(copied, item)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, copied...)
	return nil
}

// GetTrace returns owner spans for one trace.
func (r *TelemetryRepository) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	if err := ctx.Err(); err != nil {
		return ports.Trace{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := ports.Trace{OwnerID: ownerID, TraceID: traceID}
	for _, rec := range r.records {
		if rec.OwnerID != ownerID || rec.TraceID != traceID || rec.Signal != "span" {
			continue
		}
		out.Spans = append(out.Spans, rec)
		if spanLimit > 0 && len(out.Spans) >= spanLimit {
			break
		}
	}
	if len(out.Spans) == 0 {
		return ports.Trace{}, ports.ErrNotFound
	}
	return out, nil
}

// ListSignals returns owner metrics and logs correlated to a trace.
func (r *TelemetryRepository) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]ports.Record, 0)
	for _, rec := range r.records {
		if rec.OwnerID != ownerID || rec.TraceID != traceID || rec.Signal == "span" {
			continue
		}
		out = append(out, rec)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Expire deletes records older than cutoff for one owner, or all owners when ownerID is empty.
func (r *TelemetryRepository) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.records[:0]
	removed := 0
	for _, rec := range r.records {
		if (ownerID == "" || rec.OwnerID == ownerID) && rec.Timestamp.Before(cutoff) {
			removed++
			continue
		}
		kept = append(kept, rec)
	}
	r.records = kept
	return removed, nil
}
