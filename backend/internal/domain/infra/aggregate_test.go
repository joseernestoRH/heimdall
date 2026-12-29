package infra

import (
	"testing"
	"time"
)

func (f *fixture) member(uid, pod string, from, to, cores float64) Instance {
	r := res(uid, pod, "app")
	for t := from; t <= to; t += 30 {
		f.add("k8s.pod.cpu.time", r, nil, -100, t, t*cores)
		f.add("k8s.pod.memory.working_set", r, nil, 0, t, 100)
		f.add("k8s.container.cpu_limit", r, nil, 0, t, 1)
	}
	return Instance{id("k8s.pod.phase", r).ID, uid}
}

func TestWorkload(t *testing.T) {
	f := newFixture(grid())
	f.lvl("k8s.deployment.desired", 300, 3)
	f.lvl("k8s.deployment.available", 300, 2)
	a, b := f.member("u1", "a", 0, 300, 0.25), f.member("u2", "b", 0, 300, 0.5)
	c := f.eval(f.work(), a, b).Current
	want(t, c["replicas.desired"], OK, 3, "")
	want(t, c["replicas.available"], OK, 2, "")
	want(t, c["replicas.missing"], OK, 1, "")
	want(t, c["cpu.usage"], OK, 0.75, "")
	want(t, c["cpu.limit"], OK, 2, "")
	want(t, c["cpu.utilization"], OK, 0.375, "")
	want(t, c["memory.usage"], OK, 200, "")
	want(t, c["memory.limit"], Unknown, 0, ReasonNoLimit)
	want(t, c["cpu.request"], Unknown, 0, ReasonNoRequest)
	want(t, f.eval(f.work()).Current["cpu.usage"], Unknown, 0, ReasonNoMembers)
}

func TestRestartKeepsHistory(t *testing.T) {
	f := newFixture(grid())
	for _, p := range []cp{{-100, 0, 0}, {-100, 60, 30}, {-100, 120, 60}, {120, 180, 30}, {120, 240, 60}, {120, 300, 90}} {
		f.ctr("k8s.pod.cpu.time", "u1", "", p.start, p.t, p.v)
	}
	r := f.eval(f.pod())
	if len(r.Events) != 1 || r.Events[0].Type != EventRestart || !r.Events[0].At.Equal(at(120)) {
		t.Fatalf("%+v", r.Events)
	}
	for _, p := range r.Series[0].Points {
		want(t, p, OK, 0.5, "")
	}
}

func TestRecreatedAndReplacedPods(t *testing.T) {
	f := newFixture(NewGrid(at(0), at(600), at(600), time.Minute))
	for s := 0.0; s <= 600; s += 60 {
		f.lvl("k8s.deployment.desired", s, 1)
	}
	a, b := f.member("u1", "web-0", 0, 270, 1), f.member("u2", "web-0", 300, 600, 2)
	r := f.eval(f.pod())
	if len(r.Events) != 1 || r.Events[0].Type != EventInstance || r.Events[0].Instance != "u2" {
		t.Fatalf("%+v", r.Events)
	}
	want(t, r.Series[0].Points[1], OK, 1, "")
	want(t, r.Series[0].Points[8], OK, 2, "")
	want(t, r.Current["cpu.usage"], OK, 2, "")
	want(t, f.eval(f.work(), a, b).Current["memory.usage"], OK, 100, "")

	g := newFixture(NewGrid(at(0), at(600), at(600), time.Minute))
	g.lvl("k8s.deployment.desired", 600, 1)
	x, y := g.member("u1", "old", 0, 300, 1), g.member("u2", "new", 300, 600, 1)
	w := g.eval(g.work(), x, y)
	for _, p := range w.Series[0].Points {
		want(t, p, OK, 1, "")
	}
	want(t, w.Current["memory.usage"], OK, 100, "")
	g.lvl("k8s.deployment.desired", 600, 2)
	want(t, g.eval(g.work(), x, y).Current["memory.usage"], Partial, 100, ReasonMissing)
}

