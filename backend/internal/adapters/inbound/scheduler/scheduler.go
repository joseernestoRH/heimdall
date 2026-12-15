package scheduler

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

const (
	defaultTick    = time.Second
	defaultWorkers = 32
	dueBatchFactor = 2
)

// Ticker abstracts time.Ticker for deterministic tests.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

type timeTicker struct{ t *time.Ticker }

func (t timeTicker) C() <-chan time.Time { return t.t.C }
func (t timeTicker) Stop()               { t.t.Stop() }

// Options configures the single-instance scheduler.
type Options struct {
	Tick      time.Duration
	Workers   int
	Logger    *slog.Logger
	NewTicker func(d time.Duration) Ticker // optional; defaults to time.NewTicker
}

// Scheduler polls for due monitors and runs bounded workers.
//
// Consistency notes (single instance only):
//   - Worker capacity is reserved before ClaimDue so saturation never advances NextCheckAt.
//   - ClaimDue returns authoritative monitor config; GSI projections are not used for probing.
//   - At most one in-flight execution per monitor ID.
//   - Crash after claim and before persistence skips that scheduled slot (at-most-once under crash).
//   - The due GSI uses a single bucket ("due"); shard buckets before large multi-tenant scale.
type Scheduler struct {
	monitors  ports.MonitorRepository
	runner    *usecases.RunDueCheck
	clock     ports.Clock
	tick      time.Duration
	workers   int
	logger    *slog.Logger
	newTicker func(d time.Duration) Ticker

	inFlight sync.Map // monitorID -> struct{}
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
	newTicker := opts.NewTicker
	if newTicker == nil {
		newTicker = func(d time.Duration) Ticker {
			return timeTicker{t: time.NewTicker(d)}
		}
	}
	return &Scheduler{
		monitors:  monitors,
		runner:    runner,
		clock:     clock,
		tick:      tick,
		workers:   workers,
		logger:    logger,
		newTicker: newTicker,
	}
}

const reconcilePageSize = 100

// Run blocks until ctx is cancelled, then waits for in-flight workers.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.reconcileSchedules(ctx); err != nil {
		s.logger.Error("schedule reconcile failed", "err", err)
		// Continue: monitors that already have schedules remain dispatchable.
	}

	sem := make(chan struct{}, s.workers)
	var wg sync.WaitGroup
	defer wg.Wait()

	ticker := s.newTicker(s.tick)
	defer ticker.Stop()

	s.logger.Info("scheduler started",
		"tick", s.tick.String(),
		"workers", s.workers,
		"note", "single-instance only; claim-before-probe is at-most-once under crash",
	)

	for {
		s.dispatch(ctx, sem, &wg)
		select {
		case <-ctx.Done():
			s.logger.Info("scheduler stopping", "reason", ctx.Err().Error())
			return ctx.Err()
		case <-ticker.C():
		}
	}
}

func (s *Scheduler) reconcileSchedules(ctx context.Context) error {
	now := s.clock.Now().UTC()
	cursor := ""
	totalUpdated, totalExamined, totalConflicts, pages := 0, 0, 0, 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, err := s.monitors.ReconcileMissingSchedules(ctx, now, cursor, reconcilePageSize)
		if err != nil {
			s.logger.Error("schedule reconcile page failed",
				"err", err,
				"page", pages,
				"updated", totalUpdated,
				"examined", totalExamined,
				"conflicts", totalConflicts,
			)
			return err
		}
		pages++
		totalUpdated += page.Updated
		totalExamined += page.Examined
		totalConflicts += page.Conflicts
		s.logger.Info("schedule reconcile page",
			"page", pages,
			"updated", page.Updated,
			"examined", page.Examined,
			"conflicts", page.Conflicts,
			"hasMore", page.NextCursor != "",
		)
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
	}
	if totalUpdated > 0 || totalExamined > 0 {
		s.logger.Info("schedule reconcile complete",
			"updated", totalUpdated,
			"examined", totalExamined,
			"conflicts", totalConflicts,
			"pages", pages,
		)
	}
	return nil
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
		if !s.tryBeginMonitor(m.ID) {
			continue // overlapping execution excluded
		}

		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			s.endMonitor(m.ID)
			return
		default:
			// Saturated: do not claim / advance NextCheckAt.
			s.endMonitor(m.ID)
			continue
		}

		scheduledAt := m.NextCheckAt.UTC()
		claimNow := s.clock.Now().UTC()
		nextDue := claimNow.Add(m.Interval)

		claimed, err := s.monitors.ClaimDue(ctx, m.ID, scheduledAt, nextDue, m.Version)
		if err != nil {
			<-sem
			s.endMonitor(m.ID)
			if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
				continue
			}
			s.logger.Error("claim due failed", "monitorId", m.ID, "err", err)
			continue
		}

		mon := claimed
		sched := scheduledAt
		wg.Add(1)
		go func(mon monitor.Monitor, sched time.Time) {
			defer wg.Done()
			defer func() { <-sem }()
			defer s.endMonitor(mon.ID)
			if _, err := s.runner.Execute(ctx, mon, sched); err != nil {
				if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
					s.logger.Error("run due check failed", "monitorId", mon.ID, "err", err)
				}
			}
		}(mon, sched)
	}
}

func (s *Scheduler) tryBeginMonitor(id string) bool {
	_, loaded := s.inFlight.LoadOrStore(id, struct{}{})
	return !loaded
}

func (s *Scheduler) endMonitor(id string) {
	s.inFlight.Delete(id)
}
