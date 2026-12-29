package memory

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

var _ ports.InfraStore = (*TelemetryRepository)(nil)

func classified(rec ports.Record) bool { return rec.Infra != nil && rec.Infra.Resource.ID != "" }

func (r *TelemetryRepository) infra(ctx context.Context, owner string, from, to time.Time, keep func(ports.Record) bool) ([]ports.Record, error) {
	return r.match(ctx, owner, func(rec ports.Record) bool {
		return classified(rec) && rec.Metric != nil && within(rec.Timestamp, from, to) && keep(rec)
	})
}

func anyOf(list []string, v string) bool { return len(list) == 0 || slices.Contains(list, v) }

func (r *TelemetryRepository) InfraResources(ctx context.Context, owner string, f ports.InfraFilter) ([]ports.InfraEntry, error) {
	recs, err := r.infra(ctx, owner, f.From, f.To, func(rec ports.Record) bool {
		c := rec.Infra
		return (f.Kind == "" || c.Resource.Kind == f.Kind) && (f.Scope == "" || c.Resource.Scope == f.Scope) &&
			(f.Namespace == "" || c.Resource.Namespace == f.Namespace) && anyOf(f.IDs, c.Resource.ID) && anyOf(f.PodIDs, c.PodID)
	})
	if err != nil {
		return nil, err
	}
	byID := map[string]ports.InfraEntry{}
	for _, rec := range recs {
		e := byID[rec.Infra.Resource.ID]
		e.PodID = rec.Infra.PodID
		name := max(e.Resource.Name, rec.Infra.Resource.Name)
		e.Resource = rec.Infra.Resource
		e.Resource.Name = name
		if rec.Timestamp.After(e.Last) {
			e.Last = rec.Timestamp.UTC()
		}
		byID[e.Resource.ID] = e
	}
	out := []ports.InfraEntry{}
	for _, e := range byID {
		if f.After == nil || ports.CompareInfra(e.Resource, *f.After) > 0 {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b ports.InfraEntry) int { return ports.CompareInfra(a.Resource, b.Resource) })
	return out[:min(len(out), f.Limit)], nil
}

func (r *TelemetryRepository) InfraOwners(ctx context.Context, owner string, f ports.InfraOwnerFilter) ([]ports.InfraOwner, error) {
	recs, err := r.infra(ctx, owner, f.From, f.To, func(rec ports.Record) bool {
		c := rec.Infra
		return c.OwnerID() != "" && anyOf(f.PodIDs, c.PodID) && anyOf(f.Scopes, c.Resource.Scope) && anyOf(f.Namespaces, c.Resource.Namespace)
	})
	if err != nil {
		return nil, err
	}
	latest := map[infra.Instance]ports.Record{}
	for _, rec := range recs {
		k := infra.Instance{PodID: rec.Infra.PodID, UID: rec.Infra.Instance}
		old, ok := latest[k]
		if !ok || rec.Timestamp.After(old.Timestamp) || (rec.Timestamp.Equal(old.Timestamp) && rec.Infra.OwnerID() > old.Infra.OwnerID()) {
			latest[k] = rec
		}
	}
	out := []ports.InfraOwner{}
	for k, rec := range latest {
		l, res := rec.Infra.Labels, rec.Infra.Resource
		out = append(out, ports.InfraOwner{Instance: k, Workload: infra.Resource{ID: l[infra.LabelOwnerID], Kind: infra.KindWorkload,
			WorkloadKind: l[infra.LabelOwnerKind], Scope: res.Scope, Namespace: res.Namespace, Name: l[infra.LabelOwnerName]}})
	}
	slices.SortFunc(out, func(a, b ports.InfraOwner) int {
		return cmp.Or(cmp.Compare(a.Instance.PodID, b.Instance.PodID), cmp.Compare(a.Instance.UID, b.Instance.UID))
	})
	return out[:min(len(out), f.Limit)], nil
}

func (r *TelemetryRepository) infraScan(ctx context.Context, owner string, s ports.InfraScan) ([]ports.Record, error) {
	ids, pods := map[string]bool{}, map[string]bool{}
	for _, v := range s.IDs {
		ids[v] = true
	}
	for _, v := range s.PodIDs {
		pods[v] = v != ""
	}
	return r.infra(ctx, owner, s.From, s.To, func(rec ports.Record) bool {
		return rec.Metric.State != apm.PointNoValue && (ids[rec.Infra.Resource.ID] || pods[rec.Infra.PodID]) && anyOf(s.Metrics, rec.Body)
	})
}

func (r *TelemetryRepository) InfraLoad(ctx context.Context, owner string, s ports.InfraScan) ([]ports.InfraLoad, error) {
	recs, err := r.infraScan(ctx, owner, s)
	if err != nil {
		return nil, err
	}
	byID := map[string]*ports.InfraLoad{}
	seen := map[string]bool{}
	for _, rec := range recs {
		c := rec.Infra
		l := byID[c.Resource.ID]
		if l == nil {
			l = &ports.InfraLoad{ID: c.Resource.ID, PodID: c.PodID}
			byID[l.ID] = l
		}
		l.Points++
		if k := c.StreamKey(rec.Body); !seen[k] {
			seen[k] = true
			l.Series++
		}
	}
	out := []ports.InfraLoad{}
	for _, l := range byID {
		out = append(out, *l)
	}
	slices.SortFunc(out, func(a, b ports.InfraLoad) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

func (r *TelemetryRepository) ScanInfra(ctx context.Context, owner string, s ports.InfraScan, visit func(infra.Point) error) error {
	recs, err := r.infraScan(ctx, owner, s)
	if err != nil {
		return err
	}
	type keyed struct {
		k string
		p infra.Point
	}
	pts := make([]keyed, len(recs))
	for i, rec := range recs {
		pts[i] = keyed{rec.Infra.StreamKey(rec.Body), ports.InfraPoint(rec)}
		pts[i].p.Time, pts[i].p.Start = pts[i].p.Time.UTC(), pts[i].p.Start.UTC()
	}
	slices.SortStableFunc(pts, func(a, b keyed) int { return cmp.Or(cmp.Compare(a.k, b.k), a.p.Time.Compare(b.p.Time)) })
	for _, p := range pts {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(p.p); err != nil {
			return err
		}
	}
	return nil
}
