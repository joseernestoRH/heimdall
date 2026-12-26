package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	platformotel "github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
)

const (
	defaultTick    = time.Second
	defaultWorkers = 32
	dueBatchFactor = 2

	reconcilePageSize    = 100
	reconcileMaxAttempts = 5
	reconcileBackoffBase = 100 * time.Millisecond
	reconcileBackoffMax  = 2 * time.Second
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
	// Sleep waits for d or until ctx is done. Optional; defaults to context-aware sleep.
	// Used for reconcile retry backoff (injectable in tests).
	Sleep func(ctx context.Context, d time.Duration) error
}

// PrivateDispatcher claims a private monitor schedule and creates durable agent work.
// When nil, private monitors are skipped (fail closed) rather than probed publicly.
type PrivateDispatcher interface {
	Execute(ctx context.Context, m monitor.Monitor, scheduledAt time.Time) (ports.RemoteJob, error)
}

// LocationEnqueuer inserts agent jobs after a public/mixed claim.
type LocationEnqueuer interface {
	Execute(ctx context.Context, m monitor.Monitor, loc probe.Location, scheduledAt time.Time) (ports.RemoteJob, error)
}

// Scheduler polls for due monitors and runs bounded workers.
//
// Consistency notes (single instance only):
//   - Worker capacity is reserved before ClaimDue so saturation never advances NextCheckAt.
//   - ClaimDue returns authoritative monitor config; GSI projections are not used for probing.
//   - At most one in-flight execution per monitor ID.
//   - Crash after claim and before persistence skips that scheduled slot (at-most-once under crash).
//   - The due GSI uses a single bucket ("due"); shard buckets before large multi-tenant scale-out.
//   - Startup fails if schedule reconciliation cannot complete after bounded retries.
//   - Private monitors use PrivateDispatcher; they never fall back to the public probe pool.
type Scheduler struct {
	monitors  ports.MonitorRepository
	runner    *usecases.RunDueCheck
	private   PrivateDispatcher
	enqueue   LocationEnqueuer
	clock     ports.Clock
	tick      time.Duration
	workers   int
	logger    *slog.Logger
	newTicker func(d time.Duration) Ticker
	sleep     func(ctx context.Context, d time.Duration) error

	inFlight sync.Map // monitorID -> struct{}
}

// New constructs a scheduler.
func New(monitors ports.MonitorRepository, runner *usecases.RunDueCheck, clock ports.Clock, opts Options) *Scheduler {
	return NewWithPrivate(monitors, runner, nil, clock, opts)
}

// WithLocationEnqueuer attaches multi-location agent job insertion.
func (s *Scheduler) WithLocationEnqueuer(enq LocationEnqueuer) *Scheduler {
	if s != nil {
		s.enqueue = enq
	}
	return s
}

