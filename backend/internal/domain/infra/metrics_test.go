package infra

import (
	"reflect"
	"sort"
	"testing"
	"time"
)

type fixture struct {
	g   Grid
	pts []Point
}

func newFixture(g Grid) *fixture { return &fixture{g: g} }

func res(uid, pod, ctr string) map[string]string {
	m := map[string]string{"k8s.cluster.name": "demo", "k8s.namespace.name": "shop", "k8s.pod.name": pod, "k8s.pod.uid": uid,
		"k8s.container.name": ctr, "k8s.deployment.name": "web", "k8s.node.name": "n1", "host.name": "h1"}
	return m
}

func (f *fixture) add(metric string, r, d map[string]string, start, t, v float64) *Point {
	def := catalog[metric]
	c, ok := Classify(metric, r, d)
	if !ok {
		panic(metric)
	}
	p := Point{Class: c.Bind("o"), Metric: metric, Type: "gauge", Unit: def.Unit, Time: at(t), Value: v}
	if def.Counter {
		p.Type, p.Temporality, p.Monotonic, p.Start = "sum", "cumulative", true, at(start)
	}
	f.pts = append(f.pts, p)
	return &f.pts[len(f.pts)-1]
}

func (f *fixture) ctr(metric, uid, c string, s, t, v float64) {
	f.add(metric, res(uid, "web-0", c), nil, s, t, v)
}
func (f *fixture) lvl(metric string, t, v float64) {
	f.add(metric, res("u1", "web-0", "app"), nil, 0, t, v)
}
func (f *fixture) dim(metric string, s, t, v float64, kv ...string) {
	d := map[string]string{}
	for i := 0; i < len(kv); i += 2 {
		d[kv[i]] = kv[i+1]
	}
	f.add(metric, res("u1", "web-0", "app"), d, s, t, v)
}

func id(metric string, r map[string]string) Resource {
	c, _ := Classify(metric, r, nil)
	return c.Bind("o").Resource
}
func (f *fixture) container(c string) Resource {
	return id("container.cpu.time", res("u1", "web-0", c))
}
func (f *fixture) host() Resource { return id("system.cpu.time", res("", "", "")) }
func (f *fixture) pod() Resource  { return id("k8s.pod.phase", res("u1", "web-0", "")) }
func (f *fixture) work() Resource { return id("k8s.deployment.desired", res("", "", "")) }

func (f *fixture) evaluator() *Evaluator {
	pts := append([]Point(nil), f.pts...)
	sort.SliceStable(pts, func(i, j int) bool {
		a, b := pts[i].Class.StreamKey(pts[i].Metric), pts[j].Class.StreamKey(pts[j].Metric)
		if a != b {
			return a < b
		}
		return pts[i].Time.Before(pts[j].Time)
	})
	e := NewEvaluator(f.g)
	for _, p := range pts {
		e.Add(p)
	}
	e.Finish()
	return e
}

func (f *fixture) eval(r Resource, owned ...Instance) Result {
	return f.evaluator().Evaluate(r, owned, false)
}

func want(t *testing.T, m Measurement, s Status, v float64, reason string) {
	t.Helper()
	if m.Status != s || m.Reason != reason || !near(m.Value, v) || m.Unit == "" {
		t.Errorf("got %+v, want %s %v %q", m, s, v, reason)
	}
}

func grid() Grid { return NewGrid(at(0), at(300), at(300), time.Minute) }

func TestContainerUsageAndLimits(t *testing.T) {
	f := newFixture(grid())
	f.ctr("container.cpu.time", "u1", "app", -100, 240, 100)
	f.ctr("container.cpu.time", "u1", "app", -100, 300, 115)
	f.lvl("k8s.container.cpu_limit", 300, 0.5)
	f.lvl("k8s.container.cpu_request", 300, 0.1)
	f.lvl("container.memory.working_set", 300, 256<<20)
	f.lvl("k8s.container.memory_limit", 300, 512<<20)
	f.lvl("k8s.container.restarts", 100, 1)
	f.lvl("k8s.container.restarts", 300, 3)
	f.lvl("k8s.container.ready", 300, 1)
	c := f.eval(f.container("app")).Current
	want(t, c["cpu.usage"], OK, 0.25, "")
	want(t, c["cpu.utilization"], OK, 0.5, "")
	want(t, c["cpu.request_ratio"], OK, 2.5, "")
	want(t, c["memory.usage"], OK, 268435456, "")
	want(t, c["memory.utilization"], OK, 0.5, "")
	want(t, c["restarts.increase"], OK, 2, "")
	if c["cpu.usage"].Unit != "cores" || c["memory.usage"].Unit != "bytes" || c["ready"].Label != "ready" {
		t.Fatalf("%+v", c)
	}
}

