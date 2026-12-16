package scheduler

import (
	"context"
	"log/slog"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	platformotel "github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
)

const defaultStartupMaxBatches = 100

// IncidentReconciler runs incident reconciliation at startup (one full sweep,
// bounded by StartupMaxBatches) and then one batch per Interval.
type IncidentReconciler struct {
	reconcile         *usecases.ReconcileIncidents
	interval          time.Duration
	startupMaxBatches int
	logger            *slog.Logger
	newTicker         func(d time.Duration) Ticker
}

// ReconcilerOptions configures the reconciler.
type ReconcilerOptions struct {
	Interval          time.Duration // default 1m
	StartupMaxBatches int           // default 100
	Logger            *slog.Logger
	NewTicker         func(d time.Duration) Ticker
}

// NewIncidentReconciler constructs a reconciler. Nil reconcile makes Run wait for cancel.
func NewIncidentReconciler(reconcile *usecases.ReconcileIncidents, opts ReconcilerOptions) *IncidentReconciler {
	interval := opts.Interval
	if interval <= 0 {
		interval = time.Minute
	}
	startup := opts.StartupMaxBatches
	if startup <= 0 {
		startup = defaultStartupMaxBatches
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	newTicker := opts.NewTicker
	if newTicker == nil {
		newTicker = func(d time.Duration) Ticker { return timeTicker{t: time.NewTicker(d)} }
	}
	return &IncidentReconciler{
		reconcile:         reconcile,
		interval:          interval,
		startupMaxBatches: startup,
		logger:            logger,
		newTicker:         newTicker,
	}
}

// Run blocks until ctx is cancelled.
func (r *IncidentReconciler) Run(ctx context.Context) error {
	if r.reconcile == nil {
		<-ctx.Done()
		return ctx.Err()
	}
	r.startupPass(ctx)
	ticker := r.newTicker(r.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C():
			r.tick(ctx)
		}
	}
}

func (r *IncidentReconciler) startupPass(ctx context.Context) {
	for i := 0; i < r.startupMaxBatches; i++ {
		res := r.tick(ctx)
		if ctx.Err() != nil || res.PassComplete {
			return
		}
	}
	r.logger.Warn("startup incident reconciliation pass truncated; continuing periodically",
		"batches", r.startupMaxBatches)
}

func (r *IncidentReconciler) tick(ctx context.Context) usecases.ReconcileResult {
	res, err := r.reconcile.Tick(ctx)
	platformotel.ObserveReconcileTick(ctx)
	if ctx.Err() != nil {
		return res
	}
	if err != nil {
		r.logger.Warn("incident reconciliation errors", "failed", res.Failed, "err", err)
	}
	if res.Transitions > 0 || res.RetentionGaps > 0 || res.Incomplete > 0 {
		r.logger.Info("incident reconciliation progress",
			"examined", res.Examined,
			"folded", res.Folded,
			"transitions", res.Transitions,
			"incomplete", res.Incomplete,
			"retentionGaps", res.RetentionGaps,
		)
	}
	return res
}