// NewWithPrivate constructs a scheduler that can dispatch private agent work.
func NewWithPrivate(monitors ports.MonitorRepository, runner *usecases.RunDueCheck, private PrivateDispatcher, clock ports.Clock, opts Options) *Scheduler {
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
	sleep := opts.Sleep
	if sleep == nil {
		sleep = sleepWithContext
	}
	return &Scheduler{
		monitors:  monitors,
		runner:    runner,
		private:   private,
		enqueue:   nil,
		clock:     clock,
		tick:      tick,
		workers:   workers,
		logger:    logger,
		newTicker: newTicker,
		sleep:     sleep,
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Run blocks until ctx is cancelled, then waits for in-flight workers.
// Schedule reconciliation must complete before dispatch starts; incomplete
// migration after exhausted retries fails startup explicitly.
func (s *Scheduler) Run(ctx context.Context) error {
	if err := s.reconcileSchedules(ctx); err != nil {
		s.logger.Error("schedule reconcile failed; refusing to start dispatch", "err", err)
		return fmt.Errorf("schedule reconcile: %w", err)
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
	attempt := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		page, err := s.monitors.ReconcileMissingSchedules(ctx, now, cursor, reconcilePageSize)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return err
			}
			attempt++
			s.logger.Error("schedule reconcile page failed",
				"err", err,
				"attempt", attempt,
				"maxAttempts", reconcileMaxAttempts,
				"cursor", cursor,
				"page", pages,
				"updated", totalUpdated,
				"examined", totalExamined,
				"conflicts", totalConflicts,
			)
			if attempt >= reconcileMaxAttempts {
				return fmt.Errorf("schedule reconcile exhausted retries after %d attempts at cursor %q: %w",
					attempt, cursor, err)
			}
			backoff := reconcileBackoff(attempt)
			s.logger.Info("schedule reconcile retrying",
				"attempt", attempt,
				"backoff", backoff.String(),
				"cursor", cursor,
			)
			if sleepErr := s.sleep(ctx, backoff); sleepErr != nil {
				return sleepErr
			}
			// Preserve cursor: retry the same page without discarding progress.
			continue
		}
		attempt = 0 // successful page resets transient streak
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

func reconcileBackoff(attempt int) time.Duration {
	if attempt <= 0 {
		return reconcileBackoffBase
	}
	// attempt 1 → base, 2 → 2*base, 3 → 4*base, ... capped.
	d := reconcileBackoffBase << (attempt - 1)
	if d > reconcileBackoffMax || d <= 0 {
		return reconcileBackoffMax
	}
	return d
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
	platformotel.ObserveSchedulerLag(ctx, maxDueLag(now, due))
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
		legacyPrivate := m.ExecutionMode() == monitor.ExecutionPrivateAgent && len(m.AgentLocations()) <= 1 && !m.HasPublicLocation()
		if legacyPrivate {
			if s.private == nil {
				<-sem
				s.endMonitor(m.ID)
				s.logger.Error("private monitor due but dispatcher unset; skipping", "monitorId", m.ID)
				continue
			}
			mon := m
			sched := scheduledAt
			wg.Add(1)
			go func(mon monitor.Monitor, sched time.Time) {
				defer wg.Done()
				defer func() { <-sem }()
				defer s.endMonitor(mon.ID)
				if _, err := s.private.Execute(ctx, mon, sched); err != nil {
					if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
						return
					}
					if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
						s.logger.Error("dispatch private failed", "monitorId", mon.ID, "err", err)
					}
				}
			}(mon, sched)
			continue
		}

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
			if mon.HasPublicLocation() {
				runCtx, cancel := context.WithTimeout(ctx, probe.MonitorBudget(mon.Timeout))
				_, err := s.runner.Execute(runCtx, mon, sched)
				cancel()
				if err != nil {
					if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
						s.logger.Error("run due check failed", "monitorId", mon.ID, "err", err)
					}
				}
			}
			if s.enqueue != nil {
				for _, loc := range mon.AgentLocations() {
					if _, err := s.enqueue.Execute(ctx, mon, loc, sched); err != nil {
						if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotFound) {
							continue
						}
						if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
							s.logger.Error("enqueue agent location failed", "monitorId", mon.ID, "agentId", loc.AgentID, "err", err)
						}
					}
				}
			} else if len(mon.AgentLocations()) > 0 {
				s.logger.Error("agent locations due but enqueuer unset", "monitorId", mon.ID)
			}
		}(mon, sched)
	}
}

func maxDueLag(now time.Time, due []monitor.Monitor) time.Duration {
	var maxLag time.Duration
	for i := range due {
		if due[i].NextCheckAt.IsZero() {
			continue
		}
		if lag := now.Sub(due[i].NextCheckAt.UTC()); lag > maxLag {
			maxLag = lag
		}
	}
	return maxLag
}

func (s *Scheduler) tryBeginMonitor(id string) bool {
	_, loaded := s.inFlight.LoadOrStore(id, struct{}{})
	return !loaded
}

func (s *Scheduler) endMonitor(id string) {
	s.inFlight.Delete(id)
}