func hostFixture(f *fixture) {
	for s, d := range map[string]float64{"user": 40, "system": 20, "idle": 150, "wait": 24, "steal": 6} {
		f.dim("system.cpu.time", -100, 240, 1000, "state", s)
		f.dim("system.cpu.time", -100, 300, 1000+d, "state", s)
	}
	f.lvl("system.cpu.logical.count", 300, 4)
	f.lvl("system.cpu.load_average.1m", 300, 2)
	f.dim("system.memory.usage", 0, 300, 600, "state", "used")
	f.dim("system.memory.usage", 0, 300, 400, "state", "free")
	for s, v := range map[string]float64{"used": 50, "free": 40, "reserved": 10} {
		f.dim("system.filesystem.usage", 0, 300, v, "mountpoint", "/", "state", s)
	}
	pair := func(m string, d float64, kv ...string) {
		f.dim(m, -100, 240, 0, kv...)
		f.dim(m, -100, 300, d, kv...)
	}
	pair("system.disk.io", 6000, "device", "sda", "direction", "read")
	pair("system.disk.io_time", 90, "device", "sda")
	pair("system.network.io", 1200, "device", "eth0", "direction", "receive")
	pair("system.network.errors", 60, "device", "eth0", "direction", "receive")
	pair("system.network.errors", 120, "device", "eth0", "direction", "transmit")
}

func TestHostFormulas(t *testing.T) {
	f := newFixture(grid())
	hostFixture(f)
	r := f.eval(f.host())
	c := r.Current
	want(t, c["cpu.usage"], OK, 1, "")
	want(t, c["cpu.capacity"], OK, 4, "")
	want(t, c["load.1m"], OK, 2, "")
	want(t, c["memory.usage"], OK, 600, "")
	want(t, c["cpu.utilization"], OK, 0.25, "")
	want(t, c["cpu.iowait"], OK, 0.1, "")
	want(t, c["cpu.steal"], OK, 0.025, "")
	want(t, c["load.per_core"], OK, 0.5, "")
	want(t, c["memory.capacity"], OK, 1000, "")
	want(t, c["memory.utilization"], OK, 0.6, "")
	if len(r.Breakdowns) != 3 {
		t.Fatalf("%+v", r.Breakdowns)
	}
	want(t, r.Breakdowns[0].Current["filesystem.usage"], OK, 50, "")
	want(t, r.Breakdowns[0].Current["filesystem.capacity"], OK, 100, "")
	want(t, r.Breakdowns[0].Current["filesystem.utilization"], OK, 0.5, "")
	want(t, r.Breakdowns[1].Current["disk.read"], OK, 100, "")
	want(t, r.Breakdowns[1].Current["disk.write"], Unknown, 0, ReasonNoData)
	want(t, r.Breakdowns[1].Current["disk.busy"], OK, 1, "")
	want(t, r.Breakdowns[2].Current["network.receive"], OK, 20, "")
	want(t, r.Breakdowns[2].Current["network.errors"], OK, 3, "")
}

func TestNode(t *testing.T) {
	f := newFixture(grid())
	f.lvl("k8s.node.memory.working_set", 300, 300)
	f.lvl("k8s.node.allocatable_memory", 300, 200)
	f.lvl("k8s.node.condition_ready", 300, -1)
	f.lvl("k8s.node.filesystem.usage", 300, 25)
	f.lvl("k8s.node.filesystem.capacity", 300, 100)
	c := f.eval(id("k8s.node.cpu.time", res("", "", ""))).Current
	want(t, c["memory.utilization"], OK, 1.5, "")
	want(t, c["ready"], Unknown, 0, ReasonNoData)
	want(t, c["filesystem.utilization"], OK, 0.25, "")
}