func TestPodLimitNeedsEveryContainer(t *testing.T) {
	f := newFixture(grid())
	f.ctr("container.memory.working_set", "u1", "a", 0, 300, 10)
	f.ctr("container.memory.working_set", "u1", "b", 0, 300, 30)
	f.ctr("k8s.container.memory_limit", "u1", "a", 0, 300, 100)
	f.ctr("k8s.container.memory_request", "u1", "a", 0, 300, 20)
	c := f.eval(f.pod()).Current
	want(t, c["memory.usage"], OK, 40, "")
	want(t, c["memory.request"], OK, 20, "")
	want(t, c["memory.limit"], Unknown, 0, ReasonNoLimit)
	want(t, c["memory.utilization"], Unknown, 0, ReasonNoLimit)
	f.lvl("k8s.pod.memory.working_set", 300, 50)
	want(t, f.eval(f.pod()).Current["memory.usage"], OK, 50, "")
}

func TestWorkloadSkipsFinishedPods(t *testing.T) {
	f := newFixture(grid())
	a := res("u1", "a", "app")
	f.add("container.memory.working_set", a, nil, 0, 300, 10)
	f.add("k8s.container.memory_limit", a, nil, 0, 300, 40)
	b := res("u2", "b", "app")
	f.add("container.memory.working_set", b, nil, 0, 300, 99)
	f.add("k8s.pod.phase", b, nil, 0, 300, 3)
	c := f.eval(f.work(), Instance{id("k8s.pod.phase", a).ID, "u1"}, Instance{id("k8s.pod.phase", b).ID, "u2"}).Current
	want(t, c["memory.usage"], OK, 10, "")
	want(t, c["memory.utilization"], OK, 0.25, "")
}

func longGrid() Grid { return NewGrid(at(0), at(1200), at(1200), time.Minute) }

func instOf(r map[string]string) Instance {
	return Instance{id("k8s.pod.phase", r).ID, r["k8s.pod.uid"]}
}

// F-001: state keeps a member present after its usage stopped.
func TestGroupMemberThatStopsReportingUsage(t *testing.T) {
	for _, stop := range []float64{600, 1020} {
		f := newFixture(longGrid())
		a, b := res("u1", "a", "app"), res("u2", "b", "app")
		for s := 0.0; s <= 1200; s += 30 {
			f.lvl("k8s.deployment.desired", s, 2)
			for _, r := range []map[string]string{a, b} {
				f.add("k8s.pod.phase", r, nil, 0, s, 2)
				f.add("k8s.container.cpu_limit", r, nil, 0, s, 1)
				f.add("k8s.container.cpu_request", r, nil, 0, s, 1)
				if r["k8s.pod.uid"] == "u1" || s <= stop {
					f.add("k8s.pod.cpu.time", r, nil, -100, s, s)
				}
			}
		}
		w := f.eval(f.work(), instOf(a), instOf(b))
		want(t, w.Current["cpu.usage"], Partial, 1+(max(stop, 900)-900)/300, ReasonMissing)
		want(t, w.Current["cpu.utilization"], Unknown, 0, ReasonMissing)
		want(t, w.Current["cpu.request_ratio"], Unknown, 0, ReasonMissing)
		want(t, w.Series[0].Points[5], OK, 2, "")
		want(t, w.Series[3].Points[5], OK, 1, "")
		want(t, w.Series[0].Points[19], Partial, 1, ReasonMissing)
		want(t, w.Series[3].Points[19], Unknown, 0, ReasonMissing)
		want(t, f.evaluator().Evaluate(f.work(), []Instance{instOf(a), instOf(b)}, true).Current["cpu.usage"], Partial, 1+(max(stop, 900)-900)/300, ReasonMissing)
	}
}

