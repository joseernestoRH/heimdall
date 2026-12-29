package usecases

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

var (
	ErrInfraInvalid  = errors.New("invalid infrastructure query")
	ErrInfraBusy     = errors.New("too many infrastructure queries in flight")
	ErrInfraTooBroad = errors.New("infrastructure query too broad")
)

// InfraLimits bound one query. Zero values keep the current value.
type InfraLimits struct {
	Timeout                              time.Duration
	InFlight, MaxPoints, MaxSeries, Page int
	Children, Events                     int
}

// InfraQuery computes owner-scoped infrastructure measurements.
type InfraQuery struct {
	store    ports.InfraStore
	limits   InfraLimits
	now      func() time.Time
	mu       sync.Mutex
	inflight map[string]int
}

// NewInfraQuery constructs the query use case with the local limits.
func NewInfraQuery(store ports.InfraStore) *InfraQuery {
	return &InfraQuery{store: store, now: time.Now, inflight: map[string]int{}, limits: InfraLimits{
		Timeout: 5 * time.Second, InFlight: 4, MaxPoints: 500_000, MaxSeries: 20_000, Page: 50, Children: 100, Events: 100}}
}

// WithClock replaces the clock.
func (uc *InfraQuery) WithClock(now func() time.Time) *InfraQuery { uc.now = now; return uc }

// WithLimits overrides the positive fields.
func (uc *InfraQuery) WithLimits(l InfraLimits) *InfraQuery {
	if l.Timeout > 0 {
		uc.limits.Timeout = l.Timeout
	}
	for _, f := range []struct {
		t *int
		v int
	}{{&uc.limits.InFlight, l.InFlight}, {&uc.limits.MaxPoints, l.MaxPoints}, {&uc.limits.MaxSeries, l.MaxSeries},
		{&uc.limits.Page, l.Page}, {&uc.limits.Children, l.Children}, {&uc.limits.Events, l.Events}} {
		if f.v > 0 {
			*f.t = f.v
		}
	}
	return uc
}

// InfraListRequest lists one page of resources.
type InfraListRequest struct {
	Range            APMRange
	Kind             infra.Kind
	Scope, Namespace string
	Cursor           string
}

// InfraItem is one inventory row.
type InfraItem struct {
	Resource infra.Resource
	Last     time.Time
	Fresh    bool
	Summary  map[string]infra.Measurement
}

// InfraList is a page of the inventory.
type InfraList struct {
	Items      []InfraItem
	NextCursor string
}

// InfraDetail is one evaluated resource.
type InfraDetail struct {
	Range             APMRange
	Step              time.Duration
	Resource          infra.Resource
	Parent            *infra.Resource
	Last              time.Time
	Fresh             bool
	Result            infra.Result
	Children          []InfraItem
	ChildrenTruncated bool
	EventsTruncated   bool
}

func (uc *InfraQuery) begin(ctx context.Context, owner string) (context.Context, func(), error) {
	uc.mu.Lock()
	defer uc.mu.Unlock()
	if uc.inflight[owner] >= uc.limits.InFlight {
		return nil, nil, ErrInfraBusy
	}
	uc.inflight[owner]++
	ctx, cancel := context.WithTimeout(ctx, uc.limits.Timeout)
	return ctx, func() {
		cancel()
		uc.mu.Lock()
		defer uc.mu.Unlock()
		if uc.inflight[owner]--; uc.inflight[owner] <= 0 {
			delete(uc.inflight, owner)
		}
	}, nil
}

func (uc *InfraQuery) ref(r APMRange) time.Time {
	if now := uc.now().UTC(); now.Before(r.To) {
		return now
	}
	return r.To
}

// window selects the resources with points in (from, ref].
func window(r APMRange, ref time.Time) ports.InfraFilter {
	return ports.InfraFilter{From: r.From.Add(time.Nanosecond), To: ref}
}

type infraCursor struct {
	Tag   string     `json:"t"`
	Kind  infra.Kind `json:"k"`
	Scope string     `json:"s"`
	NS    string     `json:"n"`
	Name  string     `json:"m"`
	ID    string     `json:"i"`
}

func infraTag(owner string, req InfraListRequest) string {
	raw, _ := json.Marshal([]string{"infra", owner, string(req.Kind), req.Scope, req.Namespace})
	return ownerTag(string(raw))
}