func TestStale(t *testing.T) {
	f := newFixture(NewGrid(at(0), at(900), at(900), time.Minute))
	f.lvl("container.memory.working_set", 540, 100)
	f.ctr("container.cpu.time", "u1", "app", -100, 480, 0)
	f.ctr("container.cpu.time", "u1", "app", -100, 540, 30)
	f.lvl("k8s.container.memory_limit", 540, 200)
	r := f.eval(f.container("app"))
	for n, v := range map[string]float64{"memory.usage": 100, "cpu.usage": 0.5, "memory.utilization": 0.5} {
		m := r.Current[n]
		want(t, m, Stale, 0, ReasonStale)
		if m.LastValue == nil || !near(*m.LastValue, v) || !m.ObservedAt.Equal(at(540)) {
			t.Errorf("%s: %+v", n, m)
		}
	}
	want(t, r.Series[0].Points[0], Unknown, 0, ReasonNoData)
	want(t, r.Series[0].Points[8], OK, 0.5, "")
}

func TestMissingLimit(t *testing.T) {
	f := newFixture(grid())
	f.lvl("container.memory.working_set", 300, 100)
	want(t, f.eval(f.container("app")).Current["memory.utilization"], Unknown, 0, ReasonNoLimit)
	f.lvl("k8s.container.memory_limit", 300, 0)
	c := f.eval(f.container("app")).Current
	want(t, c["memory.usage"], OK, 100, "")
	want(t, c["memory.limit"], Unknown, 0, ReasonNoLimit)
	want(t, c["memory.utilization"], Unknown, 0, ReasonNoLimit)
}

func TestUnusablePoints(t *testing.T) {
	cases := []struct {
		edit   func(*Point)
		reason string
	}{
		{func(p *Point) { p.Unit = "MiBy" }, ReasonUnit},
		{func(p *Point) { p.Type = "histogram" }, ReasonType},
		{func(p *Point) { p.Value = -1 }, ReasonInvalid},
		{func(p *Point) { p.Value = 1 << 60 }, ReasonInvalid},
		{func(p *Point) { p.Invalid = true }, ReasonInvalid},
	}
	for _, c := range cases {
		f := newFixture(grid())
		c.edit(f.add("container.memory.working_set", res("u1", "web-0", "app"), nil, 0, 280, 5))
		want(t, f.eval(f.container("app")).Current["memory.usage"], Unknown, 0, c.reason)
		f.lvl("container.memory.working_set", 290, 7)
		want(t, f.eval(f.container("app")).Current["memory.usage"], Partial, 7, c.reason)
	}
	f := newFixture(grid())
	f.dim("system.cpu.time", -100, 290, 5, "state", "bogus")
	want(t, f.eval(f.host()).Current["cpu.usage"], Unknown, 0, ReasonInvalid)
}

// F-002: a stale result is as old as its stale operand.
func TestStaleDerivedKeepsStaleTime(t *testing.T) {
	f := newFixture(longGrid())
	f.lvl("container.memory.working_set", 300, 50)
	f.lvl("k8s.container.memory_limit", 1200, 100)
	f.ctr("container.cpu.time", "u1", "app", -100, 1140, 0)
	f.ctr("container.cpu.time", "u1", "app", -100, 1200, 30)
	f.lvl("k8s.container.cpu_limit", 400, 1)
	c := f.eval(f.container("app")).Current
	g := newFixture(longGrid())
	g.ctr("container.memory.working_set", "u1", "a", 0, 300, 50)
	g.ctr("k8s.container.ready", "u1", "a", 0, 1200, 1)
	g.ctr("container.memory.working_set", "u1", "b", 0, 1200, 10)
	g.ctr("container.memory.working_set", "u1", "c", 0, 500, 10)
	g.ctr("k8s.container.ready", "u1", "c", 0, 1200, 1)
	for _, x := range []struct {
		m    Measurement
		last float64
		at   float64
	}{{c["memory.utilization"], 0.5, 300}, {c["cpu.utilization"], 0.5, 400}, {g.eval(g.pod()).Current["memory.usage"], 70, 300}} {
		want(t, x.m, Stale, 0, ReasonStale)
		if x.m.LastValue == nil || !near(*x.m.LastValue, x.last) || !x.m.ObservedAt.Equal(at(x.at)) {
			t.Errorf("%+v, want %v at %v", x.m, x.last, x.at)
		}
	}
}

