package infraprofile

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

type recording struct {
	*memory.TelemetryRepository
	recs []ports.Record
}

func (r *recording) WriteBatch(ctx context.Context, recs []ports.Record) error {
	r.recs = append(r.recs, recs...)
	return r.TelemetryRepository.WriteBatch(ctx, recs)
}

func attrMap(kv []*commonv1.KeyValue) map[string]string {
	m := map[string]string{}
	for _, a := range kv {
		m[a.Key] = a.Value.GetStringValue()
	}
	return m
}

// ingest sends recordings through the real decoder. Each recording is shifted
// so that all of them end at the same instant.
func ingest(t *testing.T, names ...string) (*recording, time.Time) {
	t.Helper()
	end := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	store := &recording{TelemetryRepository: memory.NewTelemetryRepository()}
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "o", Name: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	h := otlp.NewHTTPServer(usecases.NewTelemetryIngest(creds, store)).Handler()
	for _, n := range names {
		raw, err := os.ReadFile("testdata/" + n + ".otlp.json")
		if err != nil {
			t.Fatal(err)
		}
		req := &colmetrics.ExportMetricsServiceRequest{}
		if err := protojson.Unmarshal(raw, req); err != nil {
			t.Fatal(err)
		}
		var pts []*metricsv1.NumberDataPoint
		var last uint64
		for _, rm := range req.ResourceMetrics {
			res := attrMap(rm.Resource.Attributes)
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					d, ok := infra.Lookup(m.Name)
					if !ok || d.Unit != m.Unit || d.Counter != m.GetSum().GetIsMonotonic() {
						t.Errorf("%s: %s unit %q", n, m.Name, m.Unit)
					}
					for _, p := range append(m.GetGauge().GetDataPoints(), m.GetSum().GetDataPoints()...) {
						c, ok := infra.Classify(m.Name, res, attrMap(p.Attributes))
						if !ok || c.Problem() != "" || len(p.Attributes) > len(d.Dims) {
							t.Errorf("%s: unusable %s %v", n, m.Name, p.Attributes)
						}
						pts = append(pts, p)
						last = max(last, p.TimeUnixNano)
					}
				}
			}
		}
		shift := end.UnixNano() - int64(last)
		for _, p := range pts {
			p.TimeUnixNano = uint64(int64(p.TimeUnixNano) + shift)
			if p.StartTimeUnixNano != 0 {
				p.StartTimeUnixNano = uint64(int64(p.StartTimeUnixNano) + shift)
			}
		}
		body, _ := protojson.Marshal(req)
		r := httptest.NewRequest("POST", "/v1/metrics", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+issued.Token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", n, w.Code, w.Body)
		}
	}
	if len(store.recs) == 0 {
		t.Fatal("nothing stored")
	}
	for _, r := range store.recs {
		if r.Infra == nil || r.ServiceName != "" {
			t.Fatalf("unclassified %s", r.Body)
		}
	}
	return store, end
}

type view struct {
	t   *testing.T
	uc  *usecases.InfraQuery
	win usecases.APMRange
	ids map[string]string
}

func query(t *testing.T, names ...string) view {
	s, end := ingest(t, names...)
	v := view{t, usecases.NewInfraQuery(s).WithClock(func() time.Time { return end }), usecases.APMRange{From: end.Add(-5 * time.Minute), To: end}, map[string]string{}}
	for _, r := range s.recs {
		k := string(r.Infra.Resource.Kind) + "/" + r.Infra.Resource.Name
		if r.Infra.Resource.Kind == infra.KindContainer {
			k += "@" + r.Infra.Labels[infra.LabelPodName]
		}
		v.ids[k] = r.Infra.Resource.ID
	}
	return v
}

func (v view) get(k string) usecases.InfraDetail {
	v.t.Helper()
	d, err := v.uc.Detail(context.Background(), "o", v.ids[k], v.win, 0)
	if err != nil {
		v.t.Fatalf("%s: %v", k, err)
	}
	return d
}

func (v view) want(k string, want map[string]float64) usecases.InfraDetail {
	v.t.Helper()
	d := v.get(k)
	for n, w := range want {
		if m := d.Result.Current[n]; (m.Status != infra.OK && m.Status != infra.Partial) || m.Value != w {
			v.t.Errorf("%s %s = %+v, want %v", k, n, m, w)
		}
	}
	return d
}

func TestRecordedClusterAndKubelet(t *testing.T) {
	v := query(t, "cluster", "kubelet")
	const web = "web-7d9f8c6b5-x2k4p"
	if _, ok := v.ids["pod/hidden"]; ok {
		t.Error("namespace filter leaked")
	}
	v.want("container/app@"+web, map[string]float64{"cpu.usage": 0, "cpu.request": 0.25, "cpu.limit": 0.5, "memory.usage": 256 << 20,
		"memory.request": 128 << 20, "memory.limit": 512 << 20, "memory.utilization": 0.5, "restarts.total": 3, "ready": 1, "filesystem.usage": 1 << 20})
	v.want("pod/"+web, map[string]float64{"phase": 2, "memory.usage": 257 << 20, "filesystem.usage": 2 << 20, "network.receive": 0})
	w := v.want("workload/web", map[string]float64{"replicas.desired": 3, "replicas.available": 2, "replicas.missing": 1, "cpu.limit": 0.5, "memory.usage": 257 << 20})
	if w.Resource.WorkloadKind != "deployment" || len(w.Children) != 1 {
		t.Errorf("%+v", w)
	}
	for pod, c := range map[string]struct {
		phase       float64
		kind, owner string
	}{"db-0": {2, "statefulset", "db"}, "agent-abcde": {1, "daemonset", "agent"}, "solo-7d9f8c6b5-qwert": {4, "replicaset", "standalone"}, "job-1": {3, "", ""}} {
		d := v.want("pod/"+pod, map[string]float64{"phase": c.phase})
		if c.owner == "" {
			if d.Parent != nil {
				t.Errorf("%s has a parent", pod)
			}
			continue
		}
		if d.Parent == nil || d.Parent.WorkloadKind != c.kind || d.Parent.Name != c.owner {
			t.Errorf("%s parent %+v", pod, d.Parent)
		}
		v.want("workload/"+c.owner, map[string]float64{"replicas.desired": 3, "replicas.available": 2})
	}
	v.want("node/node-a", map[string]float64{"cpu.limit": 4, "memory.limit": 8 << 30, "memory.usage": 2 << 30, "memory.utilization": 0.25,
		"ready": 1, "filesystem.utilization": 0.25})
	v.want("node/node-b", map[string]float64{"ready": 0})
	if m := v.get("node/node-c").Result.Current["ready"]; m.Status != infra.Unknown {
		t.Errorf("%+v", m)
	}
}

func TestRecordedHost(t *testing.T) {
	d := query(t, "host").get("host/host-fixture")
	for _, n := range []string{"cpu.usage", "cpu.capacity", "cpu.utilization", "load.1m", "memory.usage", "memory.capacity", "memory.utilization"} {
		if m := d.Result.Current[n]; m.Status != infra.OK {
			t.Errorf("%s %+v", n, m)
		}
	}
	seen := map[string]bool{}
	for _, b := range d.Result.Breakdowns {
		seen[b.Dimension] = true
		for n, m := range b.Current {
			if m.Status != infra.OK {
				t.Errorf("%s %s %+v", b.Name, n, m)
			}
		}
	}
	if len(seen) != 3 {
		t.Errorf("breakdowns %v", seen)
	}
}
