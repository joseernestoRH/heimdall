package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// DeliverAlerts polls due outbox events and delivers them (at-least-once).
type DeliverAlerts struct {
	incidents   ports.IncidentRepository
	notify      ports.NotificationPort
	clock       ports.Clock
	webhookURL  string
	maxAttempts int
	backoffBase time.Duration
	backoffMax  time.Duration
	timeout     time.Duration
	batchLimit  int
}

// DeliverAlertsOptions configures delivery.
type DeliverAlertsOptions struct {
	WebhookURL  string
	MaxAttempts int
	BackoffBase time.Duration
	BackoffMax  time.Duration
	Timeout     time.Duration
	BatchLimit  int
}

// NewDeliverAlerts constructs the use case. Empty WebhookURL makes Tick a no-op.
func NewDeliverAlerts(incidents ports.IncidentRepository, notify ports.NotificationPort, clock ports.Clock, opts DeliverAlertsOptions) *DeliverAlerts {
	if clock == nil {
		clock = systemClock{}
	}
	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 8
	}
	base := opts.BackoffBase
	if base <= 0 {
		base = time.Second
	}
	max := opts.BackoffMax
	if max <= 0 {
		max = 15 * time.Minute
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	batch := opts.BatchLimit
	if batch <= 0 {
		batch = 50
	}
	return &DeliverAlerts{
		incidents:   incidents,
		notify:      notify,
		clock:       clock,
		webhookURL:  opts.WebhookURL,
		maxAttempts: maxAttempts,
		backoffBase: base,
		backoffMax:  max,
		timeout:     timeout,
		batchLimit:  batch,
	}
}

// Tick delivers one batch of due events. Parent cancellation stops between events.
func (uc *DeliverAlerts) Tick(ctx context.Context) error {
	if uc.webhookURL == "" || uc.notify == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	now := uc.clock.Now().UTC()
	events, err := uc.incidents.ListDueEvents(ctx, now, uc.batchLimit)
	if err != nil {
		return err
	}
	for _, ev := range events {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := uc.deliverOne(ctx, ev, now); err != nil && !errors.Is(err, ports.ErrConflict) {
			// Continue the batch; individual failures are recorded on the event.
			_ = err
		}
		now = uc.clock.Now().UTC()
	}
	return nil
}

func (uc *DeliverAlerts) deliverOne(ctx context.Context, ev incident.Event, now time.Time) error {
	body, err := json.Marshal(ev.Payload)
	if err != nil {
		return err
	}
	err = uc.notify.Deliver(ctx, ports.NotificationRequest{
		URL:     uc.webhookURL,
		EventID: ev.ID,
		Body:    body,
		Timeout: uc.timeout,
	})
	if err == nil {
		return uc.incidents.MarkDelivered(ctx, ev.ID, now)
	}
	attempts := ev.Attempts + 1
	dead := attempts >= uc.maxAttempts
	next := now.Add(incident.NextBackoff(attempts, uc.backoffBase, uc.backoffMax))
	lastErr := truncateErr(err, 512)
	return uc.incidents.MarkAttempt(ctx, ev.ID, attempts, next, lastErr, dead, now)
}

func truncateErr(err error, n int) string {
	s := err.Error()
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// String for logging helpers.
func (uc *DeliverAlerts) String() string {
	return fmt.Sprintf("DeliverAlerts(maxAttempts=%d)", uc.maxAttempts)
}
