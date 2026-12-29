package infra

import (
	"errors"
	"sync"
	"time"
)

const (
	MaxSeries     = 5000
	MaxResources  = 1000
	MaxDimensions = 32
	MaxCPUs       = 256
	IdleTTL       = time.Hour
)

// ErrBudget means an infrastructure budget is exhausted.
var ErrBudget = errors.New("infrastructure budget exhausted")

// Claim is what one point takes from the budgets.
type Claim struct {
	Series string
	Metric string
	Class  Class
}

type entry struct {
	seen time.Time
	refs int
}

type pool struct {
	limit int
	items map[string]*entry
}

// Budget bounds active infrastructure series, resources and dimensions.
type Budget struct {
	mu        sync.Mutex
	series    int
	resources int
	now       func() time.Time
	owners    map[string]map[string]*pool
}

// NewBudget gives infrastructure at most half of the owner's series budget.
func NewBudget(totalSeries int) *Budget {
	return &Budget{series: max(1, min(MaxSeries, totalSeries/2)), resources: MaxResources, now: time.Now, owners: map[string]map[string]*pool{}}
}

// WithClock replaces the clock used for idle expiry.
func (b *Budget) WithClock(now func() time.Time) *Budget { b.now = now; return b }

// WithResources replaces the resource limit.
func (b *Budget) WithResources(n int) *Budget { b.resources = n; return b }

type held struct {
	pool string
	item *entry
	key  string
}

// Reservation holds claims until Commit or Rollback.
type Reservation struct {
	b     *Budget
	owner string
	items []held
	done  bool
}

type need struct {
	pool, key string
	limit     int
}

func (b *Budget) needs(claims []Claim) []need {
	seen := map[[2]string]bool{}
	var out []need
	add := func(p, k string, l int) {
		if id := [2]string{p, k}; !seen[id] {
			seen[id] = true
			out = append(out, need{p, k, l})
		}
	}
	for _, c := range claims {
		add("series", c.Series, b.series)
		add("resources", c.Class.Resource.ID, b.resources)
		for _, d := range catalog[c.Metric].Dims {
			if v := c.Class.Labels[d.Key]; d.Limit > 0 && v != "" {
				add(encode(c.Class.Resource.ID, c.Metric, d.Key), v, d.Limit)
			}
		}
	}
	return out
}

// Reserve claims everything or nothing.
func (b *Budget) Reserve(owner string, claims []Claim) (*Reservation, error) {
	r := &Reservation{b: b, owner: owner}
	if len(claims) == 0 {
		return r, nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	pools := b.owners[owner]
	if pools == nil {
		pools = map[string]*pool{}
		b.owners[owner] = pools
	}
	ws := b.needs(claims)
	need := map[string]int{}
	keep := map[[2]string]bool{}
	for _, w := range ws {
		p := pools[w.pool]
		if p == nil {
			p = &pool{limit: w.limit, items: map[string]*entry{}}
			pools[w.pool] = p
		}
		keep[[2]string{w.pool, w.key}] = true
		if p.items[w.key] == nil {
			need[w.pool]++
		}
	}
	cutoff := b.now().Add(-IdleTTL)
	if p := pools["resources"]; p != nil && need["resources"] > 0 && len(p.items)+need["resources"] > p.limit {
		// Dimension pools of departed resources are only reclaimed here.
		for name, q := range pools {
			for k, it := range q.items {
				if it.refs == 0 && !keep[[2]string{name, k}] && !it.seen.After(cutoff) {
					delete(q.items, k)
				}
			}
			if len(q.items) == 0 && need[name] == 0 {
				delete(pools, name)
			}
		}
	}
	for name, n := range need {
		p := pools[name]
		if len(p.items)+n <= p.limit {
			continue
		}
		for k, it := range p.items {
			if it.refs == 0 && !keep[[2]string{name, k}] && !it.seen.After(cutoff) {
				delete(p.items, k)
			}
		}
		if len(p.items)+n > p.limit {
			b.prune(owner)
			return nil, ErrBudget
		}
	}
	for _, w := range ws {
		p := pools[w.pool]
		it := p.items[w.key]
		if it == nil {
			it = &entry{}
			p.items[w.key] = it
		}
		it.refs++
		r.items = append(r.items, held{w.pool, it, w.key})
	}
	return r, nil
}

func (b *Budget) prune(owner string) {
	pools := b.owners[owner]
	for name, p := range pools {
		if len(p.items) == 0 {
			delete(pools, name)
		}
	}
	if len(pools) == 0 {
		delete(b.owners, owner)
	}
}

func (r *Reservation) finish(commit bool) {
	if r == nil || len(r.items) == 0 {
		return
	}
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	if r.done {
		return
	}
	r.done = true
	now := r.b.now()
	pools := r.b.owners[r.owner]
	for _, h := range r.items {
		h.item.refs--
		if commit {
			h.item.seen = now
		} else if h.item.refs == 0 && h.item.seen.IsZero() {
			delete(pools[h.pool].items, h.key)
		}
	}
	if !commit {
		r.b.prune(r.owner)
	}
}

// Commit keeps the claims.
func (r *Reservation) Commit() { r.finish(true) }

// Rollback releases claims that were never committed.
func (r *Reservation) Rollback() { r.finish(false) }
