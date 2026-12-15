package memory

import (
	"context"
	"encoding/base64"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

const (
	defaultMaxRecordsPerMonitor = 100
	defaultMaxRecordsTotal      = 10_000
)

// CheckRepository is an in-memory check history store for local development.
//
// Limitations (dev-only): process-local, not durable; physically deletes expired
// records on write/list; evicts oldest-by-ScheduledAt when caps are exceeded.
// Ordering matches DynamoDB: ScheduledAt descending (CheckedAt is not the key).
type CheckRepository struct {
	mu                   sync.Mutex
	items                map[string]check.Record // key = record.ID
	clock                ports.Clock
	maxRecordsPerMonitor int
	maxRecordsTotal      int
}

var _ ports.CheckRepository = (*CheckRepository)(nil)

// CheckRepositoryOptions configures retention bounds and clock.
type CheckRepositoryOptions struct {
	Clock                ports.Clock
	MaxRecordsPerMonitor int
	MaxRecordsTotal      int
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

// NewCheckRepository constructs an in-memory check store with default caps.
func NewCheckRepository() *CheckRepository {
	return NewCheckRepositoryWithOptions(CheckRepositoryOptions{})
}

// NewCheckRepositoryWithOptions constructs a check store with explicit options.
func NewCheckRepositoryWithOptions(opts CheckRepositoryOptions) *CheckRepository {
	clk := opts.Clock
	if clk == nil {
		clk = systemClock{}
	}
	per := opts.MaxRecordsPerMonitor
	if per <= 0 {
		per = defaultMaxRecordsPerMonitor
	}
	total := opts.MaxRecordsTotal
	if total <= 0 {
		total = defaultMaxRecordsTotal
	}
	return &CheckRepository{
		items:                make(map[string]check.Record),
		clock:                clk,
		maxRecordsPerMonitor: per,
		maxRecordsTotal:      total,
	}
}

// Put inserts a check when the ID is unused (idempotent conflict → success).
func (r *CheckRepository) Put(ctx context.Context, rec check.Record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeExpiredLocked()
	if _, exists := r.items[rec.ID]; exists {
		return nil // idempotent replay (same ScheduledAt-stable ID)
	}
	r.items[rec.ID] = rec
	r.enforceCapsLocked(rec.MonitorID)
	return nil
}

// ListByMonitor returns non-expired checks ordered by ScheduledAt descending.
func (r *CheckRepository) ListByMonitor(ctx context.Context, monitorID string, limit int) ([]check.Record, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	monitorID = strings.TrimSpace(monitorID)
	if limit <= 0 {
		limit = 50
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeExpiredLocked()

	out := make([]check.Record, 0)
	for _, rec := range r.items {
		if rec.MonitorID != monitorID {
			continue
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ScheduledAt.Equal(out[j].ScheduledAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].ScheduledAt.After(out[j].ScheduledAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// ListPage returns one newest-first page of a monitor's checks within q's range.
func (r *CheckRepository) ListPage(ctx context.Context, monitorID string, q ports.CheckQuery) (ports.CheckPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.CheckPage{}, err
	}
	monitorID = strings.TrimSpace(monitorID)
	limit := q.Limit
	if limit <= 0 {
		limit = ports.DefaultCheckPageLimit
	}
	if limit > ports.MaxCheckPageLimit {
		limit = ports.MaxCheckPageLimit
	}
	lo, hi := checkRangeBounds(q.From, q.To)
	start := hi
	exclusive := false
	if q.Cursor != "" {
		sk, err := decodeCheckCursor(q.Cursor)
		if err != nil || sk < lo || sk > hi {
			return ports.CheckPage{}, ports.ErrInvalidCursor
		}
		start, exclusive = sk, true
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.purgeExpiredLocked()

	type keyed struct {
		sk  string
		rec check.Record
	}
	matched := make([]keyed, 0)
	for _, rec := range r.items {
		if rec.MonitorID != monitorID {
			continue
		}
		sk := checkSortKey(rec.ScheduledAt, rec.ID)
		if sk < lo || sk > start || (exclusive && sk == start) {
			continue
		}
		matched = append(matched, keyed{sk: sk, rec: rec})
	}
	sort.Slice(matched, func(i, j int) bool { return matched[i].sk > matched[j].sk })

	page := ports.CheckPage{Items: make([]check.Record, 0, min(limit, len(matched)))}
	for i, k := range matched {
		if i == limit {
			page.NextCursor = encodeCheckCursor(matched[i-1].sk)
			break
		}
		page.Items = append(page.Items, k.rec)
	}
	return page, nil
}

// checkSortKey mirrors the DynamoDB checkSk layout so ordering and cursors match.
func checkSortKey(scheduledAt time.Time, checkID string) string {
	return scheduledAt.UTC().Format(timeLayout) + "#" + checkID
}

// checkRangeBounds returns inclusive sort-key bounds for ScheduledAt in [from, to].
// "~" sorts after every character used in check IDs.
func checkRangeBounds(from, to time.Time) (string, string) {
	return from.UTC().Format(timeLayout), to.UTC().Format(timeLayout) + "#~"
}

func encodeCheckCursor(sk string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(sk))
}

func decodeCheckCursor(raw string) (string, error) {
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", err
	}
	sk := string(b)
	at, _, ok := strings.Cut(sk, "#")
	if !ok {
		return "", ports.ErrInvalidCursor
	}
	if _, err := time.Parse(timeLayout, at); err != nil {
		return "", ports.ErrInvalidCursor
	}
	return sk, nil
}

func (r *CheckRepository) purgeExpiredLocked() {
	now := r.clock.Now().UTC()
	for id, rec := range r.items {
		if !rec.ExpiresAt.IsZero() && !rec.ExpiresAt.After(now) {
			delete(r.items, id)
		}
	}
}

func (r *CheckRepository) enforceCapsLocked(monitorID string) {
	// Per-monitor cap: drop oldest ScheduledAt first.
	var forMon []check.Record
	for _, rec := range r.items {
		if rec.MonitorID == monitorID {
			forMon = append(forMon, rec)
		}
	}
	if len(forMon) > r.maxRecordsPerMonitor {
		sort.Slice(forMon, func(i, j int) bool {
			return forMon[i].ScheduledAt.Before(forMon[j].ScheduledAt)
		})
		drop := len(forMon) - r.maxRecordsPerMonitor
		for i := 0; i < drop; i++ {
			delete(r.items, forMon[i].ID)
		}
	}
	// Global cap.
	if len(r.items) <= r.maxRecordsTotal {
		return
	}
	all := make([]check.Record, 0, len(r.items))
	for _, rec := range r.items {
		all = append(all, rec)
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].ScheduledAt.Before(all[j].ScheduledAt)
	})
	drop := len(all) - r.maxRecordsTotal
	for i := 0; i < drop; i++ {
		delete(r.items, all[i].ID)
	}
}