// F-005: an unknown enum dimension is reported on the outputs it may affect.
func TestInvalidDimensions(t *testing.T) {
	f := newFixture(grid())
	f.dim("system.disk.io", -100, 240, 0, "device", "sda", "direction", "sideways")
	f.dim("system.network.io", -100, 240, 0, "device", "eth0", "direction", "sideways")
	f.dim("system.filesystem.usage", 0, 300, 5, "mountpoint", "/", "state", "x")
	f.dim("system.memory.usage", 0, 300, 5, "state", "x")
	f.dim("k8s.pod.network.io", -100, 240, 0, "interface", "e", "direction", "x")
	f.dim("k8s.node.network.io", -100, 240, 0, "interface", "e", "direction", "x")
	r := f.eval(f.host())
	if len(r.Breakdowns) != 3 {
		t.Fatalf("%+v", r.Breakdowns)
	}
	for _, m := range []Measurement{r.Current["memory.usage"], r.Current["memory.capacity"], r.Current["memory.utilization"],
		r.Breakdowns[0].Current["filesystem.usage"], r.Breakdowns[0].Current["filesystem.capacity"], r.Breakdowns[0].Current["filesystem.utilization"],
		r.Breakdowns[1].Current["disk.read"], r.Breakdowns[1].Current["disk.write"],
		r.Breakdowns[2].Current["network.receive"], r.Breakdowns[2].Current["network.transmit"],
		f.eval(f.pod()).Current["network.receive"], f.eval(f.pod()).Current["network.transmit"],
		f.eval(id("k8s.node.cpu.time", res("", "", ""))).Current["network.receive"]} {
		want(t, m, Unknown, 0, ReasonInvalid)
	}
	want(t, r.Breakdowns[1].Current["disk.busy"], Unknown, 0, ReasonNoData)
	want(t, r.Breakdowns[2].Current["network.errors"], Unknown, 0, ReasonNoData)

	// Valid streams beside an invalid one stay usable.
	f.dim("system.disk.io", -100, 240, 0, "device", "sda", "direction", "read")
	f.dim("system.disk.io", -100, 300, 600, "device", "sda", "direction", "read")
	f.dim("k8s.pod.network.io", -100, 240, 0, "interface", "e", "direction", "receive")
	f.dim("k8s.pod.network.io", -100, 300, 600, "interface", "e", "direction", "receive")
	want(t, f.eval(f.host()).Breakdowns[1].Current["disk.read"], OK, 10, "")
	want(t, f.eval(f.pod()).Current["network.receive"], Partial, 10, ReasonCoverage)
}

// F-006: an unreported CPU state is unknown, a reported idle one is 0.
func TestUnreportedCPUStates(t *testing.T) {
	f := newFixture(grid())
	cpu := func(s string, d float64) {
		f.dim("system.cpu.time", -100, 240, 0, "state", s)
		f.dim("system.cpu.time", -100, 300, d, "state", s)
	}
	cpu("user", 30)
	cpu("idle", 30)
	c := f.eval(f.host()).Current
	want(t, c["cpu.utilization"], OK, 0.5, "")
	want(t, c["cpu.iowait"], Unknown, 0, ReasonNoData)
	want(t, c["cpu.steal"], Unknown, 0, ReasonNoData)
	cpu("wait", 0)
	c = f.eval(f.host()).Current
	want(t, c["cpu.iowait"], OK, 0, "")
	want(t, c["cpu.steal"], Unknown, 0, ReasonNoData)
	f.dim("system.cpu.time", -100, 300, -1, "state", "steal")
	want(t, f.eval(f.host()).Current["cpu.steal"], Unknown, 0, ReasonInvalid)
}

