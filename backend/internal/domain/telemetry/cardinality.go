package telemetry

import (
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

// SeriesBudget tracks active metric series per owner.
type SeriesBudget struct {
	mu    sync.Mutex
	max   int
	byOwn map[string]map[string]struct{}
}

// NewSeriesBudget caps active series per owner.
func NewSeriesBudget(max int) *SeriesBudget {
	if max <= 0 {
		max = 10_000
	}
	return &SeriesBudget{max: max, byOwn: map[string]map[string]struct{}{}}
}

// Allow records a series or rejects overflow.
func (b *SeriesBudget) Allow(owner, series string) error {
	owner = strings.TrimSpace(owner)
	series = strings.TrimSpace(series)
	if owner == "" || series == "" {
		return ErrInvalid
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	set := b.byOwn[owner]
	if set == nil {
		set = map[string]struct{}{}
		b.byOwn[owner] = set
	}
	if _, ok := set[series]; ok {
		return nil
	}
	if len(set) >= b.max {
		return ErrDenied
	}
	set[series] = struct{}{}
	return nil
}
