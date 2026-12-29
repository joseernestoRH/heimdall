package infra

import (
	"fmt"
	"math"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"
)

func property(t *testing.T, fn func(t *testing.T, r *rand.Rand)) {
	for seed := uint64(1); seed <= 60; seed++ {
		t.Run(fmt.Sprint("seed", seed), func(t *testing.T) { fn(t, rand.New(rand.NewPCG(seed, 15))) })
	}
}

func randomStream(f *fixture, r *rand.Rand, uid, pod string) Instance {
	a := res(uid, pod, "app")
	start, v := -500.0, 100.0
	for s := -200 + float64(r.IntN(100)); s <= 1200; s += float64(5 + r.IntN(90)) {
		switch r.IntN(20) {
		case 0:
			start, v = s-2, 1
		case 1:
			v /= 2
		case 2:
			s += 400
		default:
			v += float64(r.IntN(50))
		}
		f.add("k8s.pod.cpu.time", a, nil, start, s, v)
		f.add("k8s.pod.memory.working_set", a, nil, 0, s, float64(r.IntN(1000)))
		f.add("k8s.container.cpu_limit", a, nil, 0, s, float64(1+r.IntN(4)))
	}
	return Instance{id("k8s.pod.phase", a).ID, uid}
}

func checkInvariants(t *testing.T, m Measurement) {
	t.Helper()
	bad := math.IsNaN(m.Value) || math.IsInf(m.Value, 0) || m.Value < 0 || m.Unit == "" ||
		(m.Status == OK) != (m.Reason == "") || (!m.known() && m.Value != 0) || m.Status == ""
	if bad {
		t.Fatalf("invariant broken: %+v", m)
	}
}

func TestPropertyInvariantsAndOrder(t *testing.T) {
	property(t, func(t *testing.T, r *rand.Rand) {
		f := newFixture(NewGrid(at(0), at(1200), at(1200), time.Duration(15+r.IntN(100))*time.Second))
		a, b := randomStream(f, r, "u1", "web-0"), randomStream(f, r, "u2", "web-1")
		one, w1 := f.eval(f.pod()), f.eval(f.work(), a, b)
		for _, res := range []Result{one, w1} {
			for _, m := range res.Current {
				checkInvariants(t, m)
			}
			for _, s := range res.Series {
				for _, m := range s.Points {
					checkInvariants(t, m)
				}
			}
		}
		f.pts = append(f.pts, f.pts...)
		r.Shuffle(len(f.pts), func(i, j int) { f.pts[i], f.pts[j] = f.pts[j], f.pts[i] })
		if !reflect.DeepEqual(one, f.eval(f.pod())) || !reflect.DeepEqual(w1, f.eval(f.work(), b, a)) {
			t.Fatal("result depends on order or duplicates")
		}
	})
}

func TestPropertyConservation(t *testing.T) {
	property(t, func(t *testing.T, r *rand.Rand) {
		for _, step := range []time.Duration{15 * time.Second, 120 * time.Second, 47 * time.Second} {
			g := NewGrid(at(0), at(1200), at(1200), step)
			f := newFixture(g)
			randomStream(f, rand.New(rand.NewPCG(uint64(r.IntN(5)), 1)), "u1", "web-0")
			tr := f.evaluator().members[f.pod().ID][0].get("cpu.usage")
			total := 0.0
			for i := 0; i < g.n; i++ {
				total += tr.slots[i].sum
				a, b := g.span(i)
				if tr.cov.within(a, b) > b-a {
					t.Fatal("coverage exceeds span")
				}
			}
			if !near(total, tr.slots[g.all()].sum) {
				t.Fatalf("%v != %v", total, tr.slots[g.all()].sum)
			}
			c := newFixture(g)
			for s := -60.0; s <= 1200; s += 60 {
				c.ctr("container.cpu.time", "u1", "app", -1000, s, (s+1000)*0.5)
			}
			for _, p := range c.eval(c.container("app")).Series[0].Points {
				want(t, p, OK, 0.5, "")
			}
		}
	})
}

