package usecases

import (
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
)

// TelemetryRetention expires telemetry older than the configured window.
type TelemetryRetention struct {
	store  ports.TelemetryStore
	clock  ports.Clock
	window time.Duration
}

// NewTelemetryRetention constructs the retention use case.
func NewTelemetryRetention(store ports.TelemetryStore, clock ports.Clock, days int) *TelemetryRetention {
	normalized, err := telemetry.NormalizeRetentionDays(days)
	if err != nil {
		normalized = telemetry.DefaultRetentionDays
	}
	return &TelemetryRetention{store: store, clock: clock, window: time.Duration(normalized) * 24 * time.Hour}
}

// WithWindow overrides the retention window. Used by short AC-05 fixtures.
func (uc *TelemetryRetention) WithWindow(window time.Duration) *TelemetryRetention {
	if window > 0 {
		uc.window = window
	}
	return uc
}

// Expire deletes records older than the retention window for every owner.
func (uc *TelemetryRetention) Expire(ctx context.Context) (int, error) {
	if uc == nil || uc.store == nil || uc.clock == nil {
		return 0, ports.ErrNotFound
	}
	cutoff := uc.clock.Now().UTC().Add(-uc.window)
	return uc.store.Expire(ctx, "", cutoff)
}
