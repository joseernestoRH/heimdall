package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
)

// TelemetryRetentionPoller expires retained telemetry on a tick.
type TelemetryRetentionPoller struct {
	expire    *usecases.TelemetryRetention
	tick      time.Duration
	logger    *slog.Logger
	newTicker func(d time.Duration) Ticker
}

// TelemetryRetentionOptions configures the poller.
type TelemetryRetentionOptions struct {
	Tick      time.Duration
	Logger    *slog.Logger
	NewTicker func(d time.Duration) Ticker
}

// NewTelemetryRetentionPoller constructs a poller. Nil expire waits until cancel.
func NewTelemetryRetentionPoller(expire *usecases.TelemetryRetention, opts TelemetryRetentionOptions) *TelemetryRetentionPoller {
	tick := opts.Tick
	if tick <= 0 {
		tick = time.Minute
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	newTicker := opts.NewTicker
	if newTicker == nil {
		newTicker = func(d time.Duration) Ticker { return timeTicker{t: time.NewTicker(d)} }
	}
	return &TelemetryRetentionPoller{expire: expire, tick: tick, logger: logger, newTicker: newTicker}
}

// Run blocks until ctx is cancelled.
func (p *TelemetryRetentionPoller) Run(ctx context.Context) error {
	if p.expire == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	ticker := p.newTicker(p.tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
			if _, err := p.expire.Expire(ctx); err != nil && ctx.Err() == nil {
				p.logger.Warn("telemetry retention tick failed", "err", err)
			}
		}
	}
}
