package usecases

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/infra"
)

var infraNow = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

type infraFixture struct {
	owner string
	recs  []ports.Record
}

func iago(s int) time.Time { return infraNow.Add(-time.Duration(s) * time.Second) }

func (f *infraFixture) add(metric string, res map[string]string, start, at time.Time, v float64) string {
	r := repocontract.InfraRecord(f.owner, metric, res, nil, start, at, v)
	f.recs = append(f.recs, r)
	return r.Infra.Resource.ID
}

func kres(kv ...string) map[string]string {
	m := map[string]string{"k8s.cluster.name": "demo", "k8s.namespace.name": "shop"}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

// pod reports a pod of workload web every 30 s between from and to seconds ago.
func (f *infraFixture) pod(name, uid string, cores float64, from, to int) (string, string) {
	p := kres("k8s.pod.name", name, "k8s.pod.uid", uid)
	info := maps.Clone(p)
	info["k8s.deployment.name"] = "web"
	c := maps.Clone(p)
	c["k8s.container.name"] = "app"
	var pid, cid string
	for s := from; s >= to; s -= 30 {
		pid = f.add("heimdall.pod.info", info, time.Time{}, iago(s), 1)
		f.add("k8s.pod.phase", p, time.Time{}, iago(s), 2)
		f.add("k8s.pod.cpu.time", p, iago(7200), iago(s), 100+cores*float64(from-s))
		cid = f.add("k8s.container.cpu_limit", c, time.Time{}, iago(s), 1)
	}
	return pid, cid
}

func (f *infraFixture) workload() string {
	w := kres("k8s.deployment.name", "web")
	var id string
	for s := 600; s >= 0; s -= 30 {
		id = f.add("k8s.deployment.desired", w, time.Time{}, iago(s), 3)
		f.add("k8s.deployment.available", w, time.Time{}, iago(s), 2)
	}
	return id
}

func (f *infraFixture) store(t *testing.T) *memory.TelemetryRepository {
	t.Helper()
	s := memory.NewTelemetryRepository()
	if err := s.WriteBatch(context.Background(), f.recs); err != nil {
		t.Fatal(err)
	}
	return s
}

func infraUC(s ports.InfraStore) *InfraQuery {
	return NewInfraQuery(s).WithClock(func() time.Time { return infraNow })
}

var infraWin = APMRange{From: iago(600), To: infraNow}

func wantVal(t *testing.T, m infra.Measurement, v float64, unit string) {
	t.Helper()
	if m.Status != infra.OK || m.Value != v || m.Unit != unit {
		t.Fatalf("got %+v want %v %s", m, v, unit)
	}
}

func TestInfraQueryContainer(t *testing.T) {
	f := &infraFixture{owner: "a"}
	c := kres("k8s.pod.name", "p", "k8s.pod.uid", "u", "k8s.container.name", "app")
	f.add("container.cpu.time", c, iago(3600), iago(60), 100)
	id := f.add("container.cpu.time", c, iago(3600), iago(0), 115)
	f.add("k8s.container.cpu_limit", c, time.Time{}, iago(0), 0.5)
	f.add("container.memory.working_set", c, time.Time{}, iago(0), 256<<20)
	f.add("k8s.container.memory_limit", c, time.Time{}, iago(0), 512<<20)
	uc := infraUC(f.store(t))
	d, err := uc.Detail(context.Background(), "a", id, infraWin, 0)
	if err != nil {
		t.Fatal(err)
	}
	cur := d.Result.Current
	wantVal(t, cur["cpu.usage"], 0.25, "cores")
	wantVal(t, cur["cpu.utilization"], 0.5, "ratio")
	wantVal(t, cur["memory.usage"], 268435456, "bytes")
	wantVal(t, cur["memory.utilization"], 0.5, "ratio")
	if d.Parent != nil || !d.Fresh || len(d.Result.Series) == 0 {
		t.Fatalf("%+v", d)
	}
	// A window ending in the future is evaluated at now.
	d2, err := uc.Detail(context.Background(), "a", id, APMRange{From: iago(600), To: infraNow.Add(time.Hour)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantVal(t, d2.Result.Current["cpu.usage"], 0.25, "cores")
}

func TestInfraQueryWorkloadHierarchy(t *testing.T) {
	f := &infraFixture{owner: "a"}
	w := f.workload()
	p1, c1 := f.pod("web-1", "u1", 0.25, 600, 0)
	f.pod("web-2", "u2", 0.5, 600, 0)
	uc := infraUC(f.store(t))
	ctx := context.Background()
	d, err := uc.Detail(ctx, "a", w, infraWin, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	wantVal(t, d.Result.Current["replicas.desired"], 3, "count")
	wantVal(t, d.Result.Current["replicas.available"], 2, "count")
	wantVal(t, d.Result.Current["cpu.usage"], 0.75, "cores")
	if len(d.Children) != 2 || d.Children[0].Resource.ID != p1 {
		t.Fatalf("%+v", d.Children)
	}
	wantVal(t, d.Children[0].Summary["cpu.usage"], 0.25, "cores")
	pd, _ := uc.Detail(ctx, "a", p1, infraWin, 0)
	cd, _ := uc.Detail(ctx, "a", c1, infraWin, 0)
	if pd.Parent == nil || pd.Parent.ID != w || len(pd.Children) != 1 || cd.Parent == nil || cd.Parent.ID != p1 {
		t.Fatalf("parents %+v %+v", pd.Parent, cd.Parent)
	}
	l, err := uc.List(ctx, "a", InfraListRequest{Range: infraWin, Kind: infra.KindWorkload})
	if err != nil || len(l.Items) != 1 {
		t.Fatalf("%+v %v", l, err)
	}
	wantVal(t, l.Items[0].Summary["cpu.usage"], 0.75, "cores")
	uc.WithLimits(InfraLimits{Children: 1})
	if d, _ := uc.Detail(ctx, "a", w, infraWin, 0); len(d.Children) != 1 || !d.ChildrenTruncated {
		t.Fatal("children not truncated")
	}
}

func TestInfraQueryLifecycle(t *testing.T) {
	f := &infraFixture{owner: "a"}
	w := f.workload()
	for i := range f.recs {
		f.recs[i].MetricValue = 2
	}
	a, _ := f.pod("db-0", "u1", 0.25, 600, 300)
	b, _ := f.pod("db-0", "u2", 0.25, 300, 0)
	c, _ := f.pod("web-x", "u3", 0.5, 600, 300)
	e, _ := f.pod("web-y", "u4", 0.5, 300, 0)
	if a != b || c == e {
		t.Fatal("identity")
	}
	uc := infraUC(f.store(t))
	ctx := context.Background()
	d, err := uc.Detail(ctx, "a", a, infraWin, time.Minute)
	if err != nil || len(d.Result.Events) != 1 || d.Result.Events[0].Type != infra.EventInstance || d.Result.Events[0].Instance != "u2" {
		t.Fatalf("%+v %v", d.Result.Events, err)
	}
	wd, err := uc.Detail(ctx, "a", w, infraWin, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range wd.Result.Series[0].Points {
		if m.Status != infra.OK || m.Value != 0.75 {
			t.Fatalf("step %d %+v", i, m)
		}
	}
}

func TestInfraQueryIgnoresDuplicatesAndOrder(t *testing.T) {
	f := &infraFixture{owner: "a"}
	w := f.workload()
	f.pod("web-1", "u1", 0.25, 600, 0)
	ctx := context.Background()
	want, _ := infraUC(f.store(t)).Detail(ctx, "a", w, infraWin, time.Minute)
	f.recs = append(f.recs, f.recs...)
	slices.Reverse(f.recs)
	got, err := infraUC(f.store(t)).Detail(ctx, "a", w, infraWin, time.Minute)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("differs %v", err)
	}
}

func TestInfraQueryStaleItems(t *testing.T) {
	f := &infraFixture{owner: "a"}
	node := func(n string) map[string]string {
		return map[string]string{"k8s.cluster.name": "c", "k8s.node.name": n}
	}
	id := f.add("k8s.node.memory.working_set", node("a"), time.Time{}, iago(360), 42)
	f.add("k8s.node.memory.working_set", node("b"), time.Time{}, iago(1800), 42)
	uc := infraUC(f.store(t))
	win := APMRange{From: iago(3600), To: infraNow}
	d, err := uc.Detail(context.Background(), "a", id, win, 0)
	m := d.Result.Current["memory.usage"]
	if err != nil || d.Fresh || m.Status != infra.Stale || *m.LastValue != 42 || !m.ObservedAt.Equal(iago(360)) {
		t.Fatalf("%+v %v", m, err)
	}
	l, err := uc.List(context.Background(), "a", InfraListRequest{Range: win})
	if err != nil || len(l.Items) != 2 {
		t.Fatal(err)
	}
	for _, it := range l.Items {
		for n, m := range it.Summary {
			if it.Fresh || m.Status != infra.Stale || m.Unit == "" {
				t.Fatalf("%s %+v", n, m)
			}
		}
	}
	if *l.Items[0].Summary["memory.usage"].LastValue != 42 || l.Items[1].Summary["memory.usage"].LastValue != nil {
		t.Fatal("last values")
	}
}

func TestInfraQueryIsolationAndValidation(t *testing.T) {
	f := &infraFixture{owner: "a"}
	id := f.add("system.memory.limit", map[string]string{"host.name": "h1"}, time.Time{}, iago(0), 1)
	f.add("system.memory.limit", map[string]string{"host.name": "h2"}, time.Time{}, iago(0), 1)
	f.owner = "b"
	f.add("system.memory.limit", map[string]string{"host.name": "h1"}, time.Time{}, iago(0), 9)
	uc := infraUC(f.store(t)).WithLimits(InfraLimits{Page: 1})
	ctx := context.Background()
	_, foreign := uc.Detail(ctx, "b", id, infraWin, 0)
	_, missing := uc.Detail(ctx, "b", strings.Repeat("0", 64), infraWin, 0)
	if !errors.Is(foreign, ports.ErrNotFound) || foreign != missing {
		t.Fatalf("%v %v", foreign, missing)
	}
	l, err := uc.List(ctx, "a", InfraListRequest{Range: infraWin})
	if err != nil || l.NextCursor == "" {
		t.Fatal(err)
	}
	if n, err := uc.List(ctx, "a", InfraListRequest{Range: infraWin, Cursor: l.NextCursor}); err != nil || len(n.Items) != 1 || n.Items[0].Resource.Name != "h2" || n.NextCursor != "" {
		t.Fatalf("%+v %v", n, err)
	}
	for _, c := range []struct {
		o string
		r InfraListRequest
	}{{"b", InfraListRequest{Range: infraWin, Cursor: l.NextCursor}}, {"a", InfraListRequest{Range: infraWin, Cursor: l.NextCursor, Kind: "host"}},
		{"a", InfraListRequest{Range: infraWin, Cursor: "!!"}}, {"a", InfraListRequest{Range: infraWin, Kind: "vm"}},
		{"a", InfraListRequest{Range: infraWin, Scope: strings.Repeat("s", 254)}}, {"a", InfraListRequest{Range: infraWin, Namespace: "a\nb"}},
		{"", InfraListRequest{Range: infraWin}}, {"a", InfraListRequest{Range: APMRange{From: iago(90000), To: infraNow}}}} {
		if _, err := uc.List(ctx, c.o, c.r); !errors.Is(err, ErrInfraInvalid) {
			t.Fatalf("%+v %v", c, err)
		}
	}
	if _, err := uc.Detail(ctx, "a", "nope", infraWin, 0); !errors.Is(err, ErrInfraInvalid) {
		t.Fatal(err)
	}
	if _, err := uc.Detail(ctx, "a", id, infraWin, time.Second); !errors.Is(err, ErrInfraInvalid) {
		t.Fatal(err)
	}
}

type infraStub struct {
	ports.InfraStore
	noLoad  bool
	fail    error
	entered chan struct{}
}

func (s *infraStub) InfraLoad(ctx context.Context, o string, sc ports.InfraScan) ([]ports.InfraLoad, error) {
	if s.noLoad {
		return nil, nil
	}
	return s.InfraStore.InfraLoad(ctx, o, sc)
}

func (s *infraStub) ScanInfra(ctx context.Context, o string, sc ports.InfraScan, v func(infra.Point) error) error {
	if s.entered != nil {
		s.entered <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	}
	if err := s.InfraStore.ScanInfra(ctx, o, sc, v); err != nil {
		return err
	}
	return s.fail
}

func TestInfraQueryLimits(t *testing.T) {
	f := &infraFixture{owner: "a"}
	var id string
	for i := range 2 {
		h := map[string]string{"host.name": fmt.Sprint("h", i)}
		id = f.add("system.memory.limit", h, time.Time{}, iago(30), 1)
		f.add("system.cpu.logical.count", h, time.Time{}, iago(0), 1)
	}
	store := f.store(t)
	ctx := context.Background()
	for _, l := range []InfraLimits{{MaxPoints: 1}, {MaxSeries: 1}} {
		for _, lie := range []bool{false, true} {
			if _, err := infraUC(&infraStub{InfraStore: store, noLoad: lie}).WithLimits(l).Detail(ctx, "a", id, infraWin, 0); !errors.Is(err, ErrInfraTooBroad) {
				t.Fatalf("%+v %v", l, err)
			}
		}
	}
	list, err := infraUC(store).WithLimits(InfraLimits{MaxPoints: 3}).List(ctx, "a", InfraListRequest{Range: infraWin})
	if err != nil || list.Items[0].Summary["memory.usage"].Reason == infra.ReasonTooBroad || list.Items[1].Summary["memory.usage"].Reason != infra.ReasonTooBroad {
		t.Fatalf("%+v %v", list, err)
	}
	boom := errors.New("boom")
	if _, err := infraUC(&infraStub{InfraStore: store, fail: boom}).Detail(ctx, "a", id, infraWin, 0); !errors.Is(err, boom) {
		t.Fatal(err)
	}

	stub := &infraStub{InfraStore: store, entered: make(chan struct{}, 4)}
	uc := infraUC(stub).WithLimits(InfraLimits{Timeout: 300 * time.Millisecond})
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if _, err := uc.Detail(ctx, "a", id, infraWin, 0); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("err=%v", err)
			}
		})
	}
	for range 4 {
		<-stub.entered
	}
	if _, err := uc.List(ctx, "a", InfraListRequest{Range: infraWin}); !errors.Is(err, ErrInfraBusy) {
		t.Fatalf("fifth: %v", err)
	}
	wg.Wait()
	stub.entered = nil
	if _, err := uc.Detail(ctx, "a", id, infraWin, 0); err != nil {
		t.Fatalf("slot leaked: %v", err)
	}
}

