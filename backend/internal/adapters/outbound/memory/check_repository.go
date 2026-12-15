package memory

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

// CheckRepository is an in-memory check history store.
type CheckRepository struct {
	mu    sync.RWMutex
	items map[string]check.Record // key = record.ID
}

var _ ports.CheckRepository = (*CheckRepository)(nil)

// NewCheckRepository constructs an empty in-memory check store.
func NewCheckRepository() *CheckRepository {
	return &CheckRepository{items: make(map[string]check.Record)}
}

// Put inserts a check when the ID is unused (idempotent conflict → success).
func (r *CheckRepository) Put(ctx context.Context, rec check.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[rec.ID]; exists {
		return nil // idempotent replay
	}
	r.items[rec.ID] = rec
	return nil
}

// ListByMonitor returns recent checks for a monitor (newest first).
func (r *CheckRepository) ListByMonitor(ctx context.Context, monitorID string, limit int) ([]check.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	monitorID = strings.TrimSpace(monitorID)
	if limit <= 0 {
		limit = 50
	}
	now := time.Now().UTC()

	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]check.Record, 0)
	for _, rec := range r.items {
		if rec.MonitorID != monitorID {
			continue
		}
		if !rec.ExpiresAt.IsZero() && !rec.ExpiresAt.After(now) {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CheckedAt.Equal(out[j].CheckedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CheckedAt.After(out[j].CheckedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
