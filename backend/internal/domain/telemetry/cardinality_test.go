package telemetry

import (
	"sync"
	"testing"
)

func TestForbiddenMetricLabel(t *testing.T) {
	for _, key := range []string{"user_id", "user.id", "enduser.id", "url", "http.url", "http.target"} {
		if !ForbiddenMetricLabel(key) {
			t.Fatalf("expected forbidden %s", key)
		}
	}
	if ForbiddenMetricLabel("service.name") {
		t.Fatal("service.name must be allowed")
	}
}

func TestSeriesIdentityDistinguishesDelimiterCollisions(t *testing.T) {
	left := SeriesIdentity("checkout", "requests", map[string]string{"a": "b|c=d"})
	right := SeriesIdentity("checkout", "requests", map[string]string{"a": "b", "c": "d"})
	if left == "" || right == "" {
		t.Fatal("series identity is empty")
	}
	if left == right {
		t.Fatalf("distinct label sets collided: %q", left)
	}
	repeat := SeriesIdentity("checkout", "requests", map[string]string{"c": "d", "a": "b"})
	if repeat != right {
		t.Fatalf("canonical identity changed with label order: %q vs %q", repeat, right)
	}
}

func TestSeriesBudgetRejectsOverflow(t *testing.T) {
	budget := NewSeriesBudget(2)
	if err := budget.Allow("owner-a", "checkout|requests"); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|latency"); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|errors"); err == nil {
		t.Fatal("expected cardinality rejection")
	}
	if err := budget.Allow("owner-b", "checkout|errors"); err != nil {
		t.Fatal("other owner must have an independent budget")
	}
}

func TestSeriesBudgetRollbackReleasesReservation(t *testing.T) {
	budget := NewSeriesBudget(1)
	reservation, err := budget.Reserve("owner-a", []string{"checkout|requests"})
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.Rollback(reservation); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|latency"); err != nil {
		t.Fatalf("released series still consumed capacity: %v", err)
	}
}

func TestSeriesBudgetCommitKeepsSeries(t *testing.T) {
	budget := NewSeriesBudget(1)
	reservation, err := budget.Reserve("owner-a", []string{"checkout|requests"})
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.Commit(reservation); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|latency"); err == nil {
		t.Fatal("committed series did not consume capacity")
	}
	if err := budget.Allow("owner-a", "checkout|requests"); err != nil {
		t.Fatalf("repeat of committed series failed: %v", err)
	}
}

func TestSeriesBudgetRollbackDoesNotRemoveCommitted(t *testing.T) {
	budget := NewSeriesBudget(1)
	if err := budget.Allow("owner-a", "checkout|requests"); err != nil {
		t.Fatal(err)
	}
	reservation, err := budget.Reserve("owner-a", []string{"checkout|requests"})
	if err != nil {
		t.Fatal(err)
	}
	if err := budget.Rollback(reservation); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|requests"); err != nil {
		t.Fatalf("rollback removed a committed series: %v", err)
	}
	if err := budget.Allow("owner-a", "checkout|latency"); err == nil {
		t.Fatal("rollback freed capacity that a committed series still holds")
	}
}

func TestSeriesBudgetRepeatDoesNotConsumeCapacity(t *testing.T) {
	budget := NewSeriesBudget(1)
	if err := budget.Allow("owner-a", "checkout|requests"); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "checkout|requests"); err != nil {
		t.Fatalf("repeat consumed extra capacity: %v", err)
	}
	reservation, err := budget.Reserve("owner-a", []string{"checkout|requests", "checkout|requests"})
	if err != nil {
		t.Fatalf("repeat reservation consumed extra capacity: %v", err)
	}
	if err := budget.Commit(reservation); err != nil {
		t.Fatal(err)
	}
}

func TestSeriesBudgetConcurrentReserveCannotExceedMax(t *testing.T) {
	budget := NewSeriesBudget(1)
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, series := range []string{"checkout|requests", "checkout|latency"} {
		wg.Add(1)
		go func(series string) {
			defer wg.Done()
			reservation, err := budget.Reserve("owner-a", []string{series})
			if err != nil {
				results <- err
				return
			}
			results <- budget.Commit(reservation)
		}(series)
	}
	wg.Wait()
	close(results)
	var succeeded, denied int
	for err := range results {
		if err == nil {
			succeeded++
			continue
		}
		denied++
	}
	if succeeded != 1 || denied != 1 {
		t.Fatalf("succeeded=%d denied=%d", succeeded, denied)
	}
}
