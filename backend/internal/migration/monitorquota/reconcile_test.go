package monitorquota

import (
	"context"
	"errors"
	"testing"
)

type fakeStore struct{ begins, steps int }

func (s *fakeStore) Begin(_ context.Context, o Options, policy string) (Checkpoint, error) {
	s.begins++
	return Checkpoint{Policy: policy, Version: Version, Dataset: o.Dataset, Run: "r", Fence: "f", Phase: Count}, nil
}

func (s *fakeStore) Step(_ context.Context, c Checkpoint, _ int, dry bool) (Checkpoint, error) {
	s.steps++
	if dry && c.Fence != "" {
		return c, errors.New("unexpected write fence")
	}
	c.Page++
	c.Phase = []string{Count, Publish, Recount, Verify, Complete}[c.Page]
	return c, nil
}

func TestMaintenanceRecheckedAndBounded(t *testing.T) {
	opts := Options{Dataset: "tables", PageSize: 10, MaxPages: 4}
	s := new(fakeStore)
	ctx := context.Background()
	if _, err := Run(ctx, s, opts); err == nil || s.begins != 0 {
		t.Fatal("ran without exclusive maintenance")
	}
	opts.DryRun = true
	c, err := Run(ctx, s, opts)
	if err != nil || s.begins != 0 || c.Verified(opts.Dataset) {
		t.Fatalf("dry: %+v %v", c, err)
	}
	opts.DryRun = false
	s = new(fakeStore)
	opts.Fence = func(context.Context) (string, error) {
		if s.steps == 3 {
			return "changed", nil
		}
		return "policy", nil
	}
	c, err = Run(ctx, s, opts)
	if err == nil || c.Phase != Verify || s.steps != 3 {
		t.Fatalf("policy change: %+v %v", c, err)
	}
	s = new(fakeStore)
	opts.MaxPages = 1
	if _, err := Run(ctx, s, opts); !errors.Is(err, ErrPaused) || s.steps != 1 {
		t.Fatal("page budget not enforced")
	}
}

func TestVerifiedRequiresCompleteEvidence(t *testing.T) {
	valid := Checkpoint{Version: Version, Dataset: "tables", Policy: "revision", Run: "run", Fence: "fence", Phase: Complete, Page: 4}
	if !valid.Verified("tables") {
		t.Fatal("empty installation")
	}
	for _, change := range []func(*Checkpoint){
		func(c *Checkpoint) { c.Version = "old" },
		func(c *Checkpoint) { c.Dataset = "other" },
		func(c *Checkpoint) { c.Cursor = "partial" },
		func(c *Checkpoint) { c.Monitors = 1 },
		func(c *Checkpoint) { c.Counters = 1 },
		func(c *Checkpoint) { c.Phase = Count },
		func(c *Checkpoint) { c.Policy = "" },
	} {
		bad := valid
		change(&bad)
		if bad.Verified("tables") {
			t.Fatalf("accepted %+v", bad)
		}
	}
}
