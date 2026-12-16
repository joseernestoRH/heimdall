package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
)

// LeaseExpiryPoller expires overdue leased private jobs on a tick.
type LeaseExpiryPoller struct {
	expire    *agents.ExpireLeases
	tick      time.Duration
	logger    *slog.Logger
	newTicker func(d time.Duration) Ticker
}

// LeaseExpiryOptions configures the poller.
type LeaseExpiryOptions struct {
	Tick      time.Duration
	Logger    *slog.Logger
	NewTicker func(d time.Duration) Ticker
}

// NewLeaseExpiryPoller constructs a poller. Nil expire waits until cancel.
func NewLeaseExpiryPoller(expire *agents.ExpireLeases, opts LeaseExpiryOptions) *LeaseExpiryPoller {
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
	return &LeaseExpiryPoller{expire: expire, tick: tick, logger: logger, newTicker: newTicker}
}

// Run blocks until ctx is cancelled.
func (p *LeaseExpiryPoller) Run(ctx context.Context) error {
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
			if _, err := p.expire.Tick(ctx); err != nil && ctx.Err() == nil {
				p.logger.Warn("lease expiry tick failed", "err", err)
			}
		}
	}
}
