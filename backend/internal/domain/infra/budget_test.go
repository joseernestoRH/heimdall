package infra

import (
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func claim(host, dev string) Claim {
	c, _ := Classify("system.disk.io_time", map[string]string{"host.name": host}, map[string]string{"device": dev})
	return Claim{Series: host + dev, Metric: "system.disk.io_time", Class: c.Bind("o")}
}

func take(b *Budget, cs ...Claim) error {
	r, err := b.Reserve("o", cs)
	r.Commit()
	return err
}

func TestBudgets(t *testing.T) {
	if NewBudget(100000).series != MaxSeries || NewBudget(100).series != 50 {
		t.Fatal("series share")
	}
	now := t0
	b := NewBudget(4).WithClock(func() time.Time { return now })
	r, _ := b.Reserve("o", []Claim{claim("a", "1"), claim("a", "2")})
	if take(b, claim("a", "3")) != ErrBudget {
		t.Fatal("reserved series not counted")
	}
	r.Rollback()
	if take(b, claim("a", "1"), claim("a", "2")) != nil || take(b, claim("a", "1")) != nil {
		t.Fatal("rollback kept claims")
	}
	now = now.Add(IdleTTL)
	if take(b, claim("a", "3")) != nil {
		t.Fatal("idle series kept")
	}

	b = NewBudget(10000).WithResources(1)
	if take(b, claim("a", "1"), claim("b", "1")) != ErrBudget || take(b, claim("b", "1")) != nil {
		t.Fatal("resource budget")
	}
	b = NewBudget(10000)
	for i := 0; i < MaxDimensions; i++ {
		if take(b, claim("a", fmt.Sprint(i))) != nil {
			t.Fatal(i)
		}
	}
	if take(b, claim("a", "more")) != ErrBudget {
		t.Fatal("dimension budget")
	}
}

func TestBudgetConcurrency(t *testing.T) {
	b := NewBudget(20)
	var wg sync.WaitGroup
	var n atomic.Int32
	for i := 0; i < 50; i++ {
		wg.Go(func() {
			if take(b, claim("a", fmt.Sprint(i))) == nil {
				n.Add(1)
			}
		})
	}
	wg.Wait()
	if n.Load() != 10 {
		t.Fatalf("admitted %d", n.Load())
	}
}

func TestCPUBudget(t *testing.T) {
	cpu := func(n int, state string) Claim {
		c, _ := Classify("system.cpu.time", map[string]string{"host.name": "h"}, map[string]string{"cpu": fmt.Sprint("cpu", n), "state": state})
		return Claim{Series: fmt.Sprint(n, state), Metric: "system.cpu.time", Class: c.Bind("o")}
	}
	b := NewBudget(10000)
	for i := range 256 {
		if err := take(b, cpu(i, "user")); err != nil {
			t.Fatalf("cpu %d: %v", i, err)
		}
	}
	if take(b, cpu(256, "user")) != ErrBudget {
		t.Fatal("cpu 257 admitted")
	}
	if err := take(b, cpu(255, "idle")); err != nil {
		t.Fatalf("known cpu refused: %v", err)
	}
}

func TestBreakdownCap(t *testing.T) {
	f := newFixture(grid())
	for i := range 40 {
		n := fmt.Sprintf("d%02d", i)
		f.dim("system.filesystem.usage", 0, 300, 1, "mountpoint", n, "state", "used")
		f.dim("system.disk.io_time", -100, 300, 1, "device", n)
		f.dim("system.network.io", -100, 300, 1, "device", n, "direction", "receive")
	}
	count := map[string]int{}
	for _, b := range f.eval(f.host()).Breakdowns {
		count[b.Dimension]++
		if b.Name > "d31" {
			t.Errorf("%s %s beyond the cap", b.Dimension, b.Name)
		}
	}
	if count["mountpoint"] != 32 || count["disk"] != 32 || count["interface"] != 32 {
		t.Fatalf("%v", count)
	}
}
