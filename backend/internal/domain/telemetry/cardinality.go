package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var forbiddenLabels = []string{"user_id", "user.id", "enduser.id", "url", "http.url", "http.target", "ownerid", "owner_id"}

// ForbiddenMetricLabel reports labels that explode cardinality or leak identity.
func ForbiddenMetricLabel(key string) bool {
	normalized := strings.ToLower(strings.TrimSpace(key))
	for _, candidate := range forbiddenLabels {
		if normalized == candidate {
			return true
		}
	}
	return false
}

// SeriesIdentity is the canonical series key, including sorted labels.
func SeriesIdentity(service, metric string, labels map[string]string) string {
	keys := make([]string, 0, len(labels))
	for key := range labels {
		normalized := strings.ToLower(strings.TrimSpace(key))
		if normalized == "metric.name" || normalized == "trace.id" || normalized == "span.id" {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	writeLenPrefixed(&b, strings.TrimSpace(service))
	writeLenPrefixed(&b, strings.TrimSpace(metric))
	for _, key := range keys {
		writeLenPrefixed(&b, key)
		writeLenPrefixed(&b, labels[key])
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}

// SeriesID identifies a stored series. Resource and point attributes are encoded
// separately, so a point attribute cannot impersonate a resource attribute.
func SeriesID(service, metric string, resource, point map[string]string) string {
	sum := sha256.Sum256([]byte(SeriesIdentity(service, metric, resource) + SeriesIdentity("", "", point)))
	return hex.EncodeToString(sum[:])
}

// SourceID identifies the resource that produced a series.
func SourceID(resource map[string]string) string {
	return SeriesIdentity("", "", resource)
}

func writeLenPrefixed(b *strings.Builder, value string) {
	b.WriteString(strconv.Itoa(len(value)))
	b.WriteByte(':')
	b.WriteString(value)
}

// SeriesReservation holds series claimed by one ingest request until commit or rollback.
type SeriesReservation struct {
	owner  string
	series []string
	done   bool
}

// SeriesIdleTTL is how long a committed series stays in the budget without data.
const SeriesIdleTTL = time.Hour

// SeriesBudget tracks committed and reserved metric series per owner.
type SeriesBudget struct {
	mu        sync.Mutex
	max       int
	now       func() time.Time
	committed map[string]map[string]time.Time // last commit
	reserved  map[string]map[string]int       // in-flight references
}

// NewSeriesBudget caps active series per owner.
func NewSeriesBudget(max int) *SeriesBudget {
	if max <= 0 {
		max = 10_000
	}
	return &SeriesBudget{
		max:       max,
		now:       time.Now,
		committed: map[string]map[string]time.Time{},
		reserved:  map[string]map[string]int{},
	}
}

// WithClock replaces the time source used to expire idle series.
func (b *SeriesBudget) WithClock(now func() time.Time) *SeriesBudget {
	b.now = now
	return b
}

// Allow records a series or rejects overflow.
func (b *SeriesBudget) Allow(owner, series string) error {
	reservation, err := b.Reserve(owner, []string{series})
	if err != nil {
		return err
	}
	return b.Commit(reservation)
}

// Reserve claims new series without committing them to the budget.
func (b *SeriesBudget) Reserve(owner string, series []string) (*SeriesReservation, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" {
		return nil, ErrInvalid
	}
	unique, err := uniqueSeries(series)
	if err != nil {
		return nil, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	committed := b.committedSet(owner)
	reserved := b.reservedSet(owner)
	needed := 0
	for _, id := range unique {
		if _, ok := committed[id]; !ok && reserved[id] == 0 {
			needed++
		}
	}
	if b.usedLocked(owner)+needed > b.max {
		b.expireLocked(owner, unique)
		if b.usedLocked(owner)+needed > b.max {
			return nil, ErrDenied
		}
	}
	// Reference committed series too, so they cannot expire while this ingest runs.
	for _, id := range unique {
		reserved[id]++
	}
	return &SeriesReservation{owner: owner, series: unique}, nil
}

// expireLocked releases idle series that no in-flight ingest references.
func (b *SeriesBudget) expireLocked(owner string, requested []string) {
	keep := make(map[string]struct{}, len(requested))
	for _, id := range requested {
		keep[id] = struct{}{}
	}
	limit := b.now().Add(-SeriesIdleTTL)
	reserved := b.reserved[owner]
	for id, seen := range b.committed[owner] {
		if _, ok := keep[id]; ok || reserved[id] > 0 || seen.After(limit) {
			continue
		}
		delete(b.committed[owner], id)
	}
}

func (b *SeriesBudget) used(owner string) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.usedLocked(owner)
}

// Commit records a successful reservation as committed series.
func (b *SeriesBudget) Commit(reservation *SeriesReservation) error {
	if reservation == nil {
		return ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if reservation.done {
		return nil
	}
	committed := b.committedSet(reservation.owner)
	reserved := b.reservedSet(reservation.owner)
	now := b.now()
	for _, id := range reservation.series {
		if reserved[id] > 0 {
			reserved[id]--
			if reserved[id] == 0 {
				delete(reserved, id)
			}
		}
		committed[id] = now
	}
	reservation.done = true
	return nil
}

// Rollback releases a reservation without removing previously committed series.
func (b *SeriesBudget) Rollback(reservation *SeriesReservation) error {
	if reservation == nil {
		return ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if reservation.done {
		return nil
	}
	reserved := b.reservedSet(reservation.owner)
	for _, id := range reservation.series {
		if reserved[id] > 0 {
			reserved[id]--
			if reserved[id] == 0 {
				delete(reserved, id)
			}
		}
	}
	reservation.done = true
	return nil
}

func (b *SeriesBudget) committedSet(owner string) map[string]time.Time {
	set := b.committed[owner]
	if set == nil {
		set = map[string]time.Time{}
		b.committed[owner] = set
	}
	return set
}

func (b *SeriesBudget) reservedSet(owner string) map[string]int {
	set := b.reserved[owner]
	if set == nil {
		set = map[string]int{}
		b.reserved[owner] = set
	}
	return set
}

func (b *SeriesBudget) usedLocked(owner string) int {
	committed := b.committed[owner]
	reserved := b.reserved[owner]
	used := len(committed)
	for id, n := range reserved {
		if n <= 0 {
			continue
		}
		if _, ok := committed[id]; ok {
			continue
		}
		used++
	}
	return used
}

func uniqueSeries(series []string) ([]string, error) {
	seen := map[string]struct{}{}
	out := make([]string, 0, len(series))
	for _, id := range series {
		id = strings.TrimSpace(id)
		if id == "" {
			return nil, ErrInvalid
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out, nil
}
