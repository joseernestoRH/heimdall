package memory

import (
	"context"
	"maps"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// TelemetryRepository is an in-memory owner-scoped telemetry store.
type TelemetryRepository struct {
	mu      sync.Mutex
	records []ports.Record
	batches map[string]struct{}
}

// NewTelemetryRepository constructs an empty store.
func NewTelemetryRepository() *TelemetryRepository {
	return &TelemetryRepository{batches: map[string]struct{}{}}
}

func batchKey(ownerID, batchID string) string { return ownerID + "\x00" + batchID }

// HasBatch reports whether one ingest batch identity is already stored.
func (r *TelemetryRepository) HasBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.batches[batchKey(ownerID, batchID)]
	return ok, nil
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
		item.MetricValue = rec.MetricValue
		item.HasMetricValue = rec.HasMetricValue
		item.BatchID = rec.BatchID
		item.SeverityText = rec.SeverityText
		item.SeverityNumber = rec.SeverityNumber
		item.BodyTruncated = rec.BodyTruncated
		if rec.Metric != nil {
			metric := *rec.Metric
			metric.Bounds = append([]float64(nil), rec.Metric.Bounds...)
			metric.Counts = append([]uint64(nil), rec.Metric.Counts...)
			item.Metric = &metric
		}
		if rec.Infra != nil {
			class := *rec.Infra
			class.Labels = maps.Clone(class.Labels)
			item.Infra = &class
		}
		if rec.Span != nil {
			span := *rec.Span
			item.Span = &span
		}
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
	if len(copied) > 0 && copied[0].BatchID != "" {
		key := batchKey(copied[0].OwnerID, copied[0].BatchID)
		if _, ok := r.batches[key]; ok {
			return nil
		}
		r.batches[key] = struct{}{}
	}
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
