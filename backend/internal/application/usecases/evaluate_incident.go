package usecases

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/checkcursor"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
	"strings"
)

const (
	defaultEvalMaxPages   = 10
	defaultEvalMaxRecords = 1000
	evalConflictRetries   = 3
	evalLockStripes       = 64
)

// ErrEvaluationCursor reports a check page that did not make progress: a
// repeated cursor, or records at or before the checkpoint / out of order.
// The evaluation stops without committing uncommitted progress.
var ErrEvaluationCursor = errors.New("incident evaluation: non-progressing check cursor")

// EvaluateIncident opens/resolves incidents from eligible check history.
//
// Evaluation is resumable: a per-monitor checkpoint (incident.Tracker) records
// the last check folded into the streak. Each run replays the checks after the
// checkpoint oldest-first, evaluating transitions at every eligible check, and
// commits the checkpoint atomically with any transition. A failed run leaves
// the checkpoint at its last successful commit, so the next run (inline after
// a check, or the reconciler) reprocesses the same checks and no outage is
// lost. Reads are bounded per run by MaxPages/MaxRecords; a larger backlog is
// consumed across subsequent runs.
//
// Runs for the same monitor are serialized in-process; across processes the
// versioned checkpoint makes concurrent runs safe (the loser retries).
type EvaluateIncident struct {
	checks      ports.CheckRepository
	incidents   ports.IncidentRepository
	monitors    ports.MonitorRepository // optional; resolves the owner of opened incidents
	clock       ports.Clock
	thresholds  incident.Thresholds
	webhookURL  string // empty → transitions without outbox enqueue
	destination string
	lookback    time.Duration
	pageLimit   int
	maxPages    int
	maxRecords  int
	locks       [evalLockStripes]sync.Mutex
}

// EvaluateIncidentOptions configures the use case.
type EvaluateIncidentOptions struct {
	OpenAfter    int
	ResolveAfter int
	WebhookURL   string
	Lookback     time.Duration // oldest check considered (check retention); default 24h
	PageLimit    int           // checks per ListPage call; default ports.MaxCheckPageLimit
	MaxPages     int           // ListPage calls per run; default 10
	MaxRecords   int           // checks folded per run; default 1000
	// Monitors resolves the owner stamped on opened incidents when the caller
	// does not supply it (reconciler). Nil leaves such incidents owner-less.
	Monitors ports.MonitorRepository
}

// EvaluationResult describes one run.
type EvaluationResult struct {
	Folded      int  // checks folded into the checkpoint and committed
	Transitions int  // incidents opened or resolved
	Complete    bool // every check up to now was folded (no backlog left)
	// RetentionGap is set when the checkpoint is older than the lookback
	// window: checks between them may have expired and were never evaluated.
	RetentionGap bool
}

// NewEvaluateIncident constructs the use case.
func NewEvaluateIncident(checks ports.CheckRepository, incidents ports.IncidentRepository, clock ports.Clock, opts EvaluateIncidentOptions) *EvaluateIncident {
	if clock == nil {
		clock = systemClock{}
	}
	return &EvaluateIncident{
		checks:      checks,
		incidents:   incidents,
		monitors:    opts.Monitors,
		clock:       clock,
		thresholds:  incident.Thresholds{OpenAfter: orDefault(opts.OpenAfter, 2), ResolveAfter: orDefault(opts.ResolveAfter, 2)},
		webhookURL:  opts.WebhookURL,
		destination: incident.DestinationID(opts.WebhookURL),
		lookback:    orDefaultDuration(opts.Lookback, 24*time.Hour),
		pageLimit:   min(orDefault(opts.PageLimit, ports.MaxCheckPageLimit), ports.MaxCheckPageLimit),
		maxPages:    orDefault(opts.MaxPages, defaultEvalMaxPages),
		maxRecords:  orDefault(opts.MaxRecords, defaultEvalMaxRecords),
	}
}

func orDefault(v, def int) int {
	if v <= 0 {
		return def
	}
	return v
}

func orDefaultDuration(v, def time.Duration) time.Duration {
	if v <= 0 {
		return def
	}
	return v
}

