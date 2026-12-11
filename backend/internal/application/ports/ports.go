package ports

import (
	"context"
	"errors"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

var (
	// ErrNotFound is returned when a monitor ID is unknown.
	ErrNotFound = errors.New("monitor not found")
	// ErrConflict is returned when a monitor ID already exists.
	ErrConflict = errors.New("monitor already exists")
)

// MonitorRepository persists monitor definitions.
// Create succeeding means the write was accepted. Callers must not require a
// subsequent GetByID to observe that write; adapters may be eventually consistent.
type MonitorRepository interface {
	Create(ctx context.Context, m monitor.Monitor) error
	GetByID(ctx context.Context, id string) (monitor.Monitor, error)
}

// Clock provides the current time for deterministic tests.
type Clock interface {
	Now() time.Time
}

// IDGenerator produces stable unique identifiers.
type IDGenerator interface {
	NewID() (string, error)
}