func decodeInfraCursor(owner string, req InfraListRequest) (*infra.Resource, error) {
	if req.Cursor == "" {
		return nil, nil
	}
	if len(req.Cursor) > apmMaxCursor {
		return nil, ErrInfraInvalid
	}
	raw, err := base64.RawURLEncoding.DecodeString(req.Cursor)
	if err != nil {
		return nil, ErrInfraInvalid
	}
	var c infraCursor
	if json.Unmarshal(raw, &c) != nil || c.Tag != infraTag(owner, req) || !infra.ValidKind(c.Kind) || !infra.ValidID(c.ID) ||
		!optionalText(c.Scope) || !optionalText(c.NS) || !infra.ValidText(c.Name) {
		return nil, ErrInfraInvalid
	}
	return &infra.Resource{ID: c.ID, Kind: c.Kind, Scope: c.Scope, Namespace: c.NS, Name: c.Name}, nil
}

func optionalText(s string) bool { return s == "" || infra.ValidText(s) }

func (uc *InfraQuery) owners(ctx context.Context, owner string, f ports.InfraOwnerFilter) ([]ports.InfraOwner, error) {
	f.Limit = uc.limits.MaxSeries + 1
	out, err := uc.store.InfraOwners(ctx, owner, f)
	if err != nil {
		return nil, fmt.Errorf("list pod owners: %w", err)
	}
	if len(out) > uc.limits.MaxSeries {
		return nil, ErrInfraTooBroad
	}
	return out, nil
}

