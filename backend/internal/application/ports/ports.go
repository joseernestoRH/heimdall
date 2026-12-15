package ports

import (
	"context"
	"errors"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

var (
	// ErrNotFound is returned when a monitor ID is unknown.
	ErrNotFound = errors.New("monitor not found")
	// ErrConflict is returned when a create hits a duplicate ID or an update
	// loses an optimistic concurrency race (stale version).
	ErrConflict = errors.New("monitor conflict")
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
// ListDue returns enabled monitors with NextCheckAt <= asOf, ordered by NextCheckAt.
// ClaimDue advances NextCheckAt when the stored due time still equals expectedDue
// (single-scheduler dispatch claim). Conflict means another claim won.
type MonitorRepository interface {
	Create(ctx context.Context, m monitor.Monitor) error
	GetByID(ctx context.Context, id string) (monitor.Monitor, error)
	Update(ctx context.Context, m monitor.Monitor) error
	Delete(ctx context.Context, id string, expectedVersion int) error
	ListByOwner(ctx context.Context, ownerID string, limit int, cursor string) (MonitorListPage, error)
	ListDue(ctx context.Context, asOf time.Time, limit int) ([]monitor.Monitor, error)
	ClaimDue(ctx context.Context, id string, expectedDue, nextDue time.Time) error
}

// CheckRepository appends idempotent check outcomes.
type CheckRepository interface {
	Put(ctx context.Context, rec check.Record) error
	ListByMonitor(ctx context.Context, monitorID string, limit int) ([]check.Record, error)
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
