package repocontract

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

// InfraBackend is a telemetry store that also serves infrastructure queries.
type InfraBackend interface {
	APMBackend
	ports.InfraStore
}

// InfraRecord builds a classified record for tests.
func InfraRecord(owner, metric string, resource, point map[string]string, start, at time.Time, v float64) ports.Record {
	class, ok := infra.Classify(metric, resource, point)
	if !ok {
		panic("unclassifiable test record " + metric)
	}
	class = class.Bind(owner)
	def, _ := infra.Lookup(metric)
	m := &ports.MetricData{SeriesID: class.StreamKey(metric), Type: apm.TypeGauge, Unit: def.Unit, State: apm.PointOK}
	if def.Counter {
		m.Type, m.Temporality, m.Monotonic, m.StartTime = apm.TypeSum, apm.Cumulative, true, start
	}
	return ports.Record{OwnerID: owner, Signal: "metric", Timestamp: at, Body: metric, MetricValue: v, HasMetricValue: true, Metric: m, Infra: &class}
}

// RunInfraStore exercises the behavior shared by infrastructure store adapters.
func RunInfraStore(t *testing.T, store InfraBackend) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second).Add(-123456789)
	run := strconv.FormatInt(time.Now().UnixNano(), 36)
	owner, other := uniqueID(t, "infra-a-"+run), uniqueID(t, "infra-b-"+run)
	from, to, boot := now.Add(-10*time.Minute), now, now.Add(-time.Hour)
	ago := func(s int) time.Time { return now.Add(-time.Duration(s) * time.Second) }
	pod := func(name, uid string, extra ...string) map[string]string {
		m := map[string]string{"k8s.cluster.name": "c1", "k8s.namespace.name": "shop", "k8s.pod.name": name, "k8s.pod.uid": uid}
		for i := 0; i < len(extra); i += 2 {
			m[extra[i]] = extra[i+1]
		}
		return m
	}
	odd := `h'o\st),('x`
	host := map[string]string{"host.name": odd, "deployment.environment.name": "dev"}
	cpu := func(state string) map[string]string { return map[string]string{"state": state} }

	h1 := InfraRecord(owner, "system.cpu.time", host, cpu("user"), boot, ago(60), 10)
	h2 := InfraRecord(owner, "system.cpu.time", host, cpu("user"), boot, now, 20)
	h3 := InfraRecord(owner, "system.cpu.time", host, cpu("idle"), boot, now, 30)
	h4 := InfraRecord(owner, "system.memory.limit", host, nil, time.Time{}, now, 100)
	h4.ServiceName = "collector"
	skipped := InfraRecord(owner, "system.memory.limit", host, nil, time.Time{}, ago(5), 0)
	skipped.Metric.State = apm.PointNoValue
	bad := InfraRecord(owner, "system.cpu.logical.count", host, nil, time.Time{}, now, 0)
	bad.HasMetricValue, bad.Metric.State = false, apm.PointInvalid
	old := InfraRecord(owner, "system.memory.limit", map[string]string{"host.name": "old"}, nil, time.Time{}, ago(3600), 1)
	o1 := InfraRecord(owner, "heimdall.pod.info", pod("web-1", "u1", "k8s.deployment.name", "first"), nil, time.Time{}, ago(60), 1)
	o2 := InfraRecord(owner, "heimdall.pod.info", pod("web-1", "u1", "k8s.deployment.name", "web"), nil, time.Time{}, now, 1)
	p1 := InfraRecord(owner, "k8s.pod.cpu.time", pod("web-1", "u1"), nil, boot, now, 5)
	c1 := InfraRecord(owner, "container.memory.working_set", pod("web-1", "u1", "k8s.container.name", "app"), nil, time.Time{}, now, 7)
	w1 := InfraRecord(owner, "k8s.deployment.desired", map[string]string{"k8s.cluster.name": "c1", "k8s.namespace.name": "shop", "k8s.deployment.name": "web"}, nil, time.Time{}, now, 2)
	plain := ports.Record{OwnerID: owner, Signal: "metric", ServiceName: "api", Timestamp: now, Body: "system.memory.limit", MetricValue: 1, HasMetricValue: true,
		Metric: &ports.MetricData{SeriesID: "plain", Type: apm.TypeGauge, State: apm.PointOK}}
	anon := ports.Record{OwnerID: owner, Signal: "log", Timestamp: now, Body: "x"}
	if err := store.WriteBatch(ctx, []ports.Record{h2, h3, h1, h4, skipped, bad, old, o2, o1, p1, c1, w1, plain, anon}); err != nil {
		t.Fatal(err)
	}
	foreign := InfraRecord(other, "system.memory.limit", host, nil, time.Time{}, now, 999)
	if err := store.Write(ctx, foreign); err != nil {
		t.Fatal(err)
	}
	hostID, podID, ctrID, wlID := h1.Infra.Resource.ID, p1.Infra.Resource.ID, c1.Infra.Resource.ID, w1.Infra.Resource.ID

	list := func(t *testing.T, who string, f ports.InfraFilter) []ports.InfraEntry {
		t.Helper()
		f.From, f.To = from, to
		if f.Limit == 0 {
			f.Limit = 50
		}
		got, err := store.InfraResources(ctx, who, f)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	scan := func(t *testing.T, who string, sc ports.InfraScan) []infra.Point {
		t.Helper()
		sc.From, sc.To = from, to
		var out []infra.Point
		if err := store.ScanInfra(ctx, who, sc, func(p infra.Point) error { out = append(out, p); return nil }); err != nil {
			t.Fatal(err)
		}
		return out
	}

	t.Run("inventory", func(t *testing.T) {
		got := list(t, owner, ports.InfraFilter{})
		want := []ports.InfraEntry{
			{Resource: c1.Infra.Resource, PodID: podID, Last: now}, {Resource: h1.Infra.Resource, Last: now},
			{Resource: p1.Infra.Resource, PodID: podID, Last: now}, {Resource: w1.Infra.Resource, Last: now},
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v\nwant %#v", got, want)
		}
		if g := list(t, owner, ports.InfraFilter{Limit: 2}); !reflect.DeepEqual(g, want[:2]) {
			t.Fatalf("page %#v", g)
		}
		if g := list(t, owner, ports.InfraFilter{After: &want[1].Resource}); !reflect.DeepEqual(g, want[2:]) {
			t.Fatalf("after %#v", g)
		}
		for name, c := range map[string]struct {
			f ports.InfraFilter
			n int
		}{"kind": {ports.InfraFilter{Kind: infra.KindPod}, 1}, "scope": {ports.InfraFilter{Scope: "c1"}, 3},
			"ns": {ports.InfraFilter{Namespace: "none"}, 0}, "ids": {ports.InfraFilter{IDs: []string{hostID}}, 1},
			"pods": {ports.InfraFilter{PodIDs: []string{podID}}, 2}} {
			if g := list(t, owner, c.f); len(g) != c.n {
				t.Fatalf("%s: %#v", name, g)
			}
		}
	})
	t.Run("owners", func(t *testing.T) {
		want := []ports.InfraOwner{{Instance: infra.Instance{PodID: podID, UID: "u1"}, Workload: w1.Infra.Resource}}
		for _, f := range []ports.InfraOwnerFilter{{PodIDs: []string{podID}}, {Scopes: []string{"c1"}, Namespaces: []string{"shop"}}} {
			f.From, f.To, f.Limit = from, to, 10
			got, err := store.InfraOwners(ctx, owner, f)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v err=%v", got, err)
			}
		}
	})
	t.Run("scan and load", func(t *testing.T) {
		sc := ports.InfraScan{From: from, To: to, IDs: []string{hostID, ctrID}, PodIDs: []string{podID}}
		load, err := store.InfraLoad(ctx, owner, sc)
		if err != nil {
			t.Fatal(err)
		}
		byID := map[string]ports.InfraLoad{}
		for _, l := range load {
			byID[l.ID] = l
		}
		want := map[string]ports.InfraLoad{hostID: {ID: hostID, Points: 5, Series: 4}, podID: {ID: podID, PodID: podID, Points: 3, Series: 2},
			ctrID: {ID: ctrID, PodID: podID, Points: 1, Series: 1}}
		if len(load) != 3 || !reflect.DeepEqual(byID, want) {
			t.Fatalf("load %#v", load)
		}
		pts := scan(t, owner, sc)
		if len(pts) != 9 {
			t.Fatalf("points %d", len(pts))
		}
		done, prev := map[string]bool{}, ""
		var prevAt time.Time
		for _, p := range pts {
			k := p.Class.StreamKey(p.Metric)
			if k != prev {
				if done[k] {
					t.Fatal("stream split")
				}
				done[k] = true
			} else if p.Time.Before(prevAt) {
				t.Fatal("out of order")
			}
			prev, prevAt = k, p.Time
		}
		one := scan(t, owner, ports.InfraScan{IDs: []string{podID}, Metrics: []string{"k8s.pod.cpu.time"}})
		exp := ports.InfraPoint(p1)
		if len(one) != 1 || !maps.Equal(one[0].Class.Labels, exp.Class.Labels) || one[0].Class.Resource != exp.Class.Resource ||
			one[0].Class.Instance != "u1" || one[0].Class.PodID != podID {
			t.Fatalf("point %#v", one)
		}
		one[0].Class, exp.Class = infra.Class{}, infra.Class{}
		if !reflect.DeepEqual(one[0], exp) {
			t.Fatalf("got %#v want %#v", one[0], exp)
		}
		if d := scan(t, owner, ports.InfraScan{IDs: []string{hostID}, Metrics: []string{"system.cpu.time"}}); len(d) != 3 || d[0].Class.Labels["state"] == "" {
			t.Fatalf("dimensions %#v", d)
		}
		g := scan(t, owner, ports.InfraScan{IDs: []string{hostID}, Metrics: []string{"system.cpu.logical.count", "system.memory.limit"}})
		if len(g) != 2 {
			t.Fatalf("%#v", g)
		}
		for _, p := range g {
			if !p.Start.IsZero() || p.Invalid != (p.Metric == "system.cpu.logical.count") {
				t.Fatalf("%#v", p)
			}
		}
		if g := scan(t, owner, ports.InfraScan{}); len(g) != 0 {
			t.Fatal("empty scan returned points")
		}
		stop := errors.New("stop")
		if err := store.ScanInfra(ctx, owner, sc, func(infra.Point) error { return stop }); !errors.Is(err, stop) {
			t.Fatalf("visit error %v", err)
		}
	})
	t.Run("long id lists", func(t *testing.T) {
		ids, pods := []string{hostID, ctrID}, []string{podID}
		for i := range 1500 {
			ids = append(ids, fmt.Sprintf("%064x", i))
			pods = append(pods, fmt.Sprintf("%064x", i+5000))
		}
		sc := ports.InfraScan{From: from, To: to, IDs: ids, PodIDs: pods}
		if g := scan(t, owner, sc); len(g) != 9 {
			t.Fatalf("points %d", len(g))
		}
		if l, err := store.InfraLoad(ctx, owner, sc); err != nil || len(l) != 3 {
			t.Fatalf("load %#v %v", l, err)
		}
		if g := list(t, owner, ports.InfraFilter{PodIDs: pods}); len(g) != 2 {
			t.Fatalf("list %#v", g)
		}
		if g, err := store.InfraOwners(ctx, owner, ports.InfraOwnerFilter{From: from, To: to, PodIDs: pods, Limit: 5}); err != nil || len(g) != 1 {
			t.Fatalf("owners %#v %v", g, err)
		}
	})
	t.Run("isolation", func(t *testing.T) {
		if g := list(t, other, ports.InfraFilter{IDs: []string{hostID, wlID}}); len(g) != 0 {
			t.Fatalf("%#v", g)
		}
		if g := list(t, other, ports.InfraFilter{}); len(g) != 1 || g[0].Resource.ID != foreign.Infra.Resource.ID {
			t.Fatalf("%#v", g)
		}
		sc := ports.InfraScan{From: from, To: to, IDs: []string{hostID}, PodIDs: []string{podID}}
		if g := scan(t, other, sc); len(g) != 0 {
			t.Fatalf("%#v", g)
		}
		if l, err := store.InfraLoad(ctx, other, sc); err != nil || len(l) != 0 {
			t.Fatalf("%#v %v", l, err)
		}
		if g, err := store.InfraOwners(ctx, other, ports.InfraOwnerFilter{From: from, To: to, Limit: 5}); err != nil || len(g) != 0 {
			t.Fatalf("%#v %v", g, err)
		}
	})
	t.Run("apm exclusion", func(t *testing.T) {
		svcs, err := store.ListServices(ctx, owner, from, to, apm.Service{}, 10)
		if err != nil || len(svcs) != 1 || svcs[0].Name != "api" {
			t.Fatalf("%#v %v", svcs, err)
		}
		if n, err := store.CountUnidentified(ctx, owner, from, to); err != nil || n != 1 {
			t.Fatalf("unidentified %d %v", n, err)
		}
		if ok, err := store.ServiceExists(ctx, owner, apm.Service{Name: "collector"}); err != nil || ok {
			t.Fatalf("exists %v %v", ok, err)
		}
	})
	t.Run("refusals", func(t *testing.T) {
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		for _, c := range []struct {
			ctx context.Context
			who string
		}{{ctx, ""}, {cancelled, owner}} {
			sc := ports.InfraScan{From: from, To: to, IDs: []string{hostID}}
			_, e1 := store.InfraResources(c.ctx, c.who, ports.InfraFilter{From: from, To: to, Limit: 5})
			_, e2 := store.InfraOwners(c.ctx, c.who, ports.InfraOwnerFilter{From: from, To: to, Limit: 5})
			_, e3 := store.InfraLoad(c.ctx, c.who, sc)
			e4 := store.ScanInfra(c.ctx, c.who, sc, func(infra.Point) error { return nil })
			for i, err := range []error{e1, e2, e3, e4} {
				if err == nil {
					t.Fatalf("call %d accepted", i)
				}
			}
		}
	})
}