// errStaleCheckpoint signals that another evaluator advanced the checkpoint.
var errStaleCheckpoint = errors.New("incident checkpoint advanced concurrently")

// Execute evaluates the monitor after a persisted check.
func (uc *EvaluateIncident) Execute(ctx context.Context, monitorID string) error {
	_, err := uc.Evaluate(ctx, monitorID)
	return err
}

// ExecuteForOwner is Execute with the monitor owner already known.
func (uc *EvaluateIncident) ExecuteForOwner(ctx context.Context, monitorID, ownerID string) error {
	_, err := uc.evaluate(ctx, monitorID, ownerID)
	return err
}

// ExecuteForOwnerLocation evaluates one location independently.
func (uc *EvaluateIncident) ExecuteForOwnerLocation(ctx context.Context, monitorID, ownerID, locationID string) error {
	_, err := uc.evaluate(ctx, incident.LocationScope(monitorID, locationID), ownerID)
	return err
}

// Evaluate runs one bounded evaluation. A concurrent evaluator advancing the
// checkpoint is retried from the fresh state; any other error is returned with
// the checkpoint at its last successful commit.
func (uc *EvaluateIncident) Evaluate(ctx context.Context, monitorID string) (EvaluationResult, error) {
	return uc.evaluate(ctx, monitorID, "")
}

func (uc *EvaluateIncident) evaluate(ctx context.Context, monitorID, ownerID string) (EvaluationResult, error) {
	realID, loc := incident.SplitLocationScope(monitorID)
	if loc == "public" && !strings.Contains(monitorID, "\x1e") && uc.monitors != nil {
		if m, err := uc.monitors.GetByID(ctx, realID); err == nil {
			locs := m.EffectiveLocations()
			if len(locs) > 1 {
				var combined EvaluationResult
				combined.Complete = true
				for _, l := range locs {
					part, err := uc.evaluateScope(ctx, incident.LocationScope(m.ID, l.ID()), ownerID)
					combined.Folded += part.Folded
					combined.Transitions += part.Transitions
					if !part.Complete {
						combined.Complete = false
					}
					if part.RetentionGap {
						combined.RetentionGap = true
					}
					if err != nil {
						return combined, err
					}
				}
				return combined, nil
			}
		}
	}
	return uc.evaluateScope(ctx, monitorID, ownerID)
}

func (uc *EvaluateIncident) evaluateScope(ctx context.Context, monitorID, ownerID string) (EvaluationResult, error) {
	mu := &uc.locks[stripe(monitorID)]
	mu.Lock()
	defer mu.Unlock()
	for attempt := 0; attempt < evalConflictRetries; attempt++ {
		res, err := uc.run(ctx, monitorID, ownerID)
		if !errors.Is(err, errStaleCheckpoint) {
			return res, err
		}
	}
	return EvaluationResult{}, nil
}

func stripe(monitorID string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(monitorID))
	return int(h.Sum32() % evalLockStripes)
}

// ownerFor returns the owner to stamp on a newly opened incident. A deleted
// monitor yields an owner-less incident (invisible to owner reads); any other
// lookup failure aborts the run so the checkpoint is not advanced.
func (uc *EvaluateIncident) ownerFor(ctx context.Context, monitorID, ownerID string) (string, error) {
	if ownerID != "" || uc.monitors == nil {
		return ownerID, nil
	}
	m, err := uc.monitors.GetByID(ctx, monitorID)
	if errors.Is(err, ports.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("resolve incident owner: %w", err)
	}
	return m.OwnerID, nil
}

