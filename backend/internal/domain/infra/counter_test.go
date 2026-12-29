package infra

import (
	"math"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func at(s float64) time.Time { return t0.Add(time.Duration(s * float64(time.Second))) }

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-9*math.Max(1, math.Abs(b)) }

type cp struct{ start, t, v float64 }

func intervals(from float64, delta bool, pts ...cp) ([]interval, []mark) {
	c := counter{from: ns(at(from)), delta: delta}
	var iv []interval
	var mk []mark
	for _, p := range pts {
		var s int64
		if p.start != -1 {
			s = ns(at(p.start))
		}
		i, m := c.add(s, ns(at(p.t)), p.v)
		if i.b > i.a {
			iv = append(iv, i)
		}
		if m.reason != "" && (m.reason != ReasonBaseline || len(pts) == 1) {
			mk = append(mk, m)
		}
	}
	return iv, mk
}

func TestCounterCases(t *testing.T) {
	cases := []struct {
		name   string
		delta  bool
		pts    []cp
		inc    float64
		cov    float64
		reason string
	}{
		{"increase", false, []cp{{-100, 0, 10}, {-100, 60, 25}}, 15, 60, ""},
		{"drop", false, []cp{{-100, 0, 10}, {-100, 30, 4}, {-100, 60, 10}}, 6, 30, ReasonReset},
		{"restart", false, []cp{{-100, 0, 100}, {20, 60, 8}}, 8, 40, ""},
		{"ambiguous", false, []cp{{-100, 0, 100}, {-50, 60, 8}}, 0, 0, ReasonAmbiguous},
		{"gap", false, []cp{{-100, 0, 1}, {-100, 301, 50}}, 0, 0, ""},
		{"first inside", false, []cp{{10, 40, 6}}, 6, 30, ""},
		{"first before", false, []cp{{-10, 40, 6}}, 0, 0, ReasonBaseline},
		{"no start", false, []cp{{-1, 40, 6}, {-1, 70, 9}}, 3, 30, ""},
		{"delta", true, []cp{{0, 30, 5}, {30, 60, 7}}, 12, 60, ""},
		{"delta overlap", true, []cp{{0, 30, 5}, {20, 50, 7}}, 5, 30, ReasonOverlap},
		{"delta invalid", true, []cp{{30, 30, 5}}, 0, 0, ReasonInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			iv, mk := intervals(0, c.delta, c.pts...)
			inc, cov := 0.0, 0.0
			for _, i := range iv {
				inc += i.inc
				cov += secs(i.b - i.a)
			}
			reason := ""
			if len(mk) > 0 {
				reason = mk[0].reason
			}
			if !near(inc, c.inc) || !near(cov, c.cov) || reason != c.reason {
				t.Fatalf("inc=%v cov=%v reason=%q", inc, cov, reason)
			}
		})
	}
}

func TestAttribution(t *testing.T) {
	i := interval{a: ns(at(0)), b: ns(at(60)), inc: 30}
	inc, cov := i.within(ns(at(15)), ns(at(45)))
	if !near(inc, 15) || cov != 30*int64(time.Second) {
		t.Fatalf("%v %v", inc, cov)
	}
	if inc, cov := i.within(ns(at(60)), ns(at(90))); inc != 0 || cov != 0 {
		t.Fatal("touching span got a share")
	}
}

func TestCounterEvaluation(t *testing.T) {
	g := NewGrid(at(0), at(600), at(600), time.Minute)
	run := func(pts ...cp) Measurement {
		f := newFixture(g)
		for _, p := range pts {
			f.ctr("container.cpu.time", "u1", "app", p.start, p.t, p.v)
		}
		return f.eval(f.container("app")).Current["cpu.usage"]
	}
	want(t, run(cp{-100, 540, 10}, cp{-100, 570, 4}, cp{-100, 600, 10}), Partial, 0.2, ReasonReset)
	want(t, run(cp{-100, 570, 10}, cp{-100, 600, 4}), Unknown, 0, ReasonReset)
	want(t, run(cp{-100, 590, 10}), Unknown, 0, ReasonBaseline)
	want(t, run(cp{-100, 200, 10}, cp{-100, 590, 90}), Unknown, 0, ReasonNoData)
	want(t, run(cp{-100, 590, 10}, cp{-100, 590, 10}, cp{-100, 600, 20}), OK, 1, "")
	want(t, run(cp{-100, 590, 10}, cp{-100, 600, 15}, cp{-100, 600, 20}), Partial, 1, ReasonConflict)
	want(t, run(cp{-100, 320, 0}, cp{-100, 350, 30}, cp{500, 600, 100}), Partial, 1, ReasonCoverage)
}
