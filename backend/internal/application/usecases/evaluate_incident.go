package usecases

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

const streakLookback = ports.MaxCheckPageLimit

// EvaluateIncident opens/resolves incidents from eligible check history.
type EvaluateIncident struct {
	checks     ports.CheckRepository
	incidents  ports.IncidentRepository
	clock      ports.Clock
	thresholds incident.Thresholds
	webhookURL string // empty → transitions without outbox enqueue
	lookback   time.Duration
}

// EvaluateIncidentOptions configures the use case.
type EvaluateIncidentOptions struct {
	OpenAfter    int
	ResolveAfter int
	WebhookURL   string
	Lookback     time.Duration // history window for streak; default 24h
}

// NewEvaluateIncident constructs the use case.
func NewEvaluateIncident(checks ports.CheckRepository, incidents ports.IncidentRepository, clock ports.Clock, opts EvaluateIncidentOptions) *EvaluateIncident {
	if clock == nil {
		clock = systemClock{}
	}
	openAfter := opts.OpenAfter
	if openAfter <= 0 {
		openAfter = 2
	}
	resolveAfter := opts.ResolveAfter
	if resolveAfter <= 0 {
		resolveAfter = 2
	}
	lookback := opts.Lookback
	if lookback <= 0 {
		lookback = 24 * time.Hour
	}
	return &EvaluateIncident{
		checks:     checks,
		incidents:  incidents,
		clock:      clock,
		thresholds: incident.Thresholds{OpenAfter: openAfter, ResolveAfter: resolveAfter},
		webhookURL: opts.WebhookURL,
		lookback:   lookback,
	}
}

// Execute evaluates the monitor after a persisted check.
// ErrConflict from a racing transition is ignored (another worker won).
func (uc *EvaluateIncident) Execute(ctx context.Context, monitorID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	now := uc.clock.Now().UTC()
	page, err := uc.checks.ListPage(ctx, monitorID, ports.CheckQuery{
		From:           now.Add(-uc.lookback),
		To:             now,
		Limit:          streakLookback,
		ConsistentRead: true,
	})
	if err != nil {
		return fmt.Errorf("list checks for streak: %w", err)
	}
	streak := incident.CountStreak(page.Items)

	var openPtr *incident.Incident
	open, err := uc.incidents.GetOpenByMonitor(ctx, monitorID)
	if err == nil {
		openPtr = &open
	} else if !errors.Is(err, ports.ErrNotFound) {
		return err
	}

	decision, err := incident.EvaluateFor(monitorID, openPtr, streak, uc.thresholds, now)
	if err != nil {
		return err
	}
	if decision.Action == incident.ActionNone {
		return nil
	}
	enqueue := uc.webhookURL != ""
	err = uc.incidents.ApplyTransition(ctx, ports.IncidentTransition{
		Action:   decision.Action,
		Incident: decision.Incident,
		Event:    decision.Event,
		Enqueue:  enqueue,
	})
	if errors.Is(err, ports.ErrConflict) {
		return nil
	}
	return err
}
