package ports

import (
	"cmp"
	"context"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

// InfraEntry is a resource seen in a range.
type InfraEntry struct {
	Resource infra.Resource
	PodID    string
	Last     time.Time
}

// InfraFilter selects resources with points in [From, To]. Empty fields match all.
type InfraFilter struct {
	From, To         time.Time
	Kind             infra.Kind
	Scope, Namespace string
	IDs, PodIDs      []string
	After            *infra.Resource
	Limit            int
}

// CompareInfra orders resources by kind, scope, namespace, name and id.
func CompareInfra(a, b infra.Resource) int {
	return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Scope, b.Scope), cmp.Compare(a.Namespace, b.Namespace),
		cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
}

// InfraOwner is the latest workload reported for a pod instance.
type InfraOwner struct {
	Instance infra.Instance
	Workload infra.Resource
}

// InfraOwnerFilter selects ownership reported in [From, To] for pods or for
// workloads of the given scopes and namespaces.
type InfraOwnerFilter struct {
	From, To           time.Time
	PodIDs             []string
	Scopes, Namespaces []string
	Limit              int
}

// InfraScan selects points in [From, To] of the given resources or of the
// given pods and their containers. Empty Metrics selects all.
type InfraScan struct {
	From, To    time.Time
	IDs, PodIDs []string
	Metrics     []string
}

// InfraLoad is the size of a scan for one resource.
type InfraLoad struct {
	ID, PodID      string
	Points, Series int
}

// InfraStore reads owner-scoped infrastructure telemetry.
type InfraStore interface {
	InfraResources(ctx context.Context, ownerID string, f InfraFilter) ([]InfraEntry, error)
	// InfraOwners returns one owner per pod instance, ordered by pod and uid.
	InfraOwners(ctx context.Context, ownerID string, f InfraOwnerFilter) ([]InfraOwner, error)
	InfraLoad(ctx context.Context, ownerID string, s InfraScan) ([]InfraLoad, error)
	// ScanInfra visits points with those of one stream together, in time order.
	// Points carry only the stream labels, and their maps must not be modified.
	ScanInfra(ctx context.Context, ownerID string, s InfraScan, visit func(infra.Point) error) error
}

var streamLabels = infra.StreamLabels()

// InfraPoint converts a classified record. Only the labels that distinguish
// streams are kept; ownership is read through InfraOwners.
func InfraPoint(rec Record) infra.Point {
	m, c := rec.Metric, *rec.Infra
	c.Labels = map[string]string{}
	for _, k := range streamLabels {
		if v := rec.Infra.Labels[k]; v != "" {
			c.Labels[k] = v
		}
	}
	return infra.Point{Class: c, Metric: rec.Body, Type: m.Type, Temporality: string(m.Temporality), Monotonic: m.Monotonic,
		Unit: m.Unit, Start: m.StartTime, Time: rec.Timestamp, Value: rec.MetricValue,
		Invalid: m.State == apm.PointInvalid || !rec.HasMetricValue}
}
