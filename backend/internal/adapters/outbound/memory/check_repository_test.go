package memory_test

import (
	"context"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/repocontract"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

func TestCheckRepository_PagingContract(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	repocontract.RunCheckRepositoryPaging(t, memory.NewCheckRepository(), base)
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func TestCheckRepository_IdempotentDifferentCheckedAt(t *testing.T) {
	clk := fixedClock{now: time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)}
	repo := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
	scheduled := clk.now
	r1, err := check.NewRecord("m1", scheduled, check.Healthy(200, time.Millisecond, scheduled), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	r2, err := check.NewRecord("m1", scheduled, check.Healthy(200, time.Millisecond, scheduled.Add(time.Second)), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if r1.ID != r2.ID {
		t.Fatalf("stable IDs differ")
	}
	if err := repo.Put(context.Background(), r1); err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(context.Background(), r2); err != nil {
		t.Fatal(err)
	}
	listed, err := repo.ListByMonitor(context.Background(), "m1", 10)
	if err != nil || len(listed) != 1 {
		t.Fatalf("listed=%d err=%v", len(listed), err)
	}
}

func TestCheckRepository_PurgesExpired(t *testing.T) {
	clk := &fixedClock{now: time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)}
	repo := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
	rec, err := check.NewRecord("m1", clk.now, check.Healthy(200, 0, clk.now), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	_ = repo.Put(context.Background(), rec)
	clk.now = clk.now.Add(2 * time.Minute)
	listed, err := repo.ListByMonitor(context.Background(), "m1", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatalf("expired should be removed, got %d", len(listed))
	}
}
