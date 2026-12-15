// Package monitorquota rebuilds per-owner QUOTA# counters from real monitor rows
// (ADR-0007). Pre-T010 monitors created via plain Create leave counters short;
// this one-shot job recounts and upserts counters, and marks rows quotaCounted.
package monitorquota

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
)

// CounterStore recounts monitors and writes QUOTA# items.
type CounterStore interface {
	// CountMonitorsByOwner scans real monitor rows (skipping QUOTA# keys) and
	// returns owner → count. Counts are consistent enough for a one-shot job.
	CountMonitorsByOwner(ctx context.Context) (map[string]int, error)
	// WriteOwnerQuota sets QUOTA#ownerId.count to n. When dryRun is true, no writes.
	WriteOwnerQuota(ctx context.Context, ownerID string, n int, dryRun bool) error
	// MarkQuotaCounted sets quotaCounted=true on monitors that lack it for the
	// given owners so subsequent deletes decrement the counter. No-op when dryRun.
	MarkQuotaCounted(ctx context.Context, ownerIDs []string, dryRun bool) (int, error)
}

// Result is the reconcile summary.
type Result struct {
	Owners          int
	Monitors        int
	CountersWritten int
	MarkedCounted   int
	DryRun          bool
	ByOwner         map[string]int
}

// Run recounts monitors and upserts QUOTA# counters.
func Run(ctx context.Context, store CounterStore, dryRun bool, log *slog.Logger) (Result, error) {
	if log == nil {
		log = slog.Default()
	}
	if store == nil {
		return Result{}, fmt.Errorf("monitorquota: store is required")
	}
	counts, err := store.CountMonitorsByOwner(ctx)
	if err != nil {
		return Result{}, err
	}
	owners := make([]string, 0, len(counts))
	total := 0
	for owner, n := range counts {
		owners = append(owners, owner)
		total += n
	}
	sort.Strings(owners)

	res := Result{Owners: len(owners), Monitors: total, DryRun: dryRun, ByOwner: counts}
	for _, owner := range owners {
		n := counts[owner]
		if err := store.WriteOwnerQuota(ctx, owner, n, dryRun); err != nil {
			return res, fmt.Errorf("write quota for %s: %w", owner, err)
		}
		res.CountersWritten++
		log.Info("quota counter", "ownerId", owner, "count", n, "dryRun", dryRun)
	}
	marked, err := store.MarkQuotaCounted(ctx, owners, dryRun)
	if err != nil {
		return res, err
	}
	res.MarkedCounted = marked
	log.Info("quota reconcile summary",
		"owners", res.Owners,
		"monitors", res.Monitors,
		"countersWritten", res.CountersWritten,
		"markedCounted", res.MarkedCounted,
		"dryRun", dryRun,
	)
	return res, nil
}
