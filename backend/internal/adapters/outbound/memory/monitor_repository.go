package memory

import (
	"context"
	"sync"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// MonitorRepository is an in-memory MonitorRepository for local bootstrap.
type MonitorRepository struct {
	mu    sync.RWMutex
	items map[string]monitor.Monitor
}

// NewMonitorRepository constructs an empty in-memory store.
func NewMonitorRepository() *MonitorRepository {
	return &MonitorRepository{items: make(map[string]monitor.Monitor)}
}

// Create stores a monitor if the ID is unused.
func (r *MonitorRepository) Create(ctx context.Context, m monitor.Monitor) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.items[m.ID]; exists {
		return ports.ErrConflict
	}
	r.items[m.ID] = m
	return nil
}

// GetByID returns a stored monitor or ports.ErrNotFound.
func (r *MonitorRepository) GetByID(ctx context.Context, id string) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	m, ok := r.items[id]
	if !ok {
		return monitor.Monitor{}, ports.ErrNotFound
	}
	return m, nil
}
