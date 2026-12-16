// Package monitorquota coordinates the offline quota conversion. The store
// commits a page and its next checkpoint together, including the final marker.
package monitorquota

import (
	"context"
	"errors"
	"fmt"
)

const (
	Version     = "monitor-quota/v2"
	Grants      = "memberships"
	Count       = "count"
	Publish     = "publish"
	Recount     = "recount"
	Verify      = "verify"
	Complete    = "verified"
	MaxPageSize = 40 // two writes per row plus one checkpoint in a 100-item transaction
)

var ErrPaused = errors.New("quota page budget exhausted; resume under the same maintenance policy")

type Options struct {
	Dataset, Memberships    string
	PageSize, MaxPages      int
	DryRun, Resume, Restart bool
	// Fence rechecks external exclusion of pre-migration binaries.
	Fence func(context.Context) (string, error)
}

type Checkpoint struct {
	Version, Dataset, Memberships, Policy                                          string
	Run, Fence, Phase, Cursor, SortKey                                             string
	Page, Monitors, Marked, Owners, Recounted, Registries, Counters, VerifiedTotal int
}

func (c Checkpoint) Verified(dataset string) bool {
	return dataset != "" && c.Dataset == dataset && c.Version == Version &&
		c.Run != "" && c.Fence != "" && c.Policy != "" && c.Phase == Complete &&
		c.Cursor == "" && c.SortKey == "" && c.Page >= 4 &&
		c.Monitors >= 0 && c.Marked >= 0 && c.Marked <= c.Monitors &&
		c.Monitors == c.Recounted && c.Monitors == c.VerifiedTotal &&
		c.Owners >= 0 && c.Owners == c.Counters && c.Owners == c.Registries &&
		(c.Monitors == 0 || c.Owners > 0)
}

type Store interface {
	Begin(context.Context, Options, string) (Checkpoint, error)
	Step(context.Context, Checkpoint, int, bool) (Checkpoint, error)
}

func Run(ctx context.Context, store Store, o Options) (Checkpoint, error) {
	if store == nil || o.PageSize < 1 || o.PageSize > MaxPageSize || o.MaxPages < 1 ||
		o.Dataset == "" || (o.Resume && o.Restart) || (o.DryRun && (o.Resume || o.Restart)) {
		return Checkpoint{}, errors.New("invalid quota job options")
	}
	c := Checkpoint{Dataset: o.Dataset, Memberships: o.Memberships, Version: Version, Phase: Count}
	if o.Memberships != "" {
		c.Phase = Grants
	}
	if !o.DryRun {
		if o.Fence == nil {
			return c, errors.New("exclusive maintenance required")
		}
		revision, err := o.Fence(ctx)
		if err != nil {
			return c, fmt.Errorf("maintenance: %w", err)
		}
		if revision == "" {
			return c, errors.New("empty maintenance revision")
		}
		c, err = store.Begin(ctx, o, revision)
		if err != nil {
			return c, err
		}
	}
	for range o.MaxPages {
		if err := ctx.Err(); err != nil {
			return c, err
		}
		if !o.DryRun {
			revision, err := o.Fence(ctx)
			if err != nil {
				return c, fmt.Errorf("maintenance: %w", err)
			}
			if revision != c.Policy {
				return c, errors.New("maintenance policy changed; full restart required")
			}
		}
		next, err := store.Step(ctx, c, o.PageSize, o.DryRun)
		if err != nil {
			return c, err
		}
		c = next
		if o.DryRun && c.Phase == Publish {
			return c, nil // inventory only; never completion evidence
		}
		if c.Phase == Complete {
			if !c.Verified(o.Dataset) {
				return c, errors.New("invalid completion evidence")
			}
			return c, nil
		}
	}
	return c, ErrPaused
}
