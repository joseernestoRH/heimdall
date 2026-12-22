// Package incident models outage state and durable alert outbox events.
package incident

import (
	"fmt"
	"strings"
	"time"
)

const timeLayout = "2006-01-02T15:04:05.000000000Z"

// State is the lifecycle of one incident.
type State string

const (
	StateOpen     State = "open"
	StateResolved State = "resolved"
)

// EventType is the transition that produced an alert outbox row.
type EventType string

const (
	EventOpened   EventType = "opened"
	EventResolved EventType = "resolved"
)

// DeliveryState is the outbox delivery lifecycle.
type DeliveryState string

const (
	DeliveryPending      DeliveryState = "pending"
	DeliveryDelivered    DeliveryState = "delivered"
	DeliveryDeadLettered DeliveryState = "dead_lettered"
)

// Incident is one open or resolved outage for a monitor.
// OwnerID is copied from the monitor when the incident opens so owner-scoped
// reads do not depend on the monitor still existing. Incidents persisted
// before T009 have no owner and are not visible to owner-scoped reads.
type Incident struct {
	ID         string
	OwnerID    string
	MonitorID  string
	LocationID string
	OpenedAt   time.Time
	ResolvedAt *time.Time
	State      State
	Version    int
}

// Event is one durable notification for an incident transition.
// Event.ID is deterministic so duplicate transition attempts cannot enqueue twice.
type Event struct {
	ID          string
	MonitorID   string
	IncidentID  string
	Type        EventType
	State       DeliveryState
	Attempts    int
	NextAttempt time.Time
	Payload     Payload
	LastError   string
	// Destination is the DestinationID of the webhook configured at enqueue
	// time. Delivery is refused if the current destination differs.
	Destination string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Payload is the webhook body (stable IDs for consumer dedupe).
type Payload struct {
	EventID    string    `json:"eventId"`
	MonitorID  string    `json:"monitorId"`
	IncidentID string    `json:"incidentId"`
	Type       EventType `json:"type"`
	OccurredAt time.Time `json:"occurredAt"`
}

const locationScopeSep = "\x1e"

// LocationScope is the incident tracker/open-pointer key. Public/legacy keeps
// the monitor ID so existing rows remain addressable.
func LocationScope(monitorID, locationID string) string {
	monitorID = strings.TrimSpace(monitorID)
	locationID = strings.TrimSpace(locationID)
	if locationID == "" || locationID == "public" {
		return monitorID
	}
	return monitorID + locationScopeSep + locationID
}

// SplitLocationScope reverses LocationScope.
func SplitLocationScope(scope string) (monitorID, locationID string) {
	scope = strings.TrimSpace(scope)
	if i := strings.Index(scope, locationScopeSep); i >= 0 {
		return scope[:i], scope[i+len(locationScopeSep):]
	}
	return scope, "public"
}

// StableIncidentID ties an open incident to monitor + open instant.
func StableIncidentID(monitorID string, openedAt time.Time) string {
	return StableIncidentIDAt(monitorID, "public", openedAt)
}

// StableIncidentIDAt includes location for non-public observations.
func StableIncidentIDAt(monitorID, locationID string, openedAt time.Time) string {
	monitorID = strings.TrimSpace(monitorID)
	locationID = strings.TrimSpace(locationID)
	ts := openedAt.UTC().Format(timeLayout)
	if locationID == "" || locationID == "public" {
		return monitorID + ":" + ts
	}
	return monitorID + ":" + locationID + ":" + ts
}

// StableEventID is unique per incident transition (opened or resolved).
func StableEventID(incidentID string, typ EventType) string {
	return incidentID + "#" + string(typ)
}

// SortKey is the incidents table SK: openedAt#incidentId.
func SortKey(openedAt time.Time, incidentID string) string {
	return openedAt.UTC().Format(timeLayout) + "#" + incidentID
}

// ParseIncidentID splits a StableIncidentID into monitor ID and open instant.
func ParseIncidentID(id string) (monitorID string, openedAt time.Time, err error) {
	// The timestamp itself contains ':' characters; it has a fixed width.
	const tsLen = len(timeLayout)
	if len(id) <= tsLen+1 {
		return "", time.Time{}, fmt.Errorf("invalid incident id")
	}
	i := len(id) - tsLen - 1
	if id[i] != ':' {
		return "", time.Time{}, fmt.Errorf("invalid incident id")
	}
	prefix := strings.TrimSpace(id[:i])
	if prefix == "" {
		return "", time.Time{}, fmt.Errorf("invalid incident id")
	}
	openedAt, err = time.Parse(timeLayout, id[i+1:])
	if err != nil {
		return "", time.Time{}, fmt.Errorf("invalid incident id")
	}
	// Public/legacy IDs keep the full monitor prefix, which itself may contain ':'.
	if StableIncidentID(prefix, openedAt) == id {
		return prefix, openedAt.UTC(), nil
	}
	if j := strings.LastIndex(prefix, ":agent:"); j > 0 {
		monitorID = prefix[:j]
		loc := prefix[j+1:]
		if monitorID != "" && StableIncidentIDAt(monitorID, loc, openedAt) == id {
			return monitorID, openedAt.UTC(), nil
		}
	}
	return "", time.Time{}, fmt.Errorf("invalid incident id")
}

// NewOpen builds a validated open incident.
func NewOpen(monitorID string, openedAt time.Time) (Incident, error) {
	monitorID = strings.TrimSpace(monitorID)
	if monitorID == "" {
		return Incident{}, fmt.Errorf("monitor id must not be empty")
	}
	if openedAt.IsZero() {
		return Incident{}, fmt.Errorf("openedAt must be set")
	}
	openedAt = openedAt.UTC()
	return NewOpenAt(monitorID, "public", openedAt)
}

// NewOpenAt builds an open incident for one location scope.
func NewOpenAt(monitorID, locationID string, openedAt time.Time) (Incident, error) {
	monitorID = strings.TrimSpace(monitorID)
	locationID = strings.TrimSpace(locationID)
	if locationID == "" {
		locationID = "public"
	}
	if monitorID == "" {
		return Incident{}, fmt.Errorf("monitor id must not be empty")
	}
	if openedAt.IsZero() {
		return Incident{}, fmt.Errorf("openedAt must be set")
	}
	openedAt = openedAt.UTC()
	return Incident{
		ID:         StableIncidentIDAt(monitorID, locationID, openedAt),
		MonitorID:  monitorID,
		LocationID: locationID,
		OpenedAt:   openedAt,
		State:      StateOpen,
		Version:    1,
	}, nil
}

// Resolve marks the incident resolved; expectedVersion must match.
func (inc Incident) Resolve(at time.Time, expectedVersion int) (Incident, error) {
	if inc.State != StateOpen {
		return Incident{}, fmt.Errorf("incident is not open")
	}
	if expectedVersion != inc.Version {
		return Incident{}, fmt.Errorf("incident version mismatch")
	}
	if at.IsZero() {
		return Incident{}, fmt.Errorf("resolvedAt must be set")
	}
	at = at.UTC()
	out := inc
	out.State = StateResolved
	out.ResolvedAt = &at
	out.Version = inc.Version + 1
	return out, nil
}

// NewEvent builds a pending outbox event for a transition.
func NewEvent(inc Incident, typ EventType, at time.Time) (Event, error) {
	if typ != EventOpened && typ != EventResolved {
		return Event{}, fmt.Errorf("invalid event type")
	}
	if at.IsZero() {
		return Event{}, fmt.Errorf("occurredAt must be set")
	}
	at = at.UTC()
	id := StableEventID(inc.ID, typ)
	return Event{
		ID:          id,
		MonitorID:   inc.MonitorID,
		IncidentID:  inc.ID,
		Type:        typ,
		State:       DeliveryPending,
		Attempts:    0,
		NextAttempt: at,
		Payload: Payload{
			EventID:    id,
			MonitorID:  inc.MonitorID,
			IncidentID: inc.ID,
			Type:       typ,
			OccurredAt: at,
		},
		CreatedAt: at,
		UpdatedAt: at,
	}, nil
}