func TestInfraQueryTruncatesEvents(t *testing.T) {
	f := &infraFixture{owner: "a"}
	c := kres("k8s.pod.name", "p", "k8s.pod.uid", "u", "k8s.container.name", "app")
	f.add("container.cpu.time", c, iago(3600), iago(500), 100)
	var id string
	for _, s := range []int{400, 300, 200} {
		id = f.add("container.cpu.time", c, iago(s), iago(s-60), 10)
	}
	uc := infraUC(f.store(t)).WithLimits(InfraLimits{Events: 3})
	d, err := uc.Detail(context.Background(), "a", id, infraWin, 0)
	if err != nil || len(d.Result.Events) != 3 || d.EventsTruncated {
		t.Fatalf("%+v %v %v", d.Result.Events, d.EventsTruncated, err)
	}
	uc.WithLimits(InfraLimits{Events: 2})
	d, err = uc.Detail(context.Background(), "a", id, infraWin, 0)
	if err != nil || len(d.Result.Events) != 2 || !d.EventsTruncated {
		t.Fatalf("%+v %v %v", d.Result.Events, d.EventsTruncated, err)
	}
	// The newest events are kept.
	if !d.Result.Events[0].At.Equal(iago(300)) || !d.Result.Events[1].At.Equal(iago(200)) {
		t.Fatalf("%+v", d.Result.Events)
	}
}