func (uc *EvaluateIncident) run(ctx context.Context, monitorID, ownerID string) (EvaluationResult, error) {
	var res EvaluationResult
	if err := ctx.Err(); err != nil {
		return res, err
	}
	tr, err := uc.incidents.GetTracker(ctx, monitorID)
	if err != nil {
		return res, fmt.Errorf("get incident checkpoint: %w", err)
	}
	tr.MonitorID = monitorID

	now := uc.clock.Now().UTC()
	from := now.Add(-uc.lookback)
	if tr.LastCheckSK != "" {
		if tr.LastCheckAt.Before(from) {
			res.RetentionGap = true
		} else {
			// Sort keys carry nanosecond time, so +1ns excludes the checkpoint itself.
			from = tr.LastCheckAt.Add(time.Nanosecond)
		}
	}
	if from.After(now) {
		res.Complete = true
		return res, nil
	}

	var (
		openPtr    *incident.Incident
		openLoaded bool
		expected   = tr.Version
		pending    = 0 // folded but not yet committed
		lastSK     = tr.LastCheckSK
	)
	loadOpen := func() error {
		if openLoaded {
			return nil
		}
		open, err := uc.incidents.GetOpenByMonitor(ctx, monitorID)
		switch {
		case err == nil:
			openPtr = &open
		case errors.Is(err, ports.ErrNotFound):
		default:
			return fmt.Errorf("get open incident: %w", err)
		}
		openLoaded = true
		return nil
	}
	commit := func(d incident.Decision) error {
		enqueue := d.Action != incident.ActionNone && uc.webhookURL != ""
		if enqueue {
			d.Event.Destination = uc.destination
		}
		err := uc.incidents.ApplyTransition(ctx, ports.IncidentTransition{
			Action:                 d.Action,
			Incident:               d.Incident,
			Event:                  d.Event,
			Enqueue:                enqueue,
			Tracker:                tr,
			ExpectedTrackerVersion: expected,
		})
		if errors.Is(err, ports.ErrConflict) {
			return errStaleCheckpoint
		}
		if err != nil {
			return fmt.Errorf("apply incident transition: %w", err)
		}
		expected++
		tr.Version = expected
		res.Folded += pending
		pending = 0
		if d.Action != incident.ActionNone {
			res.Transitions++
		}
		return nil
	}

	realMonitor, wantLoc := incident.SplitLocationScope(monitorID)
	q := ports.CheckQuery{From: from, To: now, Limit: uc.pageLimit, ConsistentRead: true, Ascending: true}
	exhausted := false
pages:
	for page := 0; page < uc.maxPages; page++ {
		p, err := uc.checks.ListPage(ctx, realMonitor, q)
		if err != nil {
			return res, fmt.Errorf("list checks for incident evaluation: %w", err)
		}
		for _, r := range p.Items {
			gotLoc := r.LocationID
			if gotLoc == "" {
				gotLoc = "public"
			}
			sk := checkcursor.SortKey(r.ScheduledAt, r.ID)
			if gotLoc != wantLoc {
				if sk > lastSK {
					lastSK = sk
				}
				continue
			}
			if sk <= lastSK {
				return res, fmt.Errorf("%w: check %s not after %s", ErrEvaluationCursor, sk, lastSK)
			}
			lastSK = sk
			if err := loadOpen(); err != nil {
				return res, err
			}
			tr = tr.Observe(r, sk)
			pending++
			if check.IsEligible(r) {
				d, err := incident.EvaluateFor(monitorID, openPtr, tr.Streak(), uc.thresholds, r.ScheduledAt)
				if err != nil {
					return res, err
				}
				if d.Incident.LocationID == "" {
					d.Incident.LocationID = wantLoc
				}
				if d.Action == incident.ActionOpen || d.Action == incident.ActionResolve {
					if ownerID, err = uc.ownerFor(ctx, realMonitor, ownerID); err != nil {
						return res, err
					}
					d.Incident.OwnerID = ownerID
				}
				if d.Action != incident.ActionNone {
					if err := commit(d); err != nil {
						return res, err
					}
					if d.Action == incident.ActionOpen {
						inc := d.Incident
						openPtr = &inc
					} else {
						openPtr = nil
					}
				}
			}
			if res.Folded+pending >= uc.maxRecords {
				break pages
			}
		}
		if p.NextCursor == "" {
			exhausted = true
			break
		}
		if p.NextCursor == q.Cursor {
			return res, fmt.Errorf("%w: repeated cursor", ErrEvaluationCursor)
		}
		q.Cursor = p.NextCursor
	}
	if pending > 0 {
		if err := commit(incident.Decision{Action: incident.ActionNone}); err != nil {
			return res, err
		}
	}
	res.Complete = exhausted
	return res, nil
}