func TestPropertyNoDifferenceAcrossStarts(t *testing.T) {
	property(t, func(t *testing.T, r *rand.Rand) {
		before, after := float64(r.IntN(1000)), float64(r.IntN(1000))
		iv, _ := intervals(0, false, cp{-100, 10, before}, cp{20, 40, after})
		if len(iv) != 1 || iv[0].inc != after || iv[0].a != ns(at(20)) {
			t.Fatalf("%+v", iv)
		}
	})
}

func TestPropertyGroupsAndShares(t *testing.T) {
	property(t, func(t *testing.T, r *rand.Rand) {
		f := newFixture(grid())
		var owned []Instance
		total, top := 0.0, 0.0
		for i := 0; i <= r.IntN(6); i++ {
			a := res(fmt.Sprint(i), fmt.Sprint("p", i), "app")
			v := float64(r.IntN(1000))
			total, top = total+v, max(total, v)
			f.add("k8s.pod.memory.working_set", a, nil, 0, 300, v)
			owned = append(owned, Instance{id("k8s.pod.phase", a).ID, fmt.Sprint(i)})
		}
		for _, s := range cpuStates {
			f.dim("system.cpu.time", -100, 240, 0, "state", s)
			f.dim("system.cpu.time", -100, 300, r.Float64()*100, "state", s)
		}
		m := f.eval(f.work(), owned...).Current["memory.usage"]
		if m.Value < top || m.Value > total || m.Value != total {
			t.Fatalf("%+v", m)
		}
		h := f.eval(f.host()).Current
		for _, n := range []string{"cpu.utilization", "cpu.iowait", "cpu.steal"} {
			if !h[n].known() || h[n].Value < 0 || h[n].Value > 1 {
				t.Fatalf("%s %+v", n, h[n])
			}
		}
	})
}

func TestPropertyIdentity(t *testing.T) {
	property(t, func(t *testing.T, r *rand.Rand) {
		name := fmt.Sprintf("n%d:x", r.IntN(1000))
		a := res("u", name, name)
		a["k8s.node.name"], a["k8s.deployment.name"] = name, name
		seen := map[string]bool{}
		for _, m := range []string{"k8s.pod.phase", "container.cpu.time", "k8s.node.cpu.time", "k8s.deployment.desired"} {
			c, _ := Classify(m, a, nil)
			for _, o := range []string{"o1", "o2"} {
				x := c.Bind(o).Resource.ID
				if x != c.Bind(o).Resource.ID || seen[x] {
					t.Fatal("identity collision")
				}
				seen[x] = true
			}
		}
	})
}

func TestPropertyTemporalityOrder(t *testing.T) {
	property(t, func(t *testing.T, r *rand.Rand) {
		f := newFixture(NewGrid(at(0), at(600), at(600), 30*time.Second))
		temps := []string{"cumulative", "delta"}
		temp := temps[r.IntN(2)]
		for s := 0.0; s <= 600; s += 30 {
			if r.IntN(6) == 0 {
				temp = temps[r.IntN(2)]
			}
			start := -100.0
			if temp == "delta" || r.IntN(8) == 0 {
				start = s - float64(10+r.IntN(80))
			}
			v := s + float64(r.IntN(20))
			f.tpoints(tp{temp, start, s, v})
			switch r.IntN(6) {
			case 0:
				f.tpoints(tp{temps[r.IntN(2)], start, s, v})
			case 1:
				f.tpoints(tp{temps[r.IntN(2)], s - float64(r.IntN(90)), s, float64(r.IntN(50))})
			}
		}
		one := f.eval(f.container("app"))
		checkInvariants(t, one.Current["cpu.usage"])
		for _, m := range one.Series[0].Points {
			checkInvariants(t, m)
		}
		f.pts = append(f.pts, f.pts...)
		r.Shuffle(len(f.pts), func(i, j int) { f.pts[i], f.pts[j] = f.pts[j], f.pts[i] })
		if !reflect.DeepEqual(one, f.eval(f.container("app"))) {
			t.Fatal("result depends on order or duplicates")
		}
	})
}
