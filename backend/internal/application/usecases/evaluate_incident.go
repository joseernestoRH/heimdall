package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/checkcursor"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

const (
	defaultEvalMaxPages   = 10
	defaultEvalMaxRecords = 1000
	evalConflictRetries   = 3
)

// EvaluateIncident opens/resolves incidents from eligible check history.
//
// Evaluation is resumable: a per-monitor checkpoint (incident.Tracker) records
// the last check folded into the streak. Each Execute replays the checks after
// the checkpoint oldest-first, evaluating transitions at every eligible check,
// and commits the checkpoint atomically with any transition. A failed Execute
// leaves the checkpoint untouched, so the next one reprocesses the same checks
// and no outage is lost. Reads are bounded per Execute by MaxPages/MaxRecords;
// a backlog larger than the budget is consumed across subsequent Executes.
type EvaluateIncident struct {
	checks     ports.CheckRepository
	incidents  ports.IncidentRepository
	clock      ports.Clock
	thresholds incident.Thresholds
	webhookURL string // empty → transitions without outbox enqueue
	lookback   time.Duration
	pageLimit  int
	maxPages   int
	maxRecords int
}

// EvaluateIncidentOptions configures the use case.
type EvaluateIncidentOptions struct {
	OpenAfter    int
	ResolveAfter int
	WebhookURL   string
	Lookback     time.Duration // initial history window when no checkpoint exists; default 24h
	PageLimit    int           // checks per ListPage call; default ports.MaxCheckPageLimit
	MaxPages     int           // ListPage calls per Execute; default 10
	MaxRecords   int           // checks folded per Execute; default 1000
}

// NewEvaluateIncident constructs the use case.
func NewEvaluateIncident(checks ports.CheckRepository, incidents ports.IncidentRepository, clock ports.Clock, opts EvaluateIncidentOptions) *EvaluateIncident {
	if clock == nil {
		clock = systemClock{}
	}
	return &EvaluateIncident{
		checks:     checks,
		incidents:  incidents,
		clock:      clock,
		thresholds: incident.Thresholds{OpenAfter: orDefault(opts.OpenAfter, 2), ResolveAfter: orDefault(opts.ResolveAfter, 2)},
		webhookURL: opts.WebhookURL,
		lookback:   orDefaultDuration(opts.Lookback, 24*time.Hour),
		pageLimit:  min(orDefault(opts.PageLimit, ports.MaxCheckPageLimit), ports.MaxCheckPageLimit),
		maxPages:   orDefault(opts.MaxPages, defaultEvalMaxPages),
		maxRecords: orDefault(opts.MaxRecords, defaultEvalMaxRecords),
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

// Execute evaluates the monitor after a persisted check. A concurrent
// evaluator advancing the checkpoint is retried from the fresh state; any
// other error is returned with the checkpoint unchanged.
func (uc *EvaluateIncident) Execute(ctx context.Context, monitorID string) error {
	for attempt := 0; attempt < evalConflictRetries; attempt++ {
		err := uc.run(ctx, monitorID)
		if !errors.Is(err, errStaleCheckpoint) {
			return err
		}
	}
	// Another evaluator keeps winning; it owns the remaining progress.
	return nil
}

func (uc *EvaluateIncident) run(ctx context.Context, monitorID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tr, err := uc.incidents.GetTracker(ctx, monitorID)
	if err != nil {
		return fmt.Errorf("get incident checkpoint: %w", err)
	}
	tr.MonitorID = monitorID
	var openPtr *incident.Incident
	open, err := uc.incidents.GetOpenByMonitor(ctx, monitorID)
	if err == nil {
		openPtr = &open
	} else if !errors.Is(err, ports.ErrNotFound) {
		return fmt.Errorf("get open incident: %w", err)
	}

	now := uc.clock.Now().UTC()
	from := now.Add(-uc.lookback)
	if tr.LastCheckSK != "" && !tr.LastCheckAt.Before(from) {
		// Sort keys carry nanosecond time, so +1ns excludes the checkpoint itself;
		// re-reading it could otherwise consume the whole page budget.
		from = tr.LastCheckAt.Add(time.Nanosecond)
	}
	if from.After(now) {
		return nil
	}

	expected := tr.Version
	dirty := false
	folded := 0
	commit := func(d incident.Decision) error {
		err := uc.incidents.ApplyTransition(ctx, ports.IncidentTransition{
			Action:                 d.Action,
			Incident:               d.Incident,
			Event:                  d.Event,
			Enqueue:                d.Action != incident.ActionNone && uc.webhookURL != "",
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
		dirty = false
		return nil
	}

	q := ports.CheckQuery{From: from, To: now, Limit: uc.pageLimit, ConsistentRead: true, Ascending: true}
pages:
	for page := 0; page < uc.maxPages; page++ {
		p, err := uc.checks.ListPage(ctx, monitorID, q)
		if err != nil {
			return fmt.Errorf("list checks for incident evaluation: %w", err)
		}
		for _, r := range p.Items {
			sk := checkcursor.SortKey(r.ScheduledAt, r.ID)
			if sk <= tr.LastCheckSK {
				continue
			}
			tr = tr.Observe(r, sk)
			dirty = true
			folded++
			if check.IsEligible(r) {
				d, err := incident.EvaluateFor(monitorID, openPtr, tr.Streak(), uc.thresholds, r.ScheduledAt)
				if err != nil {
					return err
				}
				if d.Action != incident.ActionNone {
					if err := commit(d); err != nil {
						return err
					}
					if d.Action == incident.ActionOpen {
						inc := d.Incident
						openPtr = &inc
					} else {
						openPtr = nil
					}
				}
			}
			if folded >= uc.maxRecords {
				break pages
			}
		}
		if p.NextCursor == "" || p.NextCursor == q.Cursor {
			break
		}
		q.Cursor = p.NextCursor
	}
	if dirty {
		return commit(incident.Decision{Action: incident.ActionNone})
	}
	return nil
}
