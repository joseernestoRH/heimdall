package usecases

import (
	"context"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// TelemetryQuery returns owner-scoped traces and correlated signals.
type TelemetryQuery struct {
	store     ports.TelemetryStore
	spanLimit int
}

// NewTelemetryQuery constructs the query use case.
func NewTelemetryQuery(store ports.TelemetryStore, spanLimit int) *TelemetryQuery {
	if spanLimit <= 0 {
		spanLimit = 1000
	}
	return &TelemetryQuery{store: store, spanLimit: spanLimit}
}

// GetTrace returns one owner trace.
func (uc *TelemetryQuery) GetTrace(ctx context.Context, ownerID, traceID string) (ports.Trace, error) {
	if uc == nil || uc.store == nil {
		return ports.Trace{}, ports.ErrNotFound
	}
	return uc.store.GetTrace(ctx, strings.TrimSpace(ownerID), strings.TrimSpace(traceID), uc.spanLimit)
}

// ListSignals returns correlated metrics and logs for one owner trace.
func (uc *TelemetryQuery) ListSignals(ctx context.Context, ownerID, traceID string) ([]ports.Record, error) {
	if uc == nil || uc.store == nil {
		return nil, ports.ErrNotFound
	}
	ownerID = strings.TrimSpace(ownerID)
	traceID = strings.TrimSpace(traceID)
	items, err := uc.store.ListSignals(ctx, ownerID, traceID, uc.spanLimit)
	if err != nil {
		return nil, err
	}
	if len(items) > 0 {
		return items, nil
	}
	if _, err := uc.store.GetTrace(ctx, ownerID, traceID, uc.spanLimit); err != nil {
		return nil, err
	}
	return items, nil
}
