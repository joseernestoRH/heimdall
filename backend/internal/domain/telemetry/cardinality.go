package telemetry

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strconv"
	"strings"
	"sync"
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

// SeriesBudget tracks committed and reserved metric series per owner.
type SeriesBudget struct {
	mu        sync.Mutex
	max       int
	committed map[string]map[string]struct{}
	reserved  map[string]map[string]int
}

// NewSeriesBudget caps active series per owner.
func NewSeriesBudget(max int) *SeriesBudget {
	if max <= 0 {
		max = 10_000
	}
	return &SeriesBudget{
		max:       max,
		committed: map[string]map[string]struct{}{},
		reserved:  map[string]map[string]int{},
	}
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
		if _, ok := committed[id]; ok {
			continue
		}
		if reserved[id] == 0 {
			needed++
		}
	}
	if b.usedLocked(owner)+needed > b.max {
		return nil, ErrDenied
	}
	for _, id := range unique {
		if _, ok := committed[id]; ok {
			continue
		}
		reserved[id]++
	}
	return &SeriesReservation{owner: owner, series: unique}, nil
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
	for _, id := range reservation.series {
		if reserved[id] > 0 {
			reserved[id]--
			if reserved[id] == 0 {
				delete(reserved, id)
			}
		}
		committed[id] = struct{}{}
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

func (b *SeriesBudget) committedSet(owner string) map[string]struct{} {
	set := b.committed[owner]
	if set == nil {
		set = map[string]struct{}{}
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