// F-008: a gap in an existing limit is no_data; a stale 0 is no limit.
func TestLimitGapsAndStaleZero(t *testing.T) {
	f := newFixture(NewGrid(at(0), at(300), at(300), 15*time.Second))
	for s := 0.0; s <= 300; s += 30 {
		f.ctr("container.cpu.time", "u1", "app", -100, s, s)
		f.lvl("k8s.container.cpu_limit", s, 2)
		f.lvl("k8s.container.cpu_request", s, 1)
	}
	r := f.eval(f.container("app"))
	for _, k := range []int{1, 2, 3} {
		want(t, r.Series[k].Points[0], Unknown, 0, ReasonNoData)
	}
	want(t, r.Series[1].Points[1], OK, 2, "")
	want(t, r.Series[3].Points[1], OK, 0.5, "")
	want(t, r.Series[5].Points[0], Unknown, 0, ReasonNoLimit)
	want(t, r.Series[6].Points[0], Unknown, 0, ReasonNoRequest)

	g := newFixture(longGrid())
	g.lvl("k8s.container.cpu_limit", 300, 0)
	g.lvl("k8s.container.cpu_request", 300, 0)
	c := g.eval(g.container("app")).Current
	want(t, c["cpu.limit"], Unknown, 0, ReasonNoLimit)
	want(t, c["cpu.request"], Unknown, 0, ReasonNoRequest)
}

func TestHostRemainingFormulas(t *testing.T) {
	f := newFixture(grid())
	hostFixture(f)
	pair := func(m string, d float64, kv ...string) {
		f.dim(m, -100, 240, 0, kv...)
		f.dim(m, -100, 300, d, kv...)
	}
	pair("system.disk.io", 3000, "device", "sda", "direction", "write")
	pair("system.network.io", 600, "device", "eth0", "direction", "transmit")
	pair("system.network.dropped", 30, "device", "eth0", "direction", "receive")
	pair("system.network.dropped", 90, "device", "eth0", "direction", "transmit")
	f.lvl("system.cpu.load_average.5m", 300, 1.5)
	f.lvl("system.cpu.load_average.15m", 300, 1)
	f.lvl("system.memory.limit", 300, 1200)
	r := f.eval(f.host())
	if len(r.Breakdowns) != 3 {
		t.Fatalf("%+v", r.Breakdowns)
	}
	for _, x := range []struct {
		m    Measurement
		v    float64
		unit string
	}{
		{r.Current["cpu.capacity"], 4, UnitCores},
		{r.Current["load.5m"], 1.5, UnitThreads},
		{r.Current["load.15m"], 1, UnitThreads},
		{r.Current["memory.usage"], 600, UnitBytes},
		{r.Current["memory.capacity"], 1200, UnitBytes},
		{r.Current["memory.utilization"], 0.5, UnitRatio},
		{r.Breakdowns[0].Current["filesystem.usage"], 50, UnitBytes},
		{r.Breakdowns[0].Current["filesystem.capacity"], 100, UnitBytes},
		{r.Breakdowns[1].Current["disk.write"], 50, UnitBytesPerSec},
		{r.Breakdowns[2].Current["network.transmit"], 10, UnitBytesPerSec},
		{r.Breakdowns[2].Current["network.dropped"], 2, UnitPerSec},
	} {
		want(t, x.m, OK, x.v, "")
		if x.m.Unit != x.unit {
			t.Errorf("%+v, want unit %s", x.m, x.unit)
		}
	}
}

type tp struct {
	temp        string
	start, t, v float64
}

func (f *fixture) tpoints(ps ...tp) {
	for _, p := range ps {
		f.add("container.cpu.time", res("u1", "web-0", "app"), nil, p.start, p.t, p.v).Temporality = p.temp
	}
}