func TestContainerThatStopsReportingUsage(t *testing.T) {
	f := newFixture(longGrid())
	for s := 0.0; s <= 1200; s += 30 {
		for _, c := range []string{"a", "b"} {
			f.ctr("k8s.container.cpu_limit", "u1", c, 0, s, 1)
			if c == "a" || s <= 600 {
				f.ctr("container.cpu.time", "u1", c, -100, s, s)
			}
		}
	}
	for _, r := range []Result{f.eval(f.pod()), f.eval(f.work(), instOf(res("u1", "web-0", "")))} {
		want(t, r.Current["cpu.usage"], Partial, 1, ReasonMissing)
		want(t, r.Current["cpu.utilization"], Unknown, 0, ReasonMissing)
		want(t, r.Series[0].Points[5], OK, 2, "")
		want(t, r.Series[0].Points[19], Partial, 1, ReasonMissing)
	}
}

func TestGroupToleratesSkewAndReplacement(t *testing.T) {
	f := newFixture(longGrid())
	f.lvl("k8s.deployment.desired", 1200, 2)
	a := f.member("u1", "a", 0, 1200, 1)
	b := f.member("u2", "b", 0, 600, 1)
	c := f.member("u3", "c", 630, 1170, 1)
	w := f.eval(f.work(), a, b, c)
	for i, p := range append(w.Series[0].Points, w.Current["cpu.usage"], w.Current["cpu.utilization"]) {
		if p.Status != OK {
			t.Errorf("step %d %+v", i, p)
		}
	}
}

// F-003: increases of every instance in the window count.
func TestRestartIncreaseAcrossInstances(t *testing.T) {
	f := newFixture(longGrid())
	f.ctr("k8s.container.restarts", "u1", "app", 0, 100, 5)
	f.ctr("k8s.container.restarts", "u1", "app", 0, 200, 8)
	f.ctr("k8s.container.restarts", "u2", "app", 0, 1100, 1)
	both := func(v float64) {
		t.Helper()
		for _, r := range []Resource{f.container("app"), f.pod()} {
			c := f.eval(r).Current
			want(t, c["restarts.increase"], OK, v, "")
			if !c["restarts.total"].ObservedAt.After(at(1000)) {
				t.Errorf("total is not of the newest instance: %+v", c["restarts.total"])
			}
		}
	}
	both(3)
	f.ctr("k8s.container.restarts", "u2", "app", 0, 1200, 3)
	both(5)
}

// F-004: a stale group rate without contributors is not an invented 0.
func TestStaleGroupRateWithoutMembers(t *testing.T) {
	f := newFixture(longGrid())
	a := res("u1", "a", "app")
	x := f.member("u1", "a", 0, 300, 1)
	m := f.eval(f.work(), x).Current["cpu.usage"]
	want(t, m, Stale, 0, ReasonStale)
	if m.LastValue == nil || !near(*m.LastValue, 1) {
		t.Errorf("%+v", m)
	}
	f.add("k8s.pod.phase", a, nil, 0, 300, 4)
	want(t, f.eval(f.work(), x).Current["cpu.usage"], Unknown, 0, ReasonNoMembers)

	// The only present member has state and no usage.
	b := res("u2", "b", "app")
	f.add("k8s.pod.phase", b, nil, 0, 1200, 1)
	want(t, f.eval(f.work(), x, instOf(b)).Current["cpu.usage"], Unknown, 0, ReasonMissing)
}

// F-007: usage of a pod without container records has no matching limit.
func TestGroupRatioNeedsEveryPodInLimit(t *testing.T) {
	f := newFixture(grid())
	a, b := res("u1", "a", "app"), res("u2", "b", "app")
	for s := 0.0; s <= 300; s += 30 {
		for _, r := range []map[string]string{a, b} {
			f.add("k8s.pod.cpu.time", r, nil, -100, s, s)
			f.add("k8s.pod.memory.working_set", r, nil, 0, s, 1)
		}
		for _, n := range []string{"cpu_limit", "cpu_request", "memory_limit", "memory_request"} {
			f.add("k8s.container."+n, a, nil, 0, s, 1)
		}
	}
	w := f.eval(f.work(), instOf(a), instOf(b))
	want(t, w.Current["cpu.usage"], OK, 2, "")
	for _, n := range []string{"cpu", "memory"} {
		want(t, w.Current[n+".utilization"], Unknown, 0, ReasonNoLimit)
		want(t, w.Current[n+".request_ratio"], Unknown, 0, ReasonMissing)
	}
	want(t, w.Series[3].Points[2], Unknown, 0, ReasonNoLimit)
	want(t, f.eval(f.work(), instOf(a)).Current["cpu.utilization"], OK, 1, "")
	want(t, f.evaluator().Evaluate(f.work(), []Instance{instOf(a), instOf(b)}, true).Current["cpu.utilization"], Unknown, 0, ReasonNoLimit)
	for s := 0.0; s <= 300; s += 30 {
		f.add("k8s.container.cpu_limit", b, nil, 0, s, 1)
	}
	w = f.eval(f.work(), instOf(a), instOf(b))
	want(t, w.Current["cpu.utilization"], OK, 1, "")
	// A represented pod without a request still adds 0.
	want(t, w.Current["cpu.request_ratio"], OK, 2, "")
}

