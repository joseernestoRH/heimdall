package ports

import (
	"context"
	"errors"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

var (
	// ErrNotFound is returned when a monitor ID is unknown.
	ErrNotFound = errors.New("monitor not found")
	// ErrConflict is returned when a create hits a duplicate ID or an update
	// loses an optimistic concurrency race (stale version).
	ErrConflict = errors.New("monitor conflict")
	// ErrInvalidCursor is returned when an opaque page cursor cannot be decoded
	// or does not belong to the requested query.
	ErrInvalidCursor = errors.New("invalid cursor")
)

const (
	// DefaultMonitorListLimit is used when ListByOwner is called with limit <= 0.
	DefaultMonitorListLimit = 50
	// MaxMonitorListLimit caps a single ListByOwner page.
	MaxMonitorListLimit = 100
)

// MonitorListPage is one owner-scoped page of monitors.
type MonitorListPage struct {
	Items      []monitor.Monitor
	NextCursor string
}

// MonitorRepository persists monitor definitions.
// Create succeeding means the write was accepted. Callers must not require a
// subsequent GetByID to observe that write; adapters may be eventually consistent.
//
// Update treats m.Version as the expected current version. On success the stored
// version becomes m.Version+1. A stale expected version returns ErrConflict.
//
// Delete removes a monitor when expectedVersion matches the stored version.
// Missing IDs return ErrNotFound; a stale expectedVersion returns ErrConflict.
//
// ScheduleReconcilePage is one batch of pre-T006 schedule backfill work.
// NextCursor empty means reconciliation is complete for this pass.
type ScheduleReconcilePage struct {
	Updated    int
	Examined   int
	Conflicts  int // expected conditional races; not failures
	NextCursor string
}

// ListDue returns enabled monitors with NextCheckAt <= asOf, ordered by NextCheckAt.
// ClaimDue advances NextCheckAt when enabled, expectedDue, and expectedVersion still
// match the stored item, and returns the authoritative pre-claim configuration
// (ALL_OLD). Claims must not increment configuration Version. Conflict means the
// monitor changed after ListDue (version/due/enabled) or another claim won.
// ReconcileMissingSchedules backfills enabled monitors lacking nextCheckAt in
// resumable pages (caller loops until NextCursor is empty).
type MonitorRepository interface {
	Create(ctx context.Context, m monitor.Monitor) error
	GetByID(ctx context.Context, id string) (monitor.Monitor, error)
	Update(ctx context.Context, m monitor.Monitor) error
	Delete(ctx context.Context, id string, expectedVersion int) error
	ListByOwner(ctx context.Context, ownerID string, limit int, cursor string) (MonitorListPage, error)
	ListDue(ctx context.Context, asOf time.Time, limit int) ([]monitor.Monitor, error)
	ClaimDue(ctx context.Context, id string, expectedDue, nextDue time.Time, expectedVersion int) (monitor.Monitor, error)
	ReconcileMissingSchedules(ctx context.Context, now time.Time, cursor string, limit int) (ScheduleReconcilePage, error)
}

const (
	// DefaultCheckPageLimit is used when ListPage is called with Limit <= 0.
	DefaultCheckPageLimit = 50
	// MaxCheckPageLimit caps a single ListPage page.
	MaxCheckPageLimit = 100
)

// CheckQuery selects one monitor's checks with ScheduledAt in [From, To] (UTC, inclusive).
// Cursor must have been issued for the same monitor and exact From/To.
// ConsistentRead requests a strongly consistent read where the store supports it.
type CheckQuery struct {
	From           time.Time
	To             time.Time
	Limit          int
	Cursor         string
	ConsistentRead bool
}

// CheckPage is one newest-first page of check history.
// NextCursor is empty when no further page exists. A page may be empty while
// NextCursor is set (e.g. only logically expired items were read); callers
// must keep following the cursor. Scanned counts stored items read to build
// the page (including skipped expired ones) for read-work budgeting.
type CheckPage struct {
	Items      []check.Record
	NextCursor string
	Scanned    int
}

// CheckRepository appends idempotent check outcomes.
// Put is idempotent on Record.ID (stable per monitor+scheduledAt).
// ListByMonitor returns non-expired records ordered by ScheduledAt descending
// (not CheckedAt). Deleted monitors' history is retained until TTL/eviction.
// ListPage is a monitor-partition range query (no table scans) ordered by
// ScheduledAt descending, ties by check ID descending; logically expired rows
// are excluded. A cursor outside the query range returns ErrInvalidCursor.
type CheckRepository interface {
	Put(ctx context.Context, rec check.Record) error
	ListByMonitor(ctx context.Context, monitorID string, limit int) ([]check.Record, error)
	ListPage(ctx context.Context, monitorID string, q CheckQuery) (CheckPage, error)
}

// Clock provides the current time for deterministic tests.
type Clock interface {
	Now() time.Time
}

// IDGenerator produces stable unique identifiers.
type IDGenerator interface {
	NewID() (string, error)
}

// ProbeRequest is the input for a single outbound HTTP(S) check.
type ProbeRequest struct {
	URL     string
	Timeout time.Duration
}

// ProbeClient performs a bounded, SSRF-aware HTTP(S) probe.
// Transport/policy/HTTP class outcomes are returned in check.Result; a non-nil
// error is reserved for unexpected programmer/config failures.
type ProbeClient interface {
	Check(ctx context.Context, req ProbeRequest) (check.Result, error)
}

// IncidentTransition is one atomic open/resolve plus optional outbox event.
// When Enqueue is false the incident write stands alone (no webhook URL configured).
type IncidentTransition struct {
	Action   incident.Action
	Incident incident.Incident
	Event    incident.Event
	Enqueue  bool
}

// IncidentRepository persists incidents and alert outbox events.
// ApplyTransition uses a transaction/conditional write so the incident change
// and optional outbox put succeed or fail together. A conflicting concurrent
// transition returns ErrConflict. Duplicate event IDs return ErrConflict
// (no second enqueue).
//
// GetOpenByMonitor returns the current open incident or ErrNotFound.
// ListDueEvents returns pending events with NextAttempt <= asOf (bounded).
// MarkDelivered / MarkAttempt update delivery state; MarkAttempt schedules
// the next attempt or moves the event to dead_lettered when attempts are exhausted.
type IncidentRepository interface {
	ApplyTransition(ctx context.Context, t IncidentTransition) error
	GetOpenByMonitor(ctx context.Context, monitorID string) (incident.Incident, error)
	ListDueEvents(ctx context.Context, asOf time.Time, limit int) ([]incident.Event, error)
	MarkDelivered(ctx context.Context, eventID string, at time.Time) error
	MarkAttempt(ctx context.Context, eventID string, attempts int, nextAttempt time.Time, lastError string, deadLetter bool, at time.Time) error
	GetEvent(ctx context.Context, eventID string) (incident.Event, error)
}

// NotificationRequest is one outbound webhook delivery.
type NotificationRequest struct {
	URL     string
	EventID string
	Body    []byte
	Timeout time.Duration
}

// NotificationPort delivers alert events (at-least-once).
// A non-nil error means the attempt failed and should be retried/dead-lettered.
type NotificationPort interface {
	Deliver(ctx context.Context, req NotificationRequest) error
}
