package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
)

const (
	defaultTick    = time.Second
	defaultWorkers = 32
	dueBatchFactor = 2
)

// Options configures the single-instance scheduler.
type Options struct {
	Tick    time.Duration
	Workers int
	Logger  *slog.Logger
}

// Scheduler polls for due monitors and runs bounded workers.
// Only one process should run a scheduler until distributed coordination exists.
type Scheduler struct {
	monitors ports.MonitorRepository
	runner   *usecases.RunDueCheck
	clock    ports.Clock
	tick     time.Duration
	workers  int
	logger   *slog.Logger
}

// New constructs a scheduler.
func New(monitors ports.MonitorRepository, runner *usecases.RunDueCheck, clock ports.Clock, opts Options) *Scheduler {
	tick := opts.Tick
	if tick <= 0 {
		tick = defaultTick
	}
	workers := opts.Workers
	if workers <= 0 {
		workers = defaultWorkers
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Scheduler{
		monitors: monitors,
		runner:   runner,
		clock:    clock,
		tick:     tick,
		workers:  workers,
		logger:   logger,
	}
}

// Run blocks until ctx is cancelled, then waits for in-flight workers.
func (s *Scheduler) Run(ctx context.Context) error {
	sem := make(chan struct{}, s.workers)
	var wg sync.WaitGroup
	defer wg.Wait()

	ticker := time.NewTicker(s.tick)
	defer ticker.Stop()

	s.logger.Info("scheduler started",
		"tick", s.tick.String(),
		"workers", s.workers,
		"note", "single-instance only until distributed coordination is designed",
	)

	for {
		s.dispatch(ctx, sem, &wg)
		select {
		case <-ctx.Done():
			s.logger.Info("scheduler stopping", "reason", ctx.Err().Error())
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func (s *Scheduler) dispatch(ctx context.Context, sem chan struct{}, wg *sync.WaitGroup) {
	if ctx.Err() != nil {
		return
	}
	now := s.clock.Now().UTC()
	limit := s.workers * dueBatchFactor
	if limit < s.workers {
		limit = s.workers
	}
	due, err := s.monitors.ListDue(ctx, now, limit)
	if err != nil {
		s.logger.Error("list due monitors failed", "err", err)
		return
	}
	for _, m := range due {
		if ctx.Err() != nil {
			return
		}
		scheduledAt := m.NextCheckAt.UTC()
		nextDue := now.Add(m.Interval) // catch-up: at most one; then now+interval
		if err := s.monitors.ClaimDue(ctx, m.ID, scheduledAt, nextDue); err != nil {
			if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
				continue
			}
			s.logger.Error("claim due failed", "monitorId", m.ID, "err", err)
			continue
		}

		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			return
		}

		mon := m
		sched := scheduledAt
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			if _, err := s.runner.Execute(ctx, mon, sched); err != nil {
				s.logger.Error("run due check failed", "monitorId", mon.ID, "err", err)
			}
		}()
	}
}
