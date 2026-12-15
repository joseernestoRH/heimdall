package memory

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// IncidentRepository is an in-memory IncidentRepository with transactional ApplyTransition.
type IncidentRepository struct {
	mu        sync.Mutex
	incidents map[string]incident.Incident // id -> incident
	openByMon map[string]string            // monitorID -> open incident id
	events    map[string]incident.Event
}

// NewIncidentRepository constructs an empty store.
func NewIncidentRepository() *IncidentRepository {
	return &IncidentRepository{
		incidents: make(map[string]incident.Incident),
		openByMon: make(map[string]string),
		events:    make(map[string]incident.Event),
	}
}

var _ ports.IncidentRepository = (*IncidentRepository)(nil)

// ApplyTransition atomically opens/resolves an incident and optionally enqueues an event.
func (r *IncidentRepository) ApplyTransition(ctx context.Context, t ports.IncidentTransition) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	switch t.Action {
	case incident.ActionOpen:
		if _, ok := r.openByMon[t.Incident.MonitorID]; ok {
			return ports.ErrConflict
		}
		if _, ok := r.incidents[t.Incident.ID]; ok {
			return ports.ErrConflict
		}
		if t.Enqueue {
			if _, ok := r.events[t.Event.ID]; ok {
				return ports.ErrConflict
			}
			r.events[t.Event.ID] = t.Event
		}
		r.incidents[t.Incident.ID] = t.Incident
		r.openByMon[t.Incident.MonitorID] = t.Incident.ID
		return nil

	case incident.ActionResolve:
		curID, ok := r.openByMon[t.Incident.MonitorID]
		if !ok || curID != t.Incident.ID {
			return ports.ErrConflict
		}
		cur, ok := r.incidents[curID]
		if !ok || cur.State != incident.StateOpen || cur.Version != t.Incident.Version-1 {
			return ports.ErrConflict
		}
		if t.Enqueue {
			if _, ok := r.events[t.Event.ID]; ok {
				return ports.ErrConflict
			}
			r.events[t.Event.ID] = t.Event
		}
		r.incidents[t.Incident.ID] = t.Incident
		delete(r.openByMon, t.Incident.MonitorID)
		return nil

	default:
		return nil
	}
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
		if ev.State != incident.DeliveryPending {
			continue
		}
		if ev.NextAttempt.After(asOf) {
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

// MarkDelivered marks an event delivered.
func (r *IncidentRepository) MarkDelivered(ctx context.Context, eventID string, at time.Time) error {
	return r.updateEvent(ctx, eventID, func(ev *incident.Event) error {
		if ev.State != incident.DeliveryPending {
			return ports.ErrConflict
		}
		ev.State = incident.DeliveryDelivered
		ev.UpdatedAt = at.UTC()
		ev.LastError = ""
		return nil
	})
}

// MarkAttempt records a failed delivery attempt or dead-letters the event.
func (r *IncidentRepository) MarkAttempt(ctx context.Context, eventID string, attempts int, nextAttempt time.Time, lastError string, deadLetter bool, at time.Time) error {
	return r.updateEvent(ctx, eventID, func(ev *incident.Event) error {
		if ev.State != incident.DeliveryPending {
			return ports.ErrConflict
		}
		ev.Attempts = attempts
		ev.LastError = lastError
		ev.UpdatedAt = at.UTC()
		if deadLetter {
			ev.State = incident.DeliveryDeadLettered
			return nil
		}
		ev.NextAttempt = nextAttempt.UTC()
		return nil
	})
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

func (r *IncidentRepository) updateEvent(ctx context.Context, eventID string, fn func(*incident.Event) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ev, ok := r.events[eventID]
	if !ok {
		return ports.ErrNotFound
	}
	if err := fn(&ev); err != nil {
		return err
	}
	r.events[eventID] = ev
	return nil
}
