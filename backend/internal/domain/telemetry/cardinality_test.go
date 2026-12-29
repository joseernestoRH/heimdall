package telemetry

import (
	"strconv"
	"sync"
	"testing"
	"time"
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

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// US1.12
func TestSeriesBudgetReleasesSeriesIdleForOneHour(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)}
	budget := NewSeriesBudget(2).WithClock(clock.Now)
	if err := budget.Allow("owner-a", "old"); err != nil {
		t.Fatal(err)
	}
	clock.advance(30 * time.Minute)
	if err := budget.Allow("owner-a", "active"); err != nil {
		t.Fatal(err)
	}
	clock.advance(29 * time.Minute)
	if err := budget.Allow("owner-a", "new"); err == nil {
		t.Fatal("released a series before one hour")
	}
	clock.advance(time.Minute)
	if err := budget.Allow("owner-a", "new"); err != nil {
		t.Fatalf("idle series not released: %v", err)
	}
	if err := budget.Allow("owner-a", "extra"); err == nil {
		t.Fatal("series beyond the limit accepted while the others are recent")
	}
}

func TestSeriesBudgetNeverReleasesASeriesInFlight(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)}
	budget := NewSeriesBudget(1).WithClock(clock.Now)
	if err := budget.Allow("owner-a", "a"); err != nil {
		t.Fatal(err)
	}
	clock.advance(2 * time.Hour)
	// An ingest holds the committed series while it writes.
	held, err := budget.Reserve("owner-a", []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := budget.Reserve("owner-a", []string{"b"}); err == nil {
		t.Fatal("expiry released a series held by an ingest")
	}
	if err := budget.Commit(held); err != nil {
		t.Fatal(err)
	}
	if err := budget.Allow("owner-a", "b"); err == nil {
		t.Fatal("commit must refresh the last seen time")
	}
}

func TestSeriesBudgetConcurrentExpiryCannotExceedMax(t *testing.T) {
	clock := &fakeClock{now: time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)}
	budget := NewSeriesBudget(4).WithClock(clock.Now)
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 200 {
				clock.advance(time.Minute)
				reservation, err := budget.Reserve("owner-a", []string{strconv.Itoa((worker + i) % 12)})
				if err != nil {
					continue
				}
				if used := budget.used("owner-a"); used > 4 {
					t.Errorf("used=%d", used)
				}
				if i%2 == 0 {
					_ = budget.Commit(reservation)
				} else {
					_ = budget.Rollback(reservation)
				}
			}
		}()
	}
	wg.Wait()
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