// F-017: duplicates that disagree on temporality give one deterministic,
// ambiguous interval.
func TestDuplicatesWithDifferentTemporality(t *testing.T) {
	const c, d = "cumulative", "delta"
	cases := []struct {
		name          string
		before, after []tp
		x, y          tp
		step          int
		next          float64 // rate of the following step, -1 when ambiguous
	}{
		{"review case", []tp{{c, -60, 0, 0}}, []tp{{c, -60, 60, 45}}, tp{c, -60, 30, 30}, tp{d, -60, 30, 30}, 0, -1},
		{"then delta", []tp{{c, -60, 0, 0}}, []tp{{d, 30, 60, 15}}, tp{c, -60, 30, 30}, tp{d, 0, 30, 30}, 0, 0.5},
		{"delta reaching back", []tp{{d, -30, 0, 5}}, []tp{{d, 20, 60, 15}}, tp{c, -60, 30, 30}, tp{d, 0, 30, 30}, 0, -1},
		{"cumulative reaching back", nil, []tp{{c, 10, 60, 15}}, tp{c, 10, 30, 30}, tp{d, 0, 30, 30}, 0, -1},
		{"first point", nil, []tp{{c, -60, 60, 45}, {c, -60, 90, 60}}, tp{c, -60, 30, 30}, tp{d, 0, 30, 10}, 0, -1},
		{"after a valid interval", []tp{{c, -60, 0, 0}, {c, -60, 30, 30}}, nil, tp{c, -60, 60, 90}, tp{d, 30, 60, 60}, 1, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got []Result
			for _, pair := range [][]tp{{tc.x, tc.y}, {tc.y, tc.x}, {tc.x, tc.y, tc.x}, {tc.y, tc.y, tc.x}} {
				f := newFixture(NewGrid(at(0), at(300), at(300), 30*time.Second))
				f.tpoints(tc.before...)
				f.tpoints(pair...)
				f.tpoints(tc.after...)
				got = append(got, f.eval(f.container("app")))
			}
			for _, r := range got[1:] {
				if !reflect.DeepEqual(got[0], r) {
					t.Fatalf("order matters:\n%+v\n%+v", got[0].Series[0].Points[:3], r.Series[0].Points[:3])
				}
			}
			s := got[0].Series[0].Points
			want(t, s[tc.step], Unknown, 0, ReasonAmbiguous)
			switch {
			case tc.next < 0:
				want(t, s[tc.step+1], Unknown, 0, ReasonAmbiguous)
			case tc.next > 0:
				want(t, s[tc.step+1], OK, tc.next, "")
			}
			if tc.name == "first point" {
				want(t, s[2], OK, 0.5, "")
			}
			if tc.step == 1 {
				want(t, s[0], OK, 1, "")
			}
		})
	}
}

func TestNoRateAcrossTemporalityChange(t *testing.T) {
	const c, d = "cumulative", "delta"
	g := NewGrid(at(0), at(300), at(300), 30*time.Second)
	run := func(ps ...tp) []Measurement {
		f := newFixture(g)
		f.tpoints(ps...)
		return f.eval(f.container("app")).Series[0].Points
	}
	s := run(tp{c, -60, 0, 0}, tp{c, -60, 30, 30}, tp{d, -60, 60, 90})
	want(t, s[0], OK, 1, "")
	want(t, s[1], Unknown, 0, ReasonAmbiguous)
	s = run(tp{d, 0, 30, 30}, tp{c, 10, 60, 90}, tp{c, 10, 90, 105})
	want(t, s[0], OK, 1, "")
	want(t, s[1], Unknown, 0, ReasonAmbiguous)
	want(t, s[2], OK, 0.5, "")
	// An interval that begins where the previous one ended is still counted.
	s = run(tp{c, -60, 0, 0}, tp{c, -60, 30, 30}, tp{d, 30, 60, 15})
	want(t, s[1], Partial, 0.5, ReasonAmbiguous)
	// Identical duplicates and ordinary conflicts are unchanged.
	s = run(tp{d, 0, 30, 30}, tp{d, 0, 30, 30}, tp{d, 30, 60, 30}, tp{d, 30, 60, 15})
	want(t, s[0], OK, 1, "")
	want(t, s[1], Partial, 1, ReasonConflict)
}
