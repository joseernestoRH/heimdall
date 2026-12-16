package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// LastErrorDestinationMismatch is stored on events dead-lettered because the
// configured webhook destination changed after they were enqueued.
const LastErrorDestinationMismatch = "destination_mismatch"

// ErrDestinationMismatch reports a pending event bound to another destination.
var ErrDestinationMismatch = errors.New("alert event bound to a different webhook destination")

// DeliverAlerts polls due outbox events and delivers them (at-least-once).
type DeliverAlerts struct {
	incidents   ports.IncidentRepository
	notify      ports.NotificationPort
	clock       ports.Clock
	webhookURL  string
	destination string
	maxAttempts int
	backoffBase time.Duration
	backoffMax  time.Duration
	timeout     time.Duration
	batchLimit  int

	persistTimeout time.Duration
	// dueBatch is the size of the last successful ListDueEvents page.
	// It is capped by batchLimit and is not a full table count.
	dueBatch *atomic.Int64
}

// DeliverAlertsOptions configures delivery.
type DeliverAlertsOptions struct {
	WebhookURL     string
	MaxAttempts    int
	BackoffBase    time.Duration
	BackoffMax     time.Duration
	Timeout        time.Duration
	BatchLimit     int
	PersistTimeout time.Duration // bound for recording a finished attempt; default 5s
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
		destination: incident.DestinationID(opts.WebhookURL),
		maxAttempts: maxAttempts,
		backoffBase: base,
		backoffMax:  max,
		timeout:     timeout,
		batchLimit:  batch,

		persistTimeout: orDefaultDuration(opts.PersistTimeout, 5*time.Second),
		dueBatch:       &atomic.Int64{},
	}
}

// DueBatchSize is the number of due events returned by the last successful poll.
// The value is capped by the delivery batch limit.
func (uc *DeliverAlerts) DueBatchSize() int64 {
	if uc == nil || uc.dueBatch == nil {
		return 0
	}
	return uc.dueBatch.Load()
}

func (uc *DeliverAlerts) storeDueBatch(n int64) {
	if uc != nil && uc.dueBatch != nil {
		uc.dueBatch.Store(n)
	}
}

// Tick delivers one batch of due events. Every event in the batch is attempted
// even when an earlier one fails; failures to read or record delivery state
// are joined into the returned error (event IDs and repository errors only,
// never the webhook URL). Parent cancellation stops the batch.
func (uc *DeliverAlerts) Tick(ctx context.Context) error {
	if uc.webhookURL == "" || uc.notify == nil {
		uc.storeDueBatch(0)
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	events, err := uc.incidents.ListDueEvents(ctx, uc.clock.Now().UTC(), uc.batchLimit)
	if err != nil {
		return fmt.Errorf("list due alert events: %w", err)
	}
	uc.storeDueBatch(int64(len(events)))
	var errs []error
	for _, candidate := range events {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}
		if err := uc.deliverOne(ctx, candidate.ID); err != nil {
			if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
				errs = append(errs, err)
				break
			}
			errs = append(errs, fmt.Errorf("alert event %s: %w", candidate.ID, err))
		}
	}
	return errors.Join(errs...)
}

// deliverOne acts on the strongly consistent copy of the event, never on the
// (possibly stale) due-index copy, and records the outcome conditionally on
// the attempt count it read.
func (uc *DeliverAlerts) deliverOne(ctx context.Context, eventID string) error {
	ev, err := uc.incidents.GetEvent(ctx, eventID)
	if errors.Is(err, ports.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read event: %w", err)
	}
	if ev.State != incident.DeliveryPending || ev.NextAttempt.After(uc.clock.Now().UTC()) {
		return nil
	}
	if ev.Destination != uc.destination {
		return uc.rejectDestination(ctx, ev)
	}
	body, err := json.Marshal(ev.Payload)
	if err != nil {
		return fmt.Errorf("marshal payload: %w", err)
	}
	sendErr := uc.notify.Deliver(ctx, ports.NotificationRequest{
		URL:     uc.webhookURL,
		EventID: ev.ID,
		Body:    body,
		Timeout: uc.timeout,
	})
	if err := ctx.Err(); err != nil {
		// Shutdown interrupted the attempt; it is not counted against the event.
		return err
	}
	done := uc.clock.Now().UTC()

	// The attempt finished; record it even if shutdown begins now.
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), uc.persistTimeout)
	defer cancel()
	if sendErr == nil {
		err = uc.incidents.MarkDelivered(persistCtx, ev.ID, ev.Attempts, done)
	} else {
		attempts := ev.Attempts + 1
		err = uc.incidents.MarkAttempt(persistCtx, ev.ID, ev.Attempts, ports.DeliveryAttempt{
			Attempts:    attempts,
			NextAttempt: done.Add(incident.NextBackoff(attempts, uc.backoffBase, uc.backoffMax)),
			LastError:   sanitizedDeliveryError(sendErr),
			DeadLetter:  attempts >= uc.maxAttempts,
			At:          done,
		})
	}
	if errors.Is(err, ports.ErrConflict) {
		// Another poller recorded newer progress for this event.
		return nil
	}
	if err != nil {
		return fmt.Errorf("record delivery result: %w", err)
	}
	return nil
}

// rejectDestination dead-letters an event enqueued for a different webhook
// destination (configuration changed while it was pending). Nothing is sent
// and no attempt is counted; the error is returned so the poller logs it.
func (uc *DeliverAlerts) rejectDestination(ctx context.Context, ev incident.Event) error {
	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), uc.persistTimeout)
	defer cancel()
	now := uc.clock.Now().UTC()
	err := uc.incidents.MarkAttempt(persistCtx, ev.ID, ev.Attempts, ports.DeliveryAttempt{
		Attempts:   ev.Attempts,
		LastError:  LastErrorDestinationMismatch,
		DeadLetter: true,
		At:         now,
	})
	if errors.Is(err, ports.ErrConflict) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("record destination mismatch: %w", err)
	}
	return fmt.Errorf("%w: event destination %q, configured %q", ErrDestinationMismatch, ev.Destination, uc.destination)
}

// sanitizedDeliveryError keeps only the adapter's classification. Anything
// else is replaced, because raw transport errors can embed the webhook URL.
func sanitizedDeliveryError(err error) string {
	var ne *ports.NotificationError
	if errors.As(err, &ne) && ne.Class != "" {
		return ne.Error()
	}
	return "delivery_failed"
}

// String for logging helpers.
func (uc *DeliverAlerts) String() string {
	return fmt.Sprintf("DeliverAlerts(maxAttempts=%d)", uc.maxAttempts)
}
