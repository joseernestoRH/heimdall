package memory

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// MonitorRepository is an in-memory MonitorRepository for local bootstrap.
type MonitorRepository struct {
	mu         sync.RWMutex
	items      map[string]monitor.Monitor
	quotaMu    sync.Mutex
	ownerLocks map[string]*sync.Mutex
}

var (
	_ ports.MonitorRepository    = (*MonitorRepository)(nil)
	_ ports.MonitorQuotaEnforcer = (*MonitorRepository)(nil)
)

type listCursor struct {
	CreatedAt string `json:"createdAt"`
	ID        string `json:"id"`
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

// CreateUnderQuota inserts m when the owner has fewer than maxPerOwner monitors.
// A per-owner mutex covers the count and insert so concurrent creates for the
// same owner cannot overrun the cap. The repository mutex still guards the map.
func (r *MonitorRepository) CreateUnderQuota(ctx context.Context, m monitor.Monitor, maxPerOwner int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if maxPerOwner <= 0 {
		return r.Create(ctx, m)
	}
	owner := strings.TrimSpace(m.OwnerID)
	if owner == "" {
		return fmt.Errorf("ownerID must not be empty")
	}
	ownerLock := r.lockOwner(owner)
	ownerLock.Lock()
	defer ownerLock.Unlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.items[m.ID]; exists {
		return ports.ErrConflict
	}
	n := 0
	for _, existing := range r.items {
		if existing.OwnerID == owner {
			n++
			if n >= maxPerOwner {
				return ports.ErrQuotaExceeded
			}
		}
	}
	stored := m
	stored.OwnerID = owner
	r.items[m.ID] = stored
	return nil
}

// lockOwner returns the mutex that serializes quota checks for one owner.
// Callers must not acquire the repository mutex before this lock.
func (r *MonitorRepository) lockOwner(ownerID string) *sync.Mutex {
	r.quotaMu.Lock()
	defer r.quotaMu.Unlock()
	if r.ownerLocks == nil {
		r.ownerLocks = make(map[string]*sync.Mutex)
	}
	lk, ok := r.ownerLocks[ownerID]
	if !ok {
		lk = &sync.Mutex{}
		r.ownerLocks[ownerID] = lk
	}
	return lk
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

// Update replaces a monitor when m.Version matches the stored version.
// Scheduling state (NextCheckAt) is preserved when the monitor stays enabled so
// stale CRUD reads cannot rewind an advanced claim. Disable clears schedule;
// enable-from-disabled applies m.NextCheckAt (typically now).
func (r *MonitorRepository) Update(ctx context.Context, m monitor.Monitor) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	current, ok := r.items[m.ID]
	if !ok {
		return ports.ErrNotFound
	}
	if current.Version != m.Version || current.ExecutionMode() != m.ExecutionMode() {
		return ports.ErrConflict
	}
	if current.OwnerID != m.OwnerID || !current.CreatedAt.Equal(m.CreatedAt.UTC()) {
		return ports.ErrConflict
	}

	updated := m
	updated.CreatedAt = current.CreatedAt
	updated.OwnerID = current.OwnerID
	updated.Version = m.Version + 1
	switch {
	case !m.Enabled:
		updated.NextCheckAt = time.Time{}
	case current.Enabled && !current.NextCheckAt.IsZero():
		updated.NextCheckAt = current.NextCheckAt
	default:
		updated.NextCheckAt = m.NextCheckAt.UTC()
	}
	r.items[m.ID] = updated
	return nil
}

// Delete removes a monitor when expectedVersion matches the stored version.
func (r *MonitorRepository) Delete(ctx context.Context, id string, expectedVersion int) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	current, ok := r.items[id]
	if !ok {
		return ports.ErrNotFound
	}
	if current.Version != expectedVersion {
		return ports.ErrConflict
	}
	delete(r.items, id)
	return nil
}

// ListByOwner returns a deterministic, owner-scoped page ordered by createdAt then ID.
func (r *MonitorRepository) ListByOwner(ctx context.Context, ownerID string, limit int, cursor string) (ports.MonitorListPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.MonitorListPage{}, err
	}

	ownerID = strings.TrimSpace(ownerID)
	if ownerID == "" {
		return ports.MonitorListPage{}, fmt.Errorf("ownerID must not be empty")
	}

	limit = normalizeLimit(limit)

	var start listCursor
	if cursor != "" {
		decoded, err := decodeCursor(cursor)
		if err != nil {
			return ports.MonitorListPage{}, err
		}
		start = decoded
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	owned := make([]monitor.Monitor, 0)
	for _, m := range r.items {
		if m.OwnerID != ownerID {
			continue
		}
		if cursor != "" && !afterCursor(m, start) {
			continue
		}
		owned = append(owned, m)
	}

	sort.Slice(owned, func(i, j int) bool {
		if owned[i].CreatedAt.Equal(owned[j].CreatedAt) {
			return owned[i].ID < owned[j].ID
		}
		return owned[i].CreatedAt.Before(owned[j].CreatedAt)
	})

	page := ports.MonitorListPage{Items: make([]monitor.Monitor, 0, limit)}
	for _, m := range owned {
		if len(page.Items) >= limit {
			last := page.Items[len(page.Items)-1]
			page.NextCursor = encodeCursor(listCursor{
				CreatedAt: last.CreatedAt.UTC().Format(timeLayout),
				ID:        last.ID,
			})
			break
		}
		page.Items = append(page.Items, m)
	}

	return page, nil
}

