package ownerattr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// ErrUnresolvedConflicts means the scan finished with conditional conflicts
// still outstanding. The completion marker is not written.
var ErrUnresolvedConflicts = errors.New("unresolved incident owner conflicts")

// Summary is the cumulative result logged at the end of a run.
type Summary struct {
	Examined       int
	Updated        int
	Unattributable int
	Conflicts      int
	Cursor         string
	Completed      bool
	DryRun         bool
}

// CompletionMarker records that a non-dry-run finished with zero conflicts.
type CompletionMarker interface {
	MarkCompleted(ctx context.Context, summary Summary) error
}

// Markers fans a completion signal out to each destination.
type Markers []CompletionMarker

// MarkCompleted writes every marker, joining errors.
func (m Markers) MarkCompleted(ctx context.Context, summary Summary) error {
	var errs []error
	for _, marker := range m {
		if marker == nil {
			continue
		}
		if err := marker.MarkCompleted(ctx, summary); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// MarkerFunc adapts a function to CompletionMarker.
type MarkerFunc func(ctx context.Context, summary Summary) error

// MarkCompleted calls the function.
func (f MarkerFunc) MarkCompleted(ctx context.Context, summary Summary) error {
	if f == nil {
		return nil
	}
	return f(ctx, summary)
}

// Options configures one migration invocation.
type Options struct {
	// Dataset and Version bind hosted resumes to a physical table pair and
	// migration algorithm. Both are empty only for local development.
	Dataset      string
	Version      string
	DryRun       bool
	PageSize     int
	ResumeCursor string
	Store        Store
	Reconciler   ports.IncidentOwnerReconciler
	Marker       CompletionMarker
	Logger       *slog.Logger
	Now          func() time.Time
}

// Run scans until the cursor is exhausted, saving a checkpoint after every
// successfully resolved page. An incomplete checkpoint is the resume point.
// A completed checkpoint starts a fresh idempotent run. Dry runs never
// consume or replace a checkpoint.
func Run(ctx context.Context, opts Options) (Summary, error) {
	if opts.Store == nil {
		return Summary{}, fmt.Errorf("migration checkpoint store is required")
	}
	if opts.Reconciler == nil {
		return Summary{}, fmt.Errorf("migration reconciler is required")
	}
	if opts.PageSize <= 0 {
		opts.PageSize = 100
	}
	now := opts.Now
	if now == nil {
		now = func() time.Time { return time.Now().UTC() }
	}

	cursor, stats, resumed, err := resumeFrom(ctx, opts)
	if err != nil {
		return Summary{}, err
	}
	if opts.Logger != nil {
		opts.Logger.Info("migration checkpoint",
			"resumed", resumed,
			"hasCursor", cursor != "",
			"examined", stats.examined,
			"updated", stats.updated,
			"unattributable", stats.unattributable,
			"conflicts", stats.conflicts,
			"dryRun", opts.DryRun,
		)
	}

	for {
		if err := ctx.Err(); err != nil {
			return stats.summary(cursor, false, opts.DryRun), err
		}
		page, err := opts.Reconciler.ReconcileMissingOwnerAttributes(ctx, cursor, opts.PageSize)
		if err != nil {
			return stats.summary(cursor, false, opts.DryRun), err
		}
		stats.add(page)
		// Do not advance a hosted checkpoint past an unresolved page.
		if opts.Dataset != "" && stats.conflicts != 0 {
			return stats.summary(cursor, false, opts.DryRun), ErrUnresolvedConflicts
		}
		next := page.NextCursor
		if next != "" && next == cursor {
			return stats.summary(cursor, false, opts.DryRun), fmt.Errorf("incident owner reconcile repeated cursor")
		}
		done := next == ""
		completed := done && !opts.DryRun && stats.conflicts == 0
		cp := Checkpoint{
			Dataset:        opts.Dataset,
			Version:        opts.Version,
			Cursor:         next,
			Examined:       stats.examined,
			Updated:        stats.updated,
			Unattributable: stats.unattributable,
			Conflicts:      stats.conflicts,
			Completed:      completed,
			DryRun:         opts.DryRun,
			UpdatedAt:      now().UTC(),
		}
		if !opts.DryRun {
			if err := saveCheckpoint(ctx, opts.Store, cp); err != nil {
				return stats.summary(next, false, opts.DryRun), fmt.Errorf("save checkpoint: %w", err)
			}
		}
		if opts.Logger != nil {
			opts.Logger.Info("migrate page",
				"examined", page.Examined,
				"updated", page.Updated,
				"unattributable", page.SkippedUnattributable,
				"conflicts", page.Conflicts,
				"hasNext", next != "",
				"dryRun", opts.DryRun,
			)
		}
		cursor = next
		if done {
			break
		}
	}

	sum := stats.summary("", !opts.DryRun && stats.conflicts == 0, opts.DryRun)
	if opts.DryRun {
		return sum, nil
	}
	if stats.conflicts > 0 {
		return sum, fmt.Errorf("%w: conflicts=%d unattributable=%d updated=%d examined=%d",
			ErrUnresolvedConflicts, sum.Conflicts, sum.Unattributable, sum.Updated, sum.Examined)
	}
	if err := ctx.Err(); err != nil {
		sum.Completed = false
		return sum, err
	}
	if opts.Marker != nil {
		if err := opts.Marker.MarkCompleted(ctx, sum); err != nil {
			sum.Completed = false
			return sum, fmt.Errorf("write migration marker: %w", err)
		}
	}
	return sum, nil
}

// saveCheckpoint persists a resolved page even when the run context is already
// canceled (deadline or SIGTERM arrived after the page succeeded).
func saveCheckpoint(ctx context.Context, store Store, cp Checkpoint) error {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return store.Save(saveCtx, cp)
}

type tally struct {
	examined       int
	updated        int
	unattributable int
	conflicts      int
}

func (t *tally) add(p ports.IncidentOwnerReconcilePage) {
	t.examined += p.Examined
	t.updated += p.Updated
	t.unattributable += p.SkippedUnattributable
	t.conflicts += p.Conflicts
}

func (t tally) summary(cursor string, completed, dryRun bool) Summary {
	return Summary{
		Examined:       t.examined,
		Updated:        t.updated,
		Unattributable: t.unattributable,
		Conflicts:      t.conflicts,
		Cursor:         cursor,
		Completed:      completed,
		DryRun:         dryRun,
	}
}

func resumeFrom(ctx context.Context, opts Options) (cursor string, stats tally, resumed bool, err error) {
	if (opts.Dataset == "") != (opts.Version == "") {
		return "", tally{}, false, errors.New("migration dataset and version must be supplied together")
	}
	if opts.DryRun {
		if opts.ResumeCursor != "" {
			return "", tally{}, false, errors.New("dry runs must scan from the beginning")
		}
		return "", tally{}, false, nil
	}
	if opts.Dataset != "" {
		if opts.Marker == nil {
			return "", tally{}, false, errors.New("hosted migration requires verification")
		}
		switch opts.Store.(type) {
		case FileStore, *FileStore:
			return "", tally{}, false, errors.New("a file cannot resume a hosted migration")
		}
	}
	stored, found, err := opts.Store.Load(ctx)
	if err != nil {
		return "", tally{}, false, fmt.Errorf("load checkpoint: %w", err)
	}
	if found && stored.Cursor != "" && !stored.Completed && !stored.DryRun {
		if stored.Dataset != opts.Dataset || stored.Version != opts.Version {
			return "", tally{}, false, errors.New("checkpoint dataset or version mismatch; archive the old checkpoint before restarting")
		}
		if opts.Dataset != "" && (stored.Conflicts != 0 || stored.Examined < 0 || stored.Updated < 0 ||
			stored.Unattributable < 0 || stored.Updated > stored.Examined-stored.Unattributable) {
			return "", tally{}, false, errors.New("invalid incident migration checkpoint counts")
		}
		cursor = stored.Cursor
		resumed = true
		stats = tally{
			examined:       stored.Examined,
			updated:        stored.Updated,
			unattributable: stored.Unattributable,
			conflicts:      stored.Conflicts,
		}
	}
	if opts.ResumeCursor != "" && opts.ResumeCursor != cursor {
		if opts.Dataset != "" {
			return "", tally{}, false, errors.New("resume cursor does not match a pending checkpoint")
		}
		return opts.ResumeCursor, tally{}, true, nil
	}
	return cursor, stats, resumed, nil
}