func (uc *InfraQuery) scan(ctx context.Context, owner string, g infra.Grid, sc ports.InfraScan, see func(infra.Point)) (*infra.Evaluator, error) {
	e := infra.NewEvaluator(g)
	points, series, prev := 0, 0, ""
	err := uc.store.ScanInfra(ctx, owner, sc, func(p infra.Point) error {
		if k := p.Class.StreamKey(p.Metric); k != prev {
			series++
			prev = k
		}
		if points++; points > uc.limits.MaxPoints || series > uc.limits.MaxSeries {
			return ErrInfraTooBroad
		}
		if see != nil {
			see(p)
		}
		e.Add(p)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan infrastructure points: %w", err)
	}
	if err := e.FinishContext(ctx); err != nil {
		return nil, err
	}
	return e, nil
}

func infraItem(e infra.Resource, last, ref time.Time, summary map[string]infra.Measurement) InfraItem {
	return InfraItem{Resource: e, Last: last, Fresh: infra.Fresh(last, ref), Summary: summary}
}

func summarize(ctx context.Context, ev *infra.Evaluator, e ports.InfraEntry, owned []infra.Instance, ref time.Time) (InfraItem, error) {
	r, err := ev.EvaluateContext(ctx, e.Resource, owned, true)
	if err != nil {
		return InfraItem{}, err
	}
	s := r.Current
	if !infra.Fresh(e.Last, ref) {
		infra.MarkStale(s, e.Last)
	}
	return infraItem(e.Resource, e.Last, ref, s), nil
}

// List returns a page of resources with their summary.
func (uc *InfraQuery) List(ctx context.Context, owner string, req InfraListRequest) (InfraList, error) {
	if validateRange(owner, req.Range) != nil || (req.Kind != "" && !infra.ValidKind(req.Kind)) || !optionalText(req.Scope) || !optionalText(req.Namespace) {
		return InfraList{}, ErrInfraInvalid
	}
	after, err := decodeInfraCursor(owner, req)
	if err != nil {
		return InfraList{}, err
	}
	ctx, done, err := uc.begin(ctx, owner)
	if err != nil {
		return InfraList{}, err
	}
	defer done()
	ref := uc.ref(req.Range)
	var out InfraList
	if !ref.After(req.Range.From) {
		return out, nil
	}
	f := window(req.Range, ref)
	f.Kind, f.Scope, f.Namespace, f.After, f.Limit = req.Kind, req.Scope, req.Namespace, after, uc.limits.Page+1
	entries, err := uc.store.InfraResources(ctx, owner, f)
	if err != nil {
		return out, fmt.Errorf("list infrastructure: %w", err)
	}
	if len(entries) > uc.limits.Page {
		entries = entries[:uc.limits.Page]
		l := entries[len(entries)-1].Resource
		raw, _ := json.Marshal(infraCursor{infraTag(owner, req), l.Kind, l.Scope, l.Namespace, l.Name, l.ID})
		out.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	if len(entries) == 0 {
		return out, nil
	}
	g := infra.NewGrid(ref.Add(-infra.Freshness), ref, ref, 0)
	sc := ports.InfraScan{From: g.ScanFrom(), To: ref, Metrics: infra.SummaryMetrics()}

	// Ownership is looked up per cluster so each lookup stays small.
	owned := map[string][]infra.Instance{}
	broad := map[string]bool{}
	scopes := map[string][]string{}
	var order []string
	for _, e := range entries {
		r := e.Resource
		if r.Kind == infra.KindWorkload {
			if scopes[r.Scope] == nil {
				order = append(order, r.Scope)
			}
			if !slices.Contains(scopes[r.Scope], r.Namespace) {
				scopes[r.Scope] = append(scopes[r.Scope], r.Namespace)
			}
		}
	}
	for _, s := range order {
		list, err := uc.owners(ctx, owner, ports.InfraOwnerFilter{From: sc.From, To: ref, Scopes: []string{s}, Namespaces: scopes[s]})
		if errors.Is(err, ErrInfraTooBroad) {
			broad[s] = true
			continue
		}
		if err != nil {
			return InfraList{}, err
		}
		for _, o := range list {
			owned[o.Workload.ID] = append(owned[o.Workload.ID], o.Instance)
		}
	}
	needs := func(r infra.Resource) (ids, pods []string) {
		switch r.Kind {
		case infra.KindPod:
			return nil, []string{r.ID}
		case infra.KindWorkload:
			for _, o := range owned[r.ID] {
				pods = append(pods, o.PodID)
			}
		}
		return []string{r.ID}, pods
	}
	for _, e := range entries {
		ids, pods := needs(e.Resource)
		sc.IDs, sc.PodIDs = append(sc.IDs, ids...), append(sc.PodIDs, pods...)
	}
	load, err := uc.store.InfraLoad(ctx, owner, sc)
	if err != nil {
		return InfraList{}, fmt.Errorf("measure infrastructure scan: %w", err)
	}
	byID, byPod := map[string][]ports.InfraLoad{}, map[string][]ports.InfraLoad{}
	for _, l := range load {
		byID[l.ID] = []ports.InfraLoad{l}
		if l.PodID != "" {
			byPod[l.PodID] = append(byPod[l.PodID], l)
		}
	}
	sc.IDs, sc.PodIDs = nil, nil
	taken, fits := map[string]bool{}, map[string]bool{}
	points, series := 0, 0
	for _, e := range entries {
		r := e.Resource
		if r.Kind == infra.KindWorkload && broad[r.Scope] {
			continue
		}
		ids, pods := needs(r)
		add := map[string]ports.InfraLoad{}
		p, s := 0, 0
		count := func(ls []ports.InfraLoad) {
			for _, l := range ls {
				if _, dup := add[l.ID]; !dup && !taken[l.ID] {
					add[l.ID] = l
					p, s = p+l.Points, s+l.Series
				}
			}
		}
		for _, id := range ids {
			count(byID[id])
		}
		for _, id := range pods {
			count(byPod[id])
		}
		if points+p > uc.limits.MaxPoints || series+s > uc.limits.MaxSeries {
			continue
		}
		points, series = points+p, series+s
		for id := range add {
			taken[id] = true
		}
		fits[r.ID] = true
		sc.IDs, sc.PodIDs = append(sc.IDs, ids...), append(sc.PodIDs, pods...)
	}
	ev, err := uc.scan(ctx, owner, g, sc, nil)
	if err != nil {
		return InfraList{}, err
	}
	for _, e := range entries {
		if fits[e.Resource.ID] {
			it, err := summarize(ctx, ev, e, owned[e.Resource.ID], ref)
			if err != nil {
				return InfraList{}, err
			}
			out.Items = append(out.Items, it)
		} else {
			out.Items = append(out.Items, infraItem(e.Resource, e.Last, ref, infra.Unavailable(e.Resource.Kind, infra.ReasonTooBroad)))
		}
	}
	return out, ctx.Err()
}

func (uc *InfraQuery) find(ctx context.Context, owner string, f ports.InfraFilter, id string) (ports.InfraEntry, error) {
	f.IDs, f.Limit = []string{id}, 1
	got, err := uc.store.InfraResources(ctx, owner, f)
	if err != nil {
		return ports.InfraEntry{}, fmt.Errorf("find infrastructure resource: %w", err)
	}
	if len(got) == 0 {
		return ports.InfraEntry{}, ports.ErrNotFound
	}
	return got[0], nil
}

// Detail evaluates one resource over the window.
func (uc *InfraQuery) Detail(ctx context.Context, owner, id string, r APMRange, step time.Duration) (InfraDetail, error) {
	if validateRange(owner, r) != nil || !infra.ValidID(id) {
		return InfraDetail{}, ErrInfraInvalid
	}
	step, err := queryStep(APMServiceRequest{Range: r, Step: step})
	if err != nil {
		return InfraDetail{}, ErrInfraInvalid
	}
	ctx, done, err := uc.begin(ctx, owner)
	if err != nil {
		return InfraDetail{}, err
	}
	defer done()
	ref := uc.ref(r)
	if !ref.After(r.From) {
		return InfraDetail{}, ports.ErrNotFound
	}
	w := window(r, ref)
	self, err := uc.find(ctx, owner, w, id)
	if err != nil {
		return InfraDetail{}, err
	}
	g := infra.NewGrid(r.From, r.To, ref, step)
	sc := ports.InfraScan{From: g.ScanFrom(), To: ref}
	res := self.Resource
	var owned []infra.Instance
	var owners []ports.InfraOwner
	kids := w
	kids.Limit = uc.limits.Children + 1
	switch res.Kind {
	case infra.KindPod:
		sc.PodIDs = []string{id}
		kids.Kind, kids.PodIDs = infra.KindContainer, []string{id}
		owners, err = uc.owners(ctx, owner, ports.InfraOwnerFilter{From: sc.From, To: ref, PodIDs: []string{id}})
	case infra.KindWorkload:
		sc.IDs = []string{id}
		var list []ports.InfraOwner
		list, err = uc.owners(ctx, owner, ports.InfraOwnerFilter{From: sc.From, To: ref, Scopes: []string{res.Scope}, Namespaces: []string{res.Namespace}})
		for _, o := range list {
			if o.Workload.ID == id {
				owned = append(owned, o.Instance)
				sc.PodIDs = append(sc.PodIDs, o.Instance.PodID)
			}
		}
		if len(sc.PodIDs) > 0 {
			kids.Kind, kids.IDs = infra.KindPod, sc.PodIDs
		}
	default:
		sc.IDs = []string{id}
	}
	if err != nil {
		return InfraDetail{}, err
	}
	load, err := uc.store.InfraLoad(ctx, owner, sc)
	if err != nil {
		return InfraDetail{}, fmt.Errorf("measure infrastructure scan: %w", err)
	}
	points, series := 0, 0
	for _, l := range load {
		points, series = points+l.Points, series+l.Series
	}
	if points > uc.limits.MaxPoints || series > uc.limits.MaxSeries {
		return InfraDetail{}, ErrInfraTooBroad
	}
	latest := map[string]time.Time{}
	ev, err := uc.scan(ctx, owner, g, sc, func(p infra.Point) {
		if len(owners) > 1 && p.Time.After(latest[p.Class.Instance]) {
			latest[p.Class.Instance] = p.Time
		}
	})
	if err != nil {
		return InfraDetail{}, err
	}
	result, err := ev.EvaluateContext(ctx, res, owned, false)
	if err != nil {
		return InfraDetail{}, err
	}
	out := InfraDetail{Range: r, Step: step, Resource: res, Last: self.Last, Fresh: infra.Fresh(self.Last, ref), Result: result}
	if n := len(out.Result.Events); n > uc.limits.Events {
		out.Result.Events, out.EventsTruncated = out.Result.Events[n-uc.limits.Events:], true
	}
	parent := ""
	if res.Kind == infra.KindContainer {
		parent = self.PodID
	}
	if len(owners) > 0 {
		o := slices.MaxFunc(owners, func(a, b ports.InfraOwner) int {
			if c := latest[a.Instance.UID].Compare(latest[b.Instance.UID]); c != 0 {
				return c
			}
			return strings.Compare(a.Instance.UID, b.Instance.UID)
		})
		parent = o.Workload.ID
	}
	if parent != "" {
		p, err := uc.find(ctx, owner, w, parent)
		switch {
		case err == nil:
			out.Parent = &p.Resource
		case !errors.Is(err, ports.ErrNotFound):
			return InfraDetail{}, err
		}
	}
	if kids.Kind != "" {
		list, err := uc.store.InfraResources(ctx, owner, kids)
		if err != nil {
			return InfraDetail{}, fmt.Errorf("list children: %w", err)
		}
		if len(list) > uc.limits.Children {
			list, out.ChildrenTruncated = list[:uc.limits.Children], true
		}
		for _, k := range list {
			it, err := summarize(ctx, ev, k, nil, ref)
			if err != nil {
				return InfraDetail{}, err
			}
			out.Children = append(out.Children, it)
		}
	}
	if err := ctx.Err(); err != nil {
		return InfraDetail{}, err
	}
	return out, nil
}
