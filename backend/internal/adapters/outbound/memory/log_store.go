package memory

import (
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

var _ ports.LogStore = (*TelemetryRepository)(nil)

// CountLogs counts owner log rows in [from, to].
func (r *TelemetryRepository) CountLogs(ctx context.Context, ownerID string, from, to time.Time) (int, error) {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.Signal == "log" && within(rec.Timestamp, from, to)
	})
	return len(records), err
}

// ScanLogs visits owner log rows in [from, to].
func (r *TelemetryRepository) ScanLogs(ctx context.Context, ownerID string, from, to time.Time, visit func(ports.Record) error) error {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.Signal == "log" && within(rec.Timestamp, from, to)
	})
	if err != nil {
		return err
	}
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(rec); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// HasTrace reports whether the owner stored any record for the trace id.
func (r *TelemetryRepository) HasTrace(ctx context.Context, ownerID, traceID string) (bool, error) {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.TraceID == traceID && traceID != ""
	})
	return len(records) > 0, err
}