// ListDue returns enabled monitors whose NextCheckAt is at or before asOf.
func (r *MonitorRepository) ListDue(ctx context.Context, asOf time.Time, limit int) ([]monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = ports.DefaultMonitorListLimit
	}
	asOf = asOf.UTC()

	r.mu.RLock()
	defer r.mu.RUnlock()

	due := make([]monitor.Monitor, 0)
	for _, m := range r.items {
		if !m.Enabled || m.NextCheckAt.IsZero() {
			continue
		}
		if m.NextCheckAt.After(asOf) {
			continue
		}
		due = append(due, m)
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].NextCheckAt.Equal(due[j].NextCheckAt) {
			return due[i].ID < due[j].ID
		}
		return due[i].NextCheckAt.Before(due[j].NextCheckAt)
	})
	if len(due) > limit {
		due = due[:limit]
	}
	return due, nil
}

// ClaimDue advances NextCheckAt when enabled, expectedDue, and expectedVersion match.
// Configuration Version is not incremented. Returns the pre-claim monitor.
func (r *MonitorRepository) ClaimDue(ctx context.Context, id string, expectedDue, nextDue time.Time, expectedVersion int) (monitor.Monitor, error) {
	if err := ctx.Err(); err != nil {
		return monitor.Monitor{}, err
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return monitor.Monitor{}, ports.ErrNotFound
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	current, ok := r.items[id]
	if !ok {
		return monitor.Monitor{}, ports.ErrNotFound
	}
	if !current.Enabled || current.Version != expectedVersion {
		return monitor.Monitor{}, ports.ErrConflict
	}
	if current.NextCheckAt.IsZero() || !current.NextCheckAt.Equal(expectedDue.UTC()) {
		return monitor.Monitor{}, ports.ErrConflict
	}
	claimed := current
	current.NextCheckAt = nextDue.UTC()
	current.UpdatedAt = time.Now().UTC()
	// Version intentionally unchanged — claims are not configuration updates.
	r.items[id] = current
	return claimed, nil
}

// ReconcileMissingSchedules backfills one page of enabled monitors lacking nextCheckAt.
// Cursor is the last processed monitor ID (lexicographic); empty starts from the beginning.
func (r *MonitorRepository) ReconcileMissingSchedules(ctx context.Context, now time.Time, cursor string, limit int) (ports.ScheduleReconcilePage, error) {
	if err := ctx.Err(); err != nil {
		return ports.ScheduleReconcilePage{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	now = now.UTC()

	r.mu.Lock()
	defer r.mu.Unlock()

	ids := make([]string, 0, len(r.items))
	for id := range r.items {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	page := ports.ScheduleReconcilePage{}
	started := cursor == ""
	var lastID string
	for _, id := range ids {
		if !started {
			if id == cursor {
				started = true
			}
			continue
		}
		if page.Examined >= limit {
			page.NextCursor = lastID
			return page, nil
		}
		page.Examined++
		lastID = id
		m := r.items[id]
		if !m.Enabled || !m.NextCheckAt.IsZero() {
			continue
		}
		m.NextCheckAt = now
		r.items[id] = m
		page.Updated++
	}
	return page, nil
}

// ListMonitorIDs pages monitor IDs in lexicographic order. Cursor is the last
// returned ID (exclusive).
func (r *MonitorRepository) ListMonitorIDs(ctx context.Context, cursor string, limit int) (ports.MonitorIDPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.MonitorIDPage{}, err
	}
	if limit <= 0 || limit > ports.MaxMonitorIDPageLimit {
		limit = min(max(limit, 50), ports.MaxMonitorIDPageLimit)
	}
	r.mu.Lock()
	ids := make([]string, 0, len(r.items))
	for id := range r.items {
		if id > cursor {
			ids = append(ids, id)
		}
	}
	r.mu.Unlock()
	sort.Strings(ids)
	page := ports.MonitorIDPage{IDs: ids}
	if len(ids) > limit {
		page.IDs = ids[:limit]
		page.NextCursor = ids[limit-1]
	}
	return page, nil
}

const timeLayout = "2006-01-02T15:04:05.000000000Z"

func normalizeLimit(limit int) int {
	if limit <= 0 {
		return ports.DefaultMonitorListLimit
	}
	if limit > ports.MaxMonitorListLimit {
		return ports.MaxMonitorListLimit
	}
	return limit
}

func afterCursor(m monitor.Monitor, c listCursor) bool {
	created := m.CreatedAt.UTC().Format(timeLayout)
	if created > c.CreatedAt {
		return true
	}
	if created < c.CreatedAt {
		return false
	}
	return m.ID > c.ID
}

func encodeCursor(c listCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeCursor(raw string) (listCursor, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return listCursor{}, fmt.Errorf("invalid list cursor: %w", err)
	}
	var c listCursor
	if err := json.Unmarshal(decoded, &c); err != nil {
		return listCursor{}, fmt.Errorf("invalid list cursor: %w", err)
	}
	if c.CreatedAt == "" || c.ID == "" {
		return listCursor{}, fmt.Errorf("invalid list cursor: missing fields")
	}
	return c, nil
}
