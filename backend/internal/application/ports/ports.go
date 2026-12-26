package ports

import (
	"context"
	"errors"
	"fmt"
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
	// ErrQuotaExceeded is returned when an owner hits a configured resource quota.
	ErrQuotaExceeded = errors.New("owner quota exceeded")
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
	// ListMonitorIDs returns one bounded page of monitor IDs (enabled and
	// paused) for background sweeps. Order is store-defined but stable while
	// paging; NextCursor empty means the pass is complete.
	ListMonitorIDs(ctx context.Context, cursor string, limit int) (MonitorIDPage, error)
}

// MonitorQuotaEnforcer creates a monitor under an atomic per-owner quota.
// Adapters that implement this avoid the count-then-create race.
type MonitorQuotaEnforcer interface {
	CreateUnderQuota(ctx context.Context, m monitor.Monitor, maxPerOwner int) error
}

// MonitorIDPage is one page of a monitor ID sweep.
type MonitorIDPage struct {
	IDs        []string
	NextCursor string
}

// MaxMonitorIDPageLimit caps ListMonitorIDs pages.
const MaxMonitorIDPageLimit = 1000

const (
	// DefaultCheckPageLimit is used when ListPage is called with Limit <= 0.
	DefaultCheckPageLimit = 50
	// MaxCheckPageLimit caps a single ListPage page.
	MaxCheckPageLimit = 100
)

