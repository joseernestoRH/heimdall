package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	platformotel "github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
)

// OutboxPoller delivers due alert events on a tick (same process as the scheduler).
type OutboxPoller struct {
	deliver   *usecases.DeliverAlerts
	tick      time.Duration
	logger    *slog.Logger
	newTicker func(d time.Duration) Ticker
}

// OutboxOptions configures the poller.
type OutboxOptions struct {
	Tick      time.Duration
	Logger    *slog.Logger
	NewTicker func(d time.Duration) Ticker
}

// NewOutboxPoller constructs a poller. Nil deliver makes Run a no-op exit on cancel.
func NewOutboxPoller(deliver *usecases.DeliverAlerts, opts OutboxOptions) *OutboxPoller {
	tick := opts.Tick
	if tick <= 0 {
		tick = time.Second
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	newTicker := opts.NewTicker
	if newTicker == nil {
		newTicker = func(d time.Duration) Ticker { return timeTicker{t: time.NewTicker(d)} }
	}
	return &OutboxPoller{deliver: deliver, tick: tick, logger: logger, newTicker: newTicker}
}

// Run blocks until ctx is cancelled.
func (p *OutboxPoller) Run(ctx context.Context) error {
	if p.deliver == nil {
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
			if err := p.deliver.Tick(ctx); err != nil && ctx.Err() == nil {
				p.logger.Warn("outbox tick failed", "err", err)
			}
			platformotel.ObserveOutboxBacklog(ctx, p.deliver.DueBatchSize())
		}
	}
}
