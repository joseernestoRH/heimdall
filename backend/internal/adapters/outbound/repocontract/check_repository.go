package repocontract

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

// RunCheckRepositoryPaging exercises ListPage ordering, cursors, range bounds and
// monitor isolation shared by check repository adapters. base must be recent
// enough that records (24h retention) are not logically expired.
func RunCheckRepositoryPaging(t *testing.T, repo ports.CheckRepository, base time.Time) {
	t.Helper()
	ctx := context.Background()
	monitorID := uniqueID(t, "chk")
	otherID := uniqueID(t, "chk-other")

	const total = 7
	for i := 0; i < total; i++ {
		at := base.Add(time.Duration(i) * time.Minute)
		r, err := check.NewRecord(monitorID, at, check.Healthy(200, time.Duration(i)*time.Millisecond, at), 24*time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		if err := repo.Put(ctx, r); err != nil {
			t.Fatalf("Put: %v", err)
		}
	}
	other, err := check.NewRecord(otherID, base.Add(3*time.Minute), check.Healthy(200, 0, base), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Put(ctx, other); err != nil {
		t.Fatalf("Put other: %v", err)
	}

	full := ports.CheckQuery{From: base, To: base.Add(time.Hour)}

	t.Run("deterministic_newest_first_pages", func(t *testing.T) {
		var got []time.Time
		cursor := ""
		pages := 0
		for {
			q := full
			q.Limit = 3
			q.Cursor = cursor
			page, err := repo.ListPage(ctx, monitorID, q)
			if err != nil {
				t.Fatalf("ListPage: %v", err)
			}
			pages++
			if len(page.Items) > 3 {
				t.Fatalf("page size=%d > limit", len(page.Items))
			}
			for _, r := range page.Items {
				if r.MonitorID != monitorID {
					t.Fatalf("leaked monitor %q", r.MonitorID)
				}
				got = append(got, r.ScheduledAt)
			}
			if page.NextCursor == "" {
				break
			}
			cursor = page.NextCursor
			if pages > total {
				t.Fatal("cursor did not terminate")
			}
		}
		if len(got) != total {
			t.Fatalf("items=%d want %d", len(got), total)
		}
		for i := 1; i < len(got); i++ {
			if !got[i].Before(got[i-1]) {
				t.Fatalf("order not strictly descending at %d: %v", i, got)
			}
		}
		if pages != 3 {
			t.Fatalf("pages=%d want 3 for 7 items / limit 3", pages)
		}
	})

	t.Run("repeatable_first_page", func(t *testing.T) {
		q := full
		q.Limit = 3
		a, err := repo.ListPage(ctx, monitorID, q)
		if err != nil {
			t.Fatal(err)
		}
		b, err := repo.ListPage(ctx, monitorID, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Items) != len(b.Items) || a.NextCursor != b.NextCursor {
			t.Fatalf("non-deterministic pages: %v vs %v", a, b)
		}
		for i := range a.Items {
			if a.Items[i].ID != b.Items[i].ID {
				t.Fatalf("item %d differs", i)
			}
		}
	})

	t.Run("inclusive_time_range", func(t *testing.T) {
		q := ports.CheckQuery{From: base.Add(2 * time.Minute), To: base.Add(4 * time.Minute), Limit: 10}
		page, err := repo.ListPage(ctx, monitorID, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 3 || page.NextCursor != "" {
			t.Fatalf("items=%d cursor=%q want 3 and empty", len(page.Items), page.NextCursor)
		}
		if !page.Items[0].ScheduledAt.Equal(base.Add(4*time.Minute)) || !page.Items[2].ScheduledAt.Equal(base.Add(2*time.Minute)) {
			t.Fatalf("range bounds wrong: %v .. %v", page.Items[0].ScheduledAt, page.Items[2].ScheduledAt)
		}
	})

	t.Run("exact_limit_has_no_cursor", func(t *testing.T) {
		q := full
		q.Limit = total
		page, err := repo.ListPage(ctx, monitorID, q)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != total || page.NextCursor != "" {
			t.Fatalf("items=%d cursor=%q", len(page.Items), page.NextCursor)
		}
	})

	t.Run("empty_monitor", func(t *testing.T) {
		page, err := repo.ListPage(ctx, uniqueID(t, "chk-none"), full)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Items) != 0 || page.NextCursor != "" {
			t.Fatalf("page=%+v", page)
		}
	})

	t.Run("invalid_cursor", func(t *testing.T) {
		q := full
		q.Cursor = "%%%not-a-cursor"
		if _, err := repo.ListPage(ctx, monitorID, q); !errors.Is(err, ports.ErrInvalidCursor) {
			t.Fatalf("err=%v want ErrInvalidCursor", err)
		}
	})

	t.Run("cursor_outside_range", func(t *testing.T) {
		q := full
		q.Limit = 2
		first, err := repo.ListPage(ctx, monitorID, q)
		if err != nil || first.NextCursor == "" {
			t.Fatalf("first page err=%v cursor=%q", err, first.NextCursor)
		}
		narrowed := ports.CheckQuery{From: base, To: base.Add(time.Minute), Limit: 2, Cursor: first.NextCursor}
		if _, err := repo.ListPage(ctx, monitorID, narrowed); !errors.Is(err, ports.ErrInvalidCursor) {
			t.Fatalf("err=%v want ErrInvalidCursor", err)
		}
	})

	t.Run("cursor_bound_to_monitor", func(t *testing.T) {
		q := full
		q.Limit = 2
		first, err := repo.ListPage(ctx, monitorID, q)
		if err != nil || first.NextCursor == "" {
			t.Fatalf("first page err=%v cursor=%q", err, first.NextCursor)
		}
		q.Cursor = first.NextCursor
		if _, err := repo.ListPage(ctx, otherID, q); !errors.Is(err, ports.ErrInvalidCursor) {
			t.Fatalf("err=%v want ErrInvalidCursor for another monitor", err)
		}
	})

	t.Run("cursor_bound_to_exact_range", func(t *testing.T) {
		q := full
		q.Limit = 2
		first, err := repo.ListPage(ctx, monitorID, q)
		if err != nil || first.NextCursor == "" {
			t.Fatalf("first page err=%v cursor=%q", err, first.NextCursor)
		}
		// Wider range that still contains the cursor position must also be rejected.
		wider := ports.CheckQuery{From: base.Add(-time.Hour), To: base.Add(2 * time.Hour), Limit: 2, Cursor: first.NextCursor}
		if _, err := repo.ListPage(ctx, monitorID, wider); !errors.Is(err, ports.ErrInvalidCursor) {
			t.Fatalf("err=%v want ErrInvalidCursor for different range", err)
		}
	})

	t.Run("ascending_pages_oldest_first", func(t *testing.T) {
		var got []time.Time
		q := full
		q.Limit = 3
		q.Ascending = true
		for pages := 0; ; pages++ {
			if pages > total {
				t.Fatal("cursor did not terminate")
			}
			page, err := repo.ListPage(ctx, monitorID, q)
			if err != nil {
				t.Fatalf("ListPage: %v", err)
			}
			for _, r := range page.Items {
				got = append(got, r.ScheduledAt)
			}
			if page.NextCursor == "" {
				break
			}
			q.Cursor = page.NextCursor
		}
		if len(got) != total {
			t.Fatalf("items=%d want %d", len(got), total)
		}
		for i := 1; i < len(got); i++ {
			if !got[i].After(got[i-1]) {
				t.Fatalf("not strictly ascending at %d: %v", i, got)
			}
		}
	})

	t.Run("cursor_bound_to_direction", func(t *testing.T) {
		q := full
		q.Limit = 2
		first, err := repo.ListPage(ctx, monitorID, q)
		if err != nil || first.NextCursor == "" {
			t.Fatalf("first page err=%v cursor=%q", err, first.NextCursor)
		}
		q.Cursor = first.NextCursor
		q.Ascending = true
		if _, err := repo.ListPage(ctx, monitorID, q); !errors.Is(err, ports.ErrInvalidCursor) {
			t.Fatalf("err=%v want ErrInvalidCursor for other direction", err)
		}
	})

	t.Run("scanned_reports_read_work", func(t *testing.T) {
		q := full
		q.Limit = 3
		page, err := repo.ListPage(ctx, monitorID, q)
		if err != nil {
			t.Fatal(err)
		}
		if page.Scanned < len(page.Items) {
			t.Fatalf("scanned=%d < items=%d", page.Scanned, len(page.Items))
		}
	})
}