// CheckQuery selects one monitor's checks with ScheduledAt in [From, To] (UTC, inclusive).
// Cursor must have been issued for the same monitor, exact From/To and direction.
// ConsistentRead requests a strongly consistent read where the store supports it.
// Ascending returns oldest first (incident checkpoint replay); default is newest first.
type CheckQuery struct {
	From           time.Time
	To             time.Time
	Limit          int
	Cursor         string
	ConsistentRead bool
	Ascending      bool
	LocationID     string // optional; empty returns all locations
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

// IncidentTransition atomically advances the per-monitor evaluation checkpoint
// and, when Action is open/resolve, writes the incident change plus an optional
// outbox event. Action none only advances the checkpoint.
//
// Incident.OwnerID is persisted for owner-scoped reads (IncidentReader).
//
// Tracker is the new checkpoint; ExpectedTrackerVersion is the version read
// before evaluating (0 when no checkpoint exists). Enqueue=false skips the
// outbox put (no webhook URL configured).
type IncidentTransition struct {
	Action                 incident.Action
	Incident               incident.Incident
	Event                  incident.Event
	Enqueue                bool
	Tracker                incident.Tracker
	ExpectedTrackerVersion int
}

// IncidentRepository persists incidents, the evaluation checkpoint and the
// alert outbox.
//
// ApplyTransition succeeds or fails as a whole. ErrConflict is returned only
// for a semantic precondition failure (stale checkpoint version, incident
// already open/resolved, duplicate event ID). Infrastructure failures
// (throttling, transaction contention, validation) are returned as other
// errors and must not be treated as conflicts.
//
// GetTracker returns the checkpoint, or NewTracker (Version 0) when absent.
// GetOpenByMonitor returns the current open incident or ErrNotFound.
// ListDueEvents may read an eventually consistent index: callers must re-read
// each event with GetEvent (strongly consistent) before acting on it.
// MarkDelivered / MarkAttempt are conditional on state=pending and the
// expected attempt count, so a stale caller cannot overwrite newer progress.
type IncidentRepository interface {
	ApplyTransition(ctx context.Context, t IncidentTransition) error
	GetTracker(ctx context.Context, monitorID string) (incident.Tracker, error)
	GetOpenByMonitor(ctx context.Context, monitorID string) (incident.Incident, error)
	ListDueEvents(ctx context.Context, asOf time.Time, limit int) ([]incident.Event, error)
	GetEvent(ctx context.Context, eventID string) (incident.Event, error)
	MarkDelivered(ctx context.Context, eventID string, expectedAttempts int, at time.Time) error
	MarkAttempt(ctx context.Context, eventID string, expectedAttempts int, a DeliveryAttempt) error
}

// IncidentStatusFilter selects incidents for owner-scoped reads.
type IncidentStatusFilter string

const (
	IncidentStatusAll      IncidentStatusFilter = "all"
	IncidentStatusOpen     IncidentStatusFilter = "open"
	IncidentStatusResolved IncidentStatusFilter = "resolved"
)

const (
	// DefaultIncidentPageLimit is used when an incident read has Limit <= 0.
	DefaultIncidentPageLimit = 50
	// MaxIncidentPageLimit caps one incident read page.
	MaxIncidentPageLimit = 100
)

// IncidentListQuery is one owner-scoped incident page request.
type IncidentListQuery struct {
	Status IncidentStatusFilter
	Limit  int
	Cursor string
}

// IncidentPage is one newest-first page (by OpenedAt, ties by ID).
// A page may contain fewer than Limit items while NextCursor is set (for
// example the resolved filter skipped open rows); callers keep following it.
type IncidentPage struct {
	Items      []incident.Incident
	NextCursor string
}

// MonitorIncidentPage is one newest-first window of a monitor's incidents.
// Complete is false when the page stopped at Limit while more overlapping
// incidents may exist (truncated / follow NextCursor). NextCursor is empty
// when Complete is true.
type MonitorIncidentPage struct {
	Items      []incident.Incident
	Complete   bool
	NextCursor string
}

// IncidentOwnerReconcilePage is one bounded Scan page of owner-attribute backfill.
type IncidentOwnerReconcilePage struct {
	Examined              int
	Updated               int
	SkippedUnattributable int
	Conflicts             int
	NextCursor            string
}

// IncidentOwnerReconciler backfills ownerId/openOwnerId on pre-T009 rows.
// Cursor is opaque; loop until NextCursor is empty. Idempotent.
type IncidentOwnerReconciler interface {
	ReconcileMissingOwnerAttributes(ctx context.Context, cursor string, limit int) (IncidentOwnerReconcilePage, error)
}

// IncidentReader is the read side of incidents for operator views. It never
// exposes outbox destinations; events are read separately by deterministic ID.
//
// ListByOwner uses an owner-keyed index (no scans); the cursor is bound to
// the owner and status filter, and a foreign cursor returns ErrInvalidCursor.
// The index may be eventually consistent.
//
// ListByMonitor returns the monitor's incidents overlapping [from, to],
// newest first, at most limit items. Incidents of one monitor never overlap,
// so the read stops at the first incident resolved before from. When the
// page hits the limit with more candidates, Complete is false.
//
// GetIncident is a strongly consistent keyed read; ErrNotFound when absent.
type IncidentReader interface {
	ListByOwner(ctx context.Context, ownerID string, q IncidentListQuery) (IncidentPage, error)
	ListByMonitor(ctx context.Context, monitorID string, from, to time.Time, limit int) (MonitorIncidentPage, error)
	GetIncident(ctx context.Context, monitorID string, openedAt time.Time) (incident.Incident, error)
}

// DeliveryAttempt records one failed delivery.
// LastError must be a sanitized classification (never a raw transport error).
type DeliveryAttempt struct {
	Attempts    int
	NextAttempt time.Time
	LastError   string
	DeadLetter  bool
	At          time.Time
}

// NotificationRequest is one outbound webhook delivery.
type NotificationRequest struct {
	URL     string
	EventID string
	Body    []byte
	Timeout time.Duration
}

// NotificationError is a sanitized delivery failure. Adapters return it
// instead of raw transport errors, which can embed the destination URL and
// any tokens in its path or query.
type NotificationError struct {
	Class      string // e.g. timeout, dns, connect, tls, policy_denied, http_status
	StatusCode int    // set for http_status
}

func (e *NotificationError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("%s %d", e.Class, e.StatusCode)
	}
	return e.Class
}

// NotificationPort delivers alert events (at-least-once).
// A non-nil error means the attempt failed and should be retried/dead-lettered.
type NotificationPort interface {
	Deliver(ctx context.Context, req NotificationRequest) error
}
