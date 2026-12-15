package usecases

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

const defaultReconcileBatch = 100

// ReconcileIncidents re-evaluates incidents independently of check execution,
// so checks persisted before a crash, a failed inline evaluation, or a pause
// of the monitor are still folded into the checkpoint.
//
// Each Tick sweeps one bounded page of monitor IDs (enabled and paused) and
// runs one bounded Evaluate per monitor; the sweep cursor wraps when a pass
// completes. Work per Tick is therefore O(batch) reads, never a full scan.
// Evaluation is idempotent (versioned checkpoint, chronological replay), so
// overlapping with inline evaluation is safe; EvaluateIncident serializes
// runs for the same monitor in-process.
type ReconcileIncidents struct {
	monitors ports.MonitorRepository
	evaluate *EvaluateIncident
	batch    int

	mu     sync.Mutex
	cursor string
}

// ReconcileResult summarizes one Tick.
type ReconcileResult struct {
	Examined      int  // monitors evaluated
	Folded        int  // checks folded across monitors
	Transitions   int  // incidents opened/resolved
	Incomplete    int  // monitors with backlog left (budget reached)
	RetentionGaps int  // monitors whose checkpoint predates retention
	Failed        int  // monitors whose evaluation returned an error
	PassComplete  bool // the sweep reached the end and wrapped
}

// NewReconcileIncidents constructs the use case. batch <= 0 uses 100.
func NewReconcileIncidents(monitors ports.MonitorRepository, evaluate *EvaluateIncident, batch int) *ReconcileIncidents {
	return &ReconcileIncidents{
		monitors: monitors,
		evaluate: evaluate,
		batch:    min(orDefault(batch, defaultReconcileBatch), ports.MaxMonitorIDPageLimit),
	}
}

// Tick processes one page of monitors. Evaluation errors do not stop the page;
// they are joined into the returned error (monitor IDs and repository errors
// only). Only one Tick runs at a time.
func (uc *ReconcileIncidents) Tick(ctx context.Context) (ReconcileResult, error) {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	var res ReconcileResult
	if err := ctx.Err(); err != nil {
		return res, err
	}
	page, err := uc.monitors.ListMonitorIDs(ctx, uc.cursor, uc.batch)
	if err != nil {
		return res, fmt.Errorf("list monitors for incident reconciliation: %w", err)
	}
	if page.NextCursor != "" && page.NextCursor == uc.cursor {
		uc.cursor = ""
		return res, fmt.Errorf("incident reconciliation: monitor sweep cursor did not progress")
	}
	var errs []error
	for _, id := range page.IDs {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			return res, errors.Join(errs...)
		}
		r, err := uc.evaluate.Evaluate(ctx, id)
		res.Examined++
		res.Folded += r.Folded
		res.Transitions += r.Transitions
		if r.RetentionGap {
			res.RetentionGaps++
		}
		if err != nil {
			res.Failed++
			errs = append(errs, fmt.Errorf("monitor %s: %w", id, err))
			continue
		}
		if !r.Complete {
			res.Incomplete++
		}
	}
	uc.cursor = page.NextCursor
	res.PassComplete = page.NextCursor == ""
	return res, errors.Join(errs...)
}
