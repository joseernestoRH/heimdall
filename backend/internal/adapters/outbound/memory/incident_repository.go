package memory

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// IncidentRepository is an in-memory IncidentRepository with all-or-nothing ApplyTransition.
type IncidentRepository struct {
	mu          sync.Mutex
	incidents   map[string]incident.Incident // id -> incident
	openByMon   map[string]string            // monitorID -> open incident id
	trackers    map[string]incident.Tracker  // monitorID -> checkpoint
	events      map[string]incident.Event
	ownerLookup func(ctx context.Context, monitorID string) (string, error)
}

// NewIncidentRepository constructs an empty store.
func NewIncidentRepository() *IncidentRepository {
	return &IncidentRepository{
		incidents: make(map[string]incident.Incident),
		openByMon: make(map[string]string),
		trackers:  make(map[string]incident.Tracker),
		events:    make(map[string]incident.Event),
	}
}

var _ ports.IncidentRepository = (*IncidentRepository)(nil)

// ApplyTransition validates every precondition before mutating anything.
func (r *IncidentRepository) ApplyTransition(ctx context.Context, t ports.IncidentTransition) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	monitorID := strings.TrimSpace(t.Tracker.MonitorID)
	if monitorID == "" {
		return fmt.Errorf("tracker monitor id must not be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.trackers[monitorID].Version != t.ExpectedTrackerVersion {
		return ports.ErrConflict
	}
	switch t.Action {
	case incident.ActionNone:
	case incident.ActionOpen:
		if _, ok := r.openByMon[t.Incident.MonitorID]; ok {
			return ports.ErrConflict
		}
		if _, ok := r.incidents[t.Incident.ID]; ok {
			return ports.ErrConflict
		}
	case incident.ActionResolve:
		curID, ok := r.openByMon[t.Incident.MonitorID]
		if !ok || curID != t.Incident.ID {
			return ports.ErrConflict
		}
		cur, ok := r.incidents[curID]
		if !ok || cur.State != incident.StateOpen || cur.Version != t.Incident.Version-1 {
			return ports.ErrConflict
		}
	default:
		return fmt.Errorf("unknown incident action %q", t.Action)
	}
	if t.Action != incident.ActionNone && t.Enqueue {
		if _, ok := r.events[t.Event.ID]; ok {
			return ports.ErrConflict
		}
	}

	switch t.Action {
	case incident.ActionOpen:
		r.incidents[t.Incident.ID] = t.Incident
		r.openByMon[t.Incident.MonitorID] = t.Incident.ID
	case incident.ActionResolve:
		r.incidents[t.Incident.ID] = t.Incident
		delete(r.openByMon, t.Incident.MonitorID)
	}
	if t.Action != incident.ActionNone && t.Enqueue {
		r.events[t.Event.ID] = t.Event
	}
	tr := t.Tracker
	tr.MonitorID = monitorID
	tr.Version = t.ExpectedTrackerVersion + 1
	r.trackers[monitorID] = tr
	return nil
}

// GetTracker returns the checkpoint or an empty tracker.
func (r *IncidentRepository) GetTracker(ctx context.Context, monitorID string) (incident.Tracker, error) {
	if err := ctx.Err(); err != nil {
		return incident.Tracker{}, err
	}
	monitorID = strings.TrimSpace(monitorID)
	r.mu.Lock()
	defer r.mu.Unlock()
	if tr, ok := r.trackers[monitorID]; ok {
		return tr, nil
	}
	return incident.NewTracker(monitorID), nil
}

// GetOpenByMonitor returns the open incident for the monitor.
func (r *IncidentRepository) GetOpenByMonitor(ctx context.Context, monitorID string) (incident.Incident, error) {
	if err := ctx.Err(); err != nil {
		return incident.Incident{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	id, ok := r.openByMon[strings.TrimSpace(monitorID)]
	if !ok {
		return incident.Incident{}, ports.ErrNotFound
	}
	inc, ok := r.incidents[id]
	if !ok || inc.State != incident.StateOpen {
		return incident.Incident{}, ports.ErrNotFound
	}
	return inc, nil
}

// ListDueEvents returns pending events ready for delivery.
func (r *IncidentRepository) ListDueEvents(ctx context.Context, asOf time.Time, limit int) ([]incident.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	asOf = asOf.UTC()
	out := make([]incident.Event, 0)
	for _, ev := range r.events {
		if ev.State != incident.DeliveryPending || ev.NextAttempt.After(asOf) {
			continue
		}
		out = append(out, ev)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].NextAttempt.Equal(out[j].NextAttempt) {
			return out[i].ID < out[j].ID
		}
		return out[i].NextAttempt.Before(out[j].NextAttempt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// GetEvent returns one event by ID.
func (r *IncidentRepository) GetEvent(ctx context.Context, eventID string) (incident.Event, error) {
	if err := ctx.Err(); err != nil {
		return incident.Event{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ev, ok := r.events[eventID]
	if !ok {
		return incident.Event{}, ports.ErrNotFound
	}
	return ev, nil
}

// MarkDelivered marks an event delivered if it is still pending at expectedAttempts.
func (r *IncidentRepository) MarkDelivered(ctx context.Context, eventID string, expectedAttempts int, at time.Time) error {
	return r.updateEvent(ctx, eventID, expectedAttempts, func(ev *incident.Event) {
		ev.State = incident.DeliveryDelivered
		ev.UpdatedAt = at.UTC()
		ev.LastError = ""
	})
}

// MarkAttempt records a failed attempt (or dead-letters) if still pending at expectedAttempts.
func (r *IncidentRepository) MarkAttempt(ctx context.Context, eventID string, expectedAttempts int, a ports.DeliveryAttempt) error {
	return r.updateEvent(ctx, eventID, expectedAttempts, func(ev *incident.Event) {
		ev.Attempts = a.Attempts
		ev.LastError = a.LastError
		ev.UpdatedAt = a.At.UTC()
		if a.DeadLetter {
			ev.State = incident.DeliveryDeadLettered
			return
		}
		ev.NextAttempt = a.NextAttempt.UTC()
	})
}

func (r *IncidentRepository) updateEvent(ctx context.Context, eventID string, expectedAttempts int, fn func(*incident.Event)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ev, ok := r.events[eventID]
	if !ok {
		return ports.ErrNotFound
	}
	if ev.State != incident.DeliveryPending || ev.Attempts != expectedAttempts {
		return ports.ErrConflict
	}
	fn(&ev)
	r.events[eventID] = ev
	return nil
}