// cancelLate cancels the query once its children are listed, or after the scan.
type cancelLate struct {
	ports.InfraStore
	cancel  func()
	scanned bool
	atScan  bool
}

func (s *cancelLate) ScanInfra(ctx context.Context, o string, sc ports.InfraScan, v func(infra.Point) error) error {
	err := s.InfraStore.ScanInfra(ctx, o, sc, v)
	s.scanned = true
	if s.atScan {
		s.cancel()
	}
	return err
}

func (s *cancelLate) InfraResources(ctx context.Context, o string, f ports.InfraFilter) ([]ports.InfraEntry, error) {
	out, err := s.InfraStore.InfraResources(ctx, o, f)
	if s.scanned {
		s.cancel()
	}
	return out, err
}

func TestInfraQueryCancelledComputationReturnsNothing(t *testing.T) {
	f := &infraFixture{owner: "a"}
	w := f.workload()
	p, _ := f.pod("web-1", "u1", 0.25, 600, 0)
	store := f.store(t)
	for _, atScan := range []bool{true, false} {
		for _, id := range []string{w, p} {
			ctx, cancel := context.WithCancel(context.Background())
			uc := infraUC(&cancelLate{InfraStore: store, cancel: cancel, atScan: atScan}).WithLimits(InfraLimits{InFlight: 1})
			d, err := uc.Detail(ctx, "a", id, infraWin, time.Minute)
			cancel()
			if !errors.Is(err, context.Canceled) || !reflect.DeepEqual(d, InfraDetail{}) {
				t.Fatalf("atScan=%v: %v with %d values", atScan, err, len(d.Result.Current))
			}
			if len(uc.inflight) != 0 {
				t.Fatal("slot leaked")
			}
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l, err := infraUC(&cancelLate{InfraStore: store, cancel: cancel, atScan: true}).List(ctx, "a", InfraListRequest{Range: infraWin})
	if !errors.Is(err, context.Canceled) || len(l.Items) != 0 {
		t.Fatalf("%v %d", err, len(l.Items))
	}
}

// wideWorkload gives one workload many member pods without points, so the
// main detail evaluation lasts long enough to be cancelled while it runs.
type wideWorkload struct {
	ports.InfraStore
	owners  []ports.InfraOwner
	scanned chan struct{}
	listed  bool // children were listed, which follows the main evaluation
}

func (s *wideWorkload) InfraOwners(context.Context, string, ports.InfraOwnerFilter) ([]ports.InfraOwner, error) {
	return s.owners, nil
}

func (s *wideWorkload) InfraLoad(context.Context, string, ports.InfraScan) ([]ports.InfraLoad, error) {
	return nil, nil
}

func (s *wideWorkload) ScanInfra(context.Context, string, ports.InfraScan, func(infra.Point) error) error {
	close(s.scanned)
	return nil
}

func (s *wideWorkload) InfraResources(ctx context.Context, o string, f ports.InfraFilter) ([]ports.InfraEntry, error) {
	if f.Kind == infra.KindPod {
		s.listed = true
		return nil, nil
	}
	return s.InfraStore.InfraResources(ctx, o, f)
}

// evaluating reports whether a goroutine is inside an evaluation. It relies
// on this test not running in parallel with others.
func evaluating(buf []byte) bool {
	n := runtime.Stack(buf, true)
	for n == len(buf) {
		buf = make([]byte, 2*n)
		n = runtime.Stack(buf, true)
	}
	return bytes.Contains(buf[:n], []byte("/domain/infra.(*Evaluator).Evaluate"))
}

// F-010: cancelling the request while the main detail evaluation runs stops
// that evaluation, so Detail returns the error before listing the children.
func TestInfraDetailEvaluationObservesContext(t *testing.T) {
	// The watcher needs a processor of its own while the evaluation runs.
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(max(2, runtime.GOMAXPROCS(0))))
	f := &infraFixture{owner: "a"}
	w := f.workload()
	store := f.store(t)
	buf := make([]byte, 1<<20)
	type outcome struct {
		d   InfraDetail
		err error
	}
	// When the evaluation ends before the cancellation lands, the attempt
	// is repeated with more members.
	for _, n := range []int{20_000, 40_000, 80_000, 160_000, 320_000, 320_000, 320_000} {
		s := &wideWorkload{InfraStore: store, scanned: make(chan struct{}), owners: make([]ports.InfraOwner, n)}
		for i := range s.owners {
			s.owners[i] = ports.InfraOwner{Instance: infra.Instance{PodID: "p", UID: strconv.Itoa(i)}, Workload: infra.Resource{ID: w}}
		}
		uc := infraUC(s).WithLimits(InfraLimits{Timeout: time.Minute, MaxSeries: n, InFlight: 1})
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan outcome, 1)
		go func() {
			d, err := uc.Detail(ctx, "a", w, infraWin, 10*time.Minute)
			done <- outcome{d, err}
		}()
		select {
		case <-s.scanned:
		case r := <-done:
			cancel()
			t.Fatalf("detail ended before the scan: %v", r.err)
		}
		var r outcome
		caught := false
	watch:
		for {
			select {
			case r = <-done:
				break watch
			default:
			}
			if evaluating(buf) {
				cancel()
				caught, r = true, <-done
				break
			}
			runtime.Gosched()
		}
		cancel()
		if len(uc.inflight) != 0 {
			t.Fatal("slot leaked")
		}
		if !caught {
			if r.err != nil {
				t.Fatal(r.err)
			}
			continue
		}
		if !errors.Is(r.err, context.Canceled) || !reflect.DeepEqual(r.d, InfraDetail{}) {
			t.Fatalf("%v with %d values", r.err, len(r.d.Result.Current))
		}
		if !s.listed {
			return
		}
	}
	t.Fatal("cancelling during the main detail evaluation did not stop it")
}