func TestGroupLimitGapsAndStaleZero(t *testing.T) {
	f := newFixture(longGrid())
	f.ctr("k8s.container.cpu_limit", "u1", "a", 0, 300, 0)
	f.ctr("k8s.container.cpu_limit", "u1", "b", 0, 300, 2)
	f.ctr("k8s.container.cpu_request", "u1", "a", 0, 300, 0)
	r := f.eval(f.pod())
	want(t, r.Current["cpu.limit"], Unknown, 0, ReasonNoLimit)
	want(t, r.Current["cpu.request"], Unknown, 0, ReasonNoRequest)
	// Steps before and long after the samples of an existing stream.
	for _, k := range []int{0, 15} {
		want(t, r.Series[1].Points[k], Unknown, 0, ReasonNoData)
		want(t, r.Series[2].Points[k], Unknown, 0, ReasonNoData)
		want(t, r.Series[3].Points[k], Unknown, 0, ReasonNoData)
		want(t, r.Series[5].Points[k], Unknown, 0, ReasonNoLimit)
	}
	want(t, f.eval(f.work(), instOf(res("u1", "web-0", ""))).Series[1].Points[15], Unknown, 0, ReasonNoData)

	// A present member whose existing limit has no sample yet.
	g := newFixture(grid())
	g.ctr("k8s.container.ready", "u1", "a", 0, 60, 1)
	g.ctr("k8s.container.cpu_limit", "u1", "a", 0, 300, 1)
	g.ctr("k8s.container.cpu_request", "u1", "a", 0, 300, 1)
	r = g.eval(g.pod())
	want(t, r.Series[1].Points[0], Unknown, 0, ReasonNoData)
	want(t, r.Series[2].Points[0], Unknown, 0, ReasonNoData)
	want(t, r.Current["cpu.limit"], OK, 1, "")
}

// US1.4: a container restart seen from its pod.
func TestContainerRestartSeenFromPod(t *testing.T) {
	f := newFixture(grid())
	before, after := res("u1", "web-0", "app"), res("u1", "web-0", "app")
	before["container.id"], after["container.id"] = "c1", "c2"
	for _, p := range []cp{{-100, 0, 500}, {-100, 60, 530}, {-100, 120, 560}, {120, 180, 30}, {120, 240, 60}, {120, 300, 90}} {
		r := before
		if p.start > 0 {
			r = after
		}
		f.add("container.cpu.time", r, nil, p.start, p.t, p.v)
	}
	cid := id("container.cpu.time", before).ID
	if cid != id("container.cpu.time", after).ID || id("k8s.pod.phase", before).ID != id("k8s.pod.phase", after).ID {
		t.Fatal("restart changed identity")
	}
	r := f.eval(f.pod())
	if len(r.Events) != 1 || r.Events[0].Type != EventRestart || !r.Events[0].At.Equal(at(120)) || r.Events[0].ResourceID != cid {
		t.Fatalf("%+v", r.Events)
	}
	if r.Series[0].Metric != "cpu.usage" || len(r.Series[0].Points) != 5 {
		t.Fatalf("%+v", r.Series[0])
	}
	for _, p := range r.Series[0].Points {
		want(t, p, OK, 0.5, "")
	}
}
