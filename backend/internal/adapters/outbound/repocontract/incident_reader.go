package repocontract

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// IncidentStore is an adapter implementing both incident ports.
type IncidentStore interface {
	ports.IncidentRepository
	ports.IncidentReader
}

// RunIncidentReader exercises owner-scoped incident reads shared by memory
// and DynamoDB adapters. Owners and monitors are unique per subtest.
func RunIncidentReader(t *testing.T, repo IncidentStore, now time.Time) {
	t.Helper()
	ctx := context.Background()
	now = now.UTC().Truncate(time.Millisecond)

	// open writes an incident for owner via the transactional write path.
	open := func(t *testing.T, owner, monitorID string, at time.Time) incident.Incident {
		t.Helper()
		tr, err := repo.GetTracker(ctx, monitorID)
		if err != nil {
			t.Fatal(err)
		}
		inc, err := incident.NewOpen(monitorID, at)
		if err != nil {
			t.Fatal(err)
		}
		inc.OwnerID = owner
		tr.MonitorID = monitorID
		tr.LastCheckSK = at.Format(time.RFC3339Nano)
		tr.LastCheckAt = at
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
			Action: incident.ActionOpen, Incident: inc, Tracker: tr, ExpectedTrackerVersion: tr.Version,
		}); err != nil {
			t.Fatalf("open: %v", err)
		}
		return inc
	}
	resolve := func(t *testing.T, inc incident.Incident, at time.Time) incident.Incident {
		t.Helper()
		tr, err := repo.GetTracker(ctx, inc.MonitorID)
		if err != nil {
			t.Fatal(err)
		}
		res, err := inc.Resolve(at, inc.Version)
		if err != nil {
			t.Fatal(err)
		}
		tr.LastCheckSK = at.Format(time.RFC3339Nano)
		tr.LastCheckAt = at
		if err := repo.ApplyTransition(ctx, ports.IncidentTransition{
			Action: incident.ActionResolve, Incident: res, Tracker: tr, ExpectedTrackerVersion: tr.Version,
		}); err != nil {
			t.Fatalf("resolve: %v", err)
		}
		return res
	}
	ids := func(items []incident.Incident) []string {
		out := make([]string, len(items))
		for i, inc := range items {
			out[i] = inc.ID
		}
		return out
	}

	t.Run("owner_isolation_and_status_filters", func(t *testing.T) {
		ownerA, ownerB := uniqueID(t, "owner-a"), uniqueID(t, "owner-b")
		m1, m2, m3 := uniqueID(t, "m1"), uniqueID(t, "m2"), uniqueID(t, "m3")
		old := resolve(t, open(t, ownerA, m1, now.Add(-3*time.Hour)), now.Add(-2*time.Hour))
		active := open(t, ownerA, m2, now.Add(-time.Hour))
		foreign := open(t, ownerB, m3, now.Add(-30*time.Minute))

		all, err := repo.ListByOwner(ctx, ownerA, ports.IncidentListQuery{Status: ports.IncidentStatusAll})
		if err != nil {
			t.Fatal(err)
		}
		if got := ids(all.Items); len(got) != 2 || got[0] != active.ID || got[1] != old.ID {
			t.Fatalf("all=%v want [%s %s]", got, active.ID, old.ID)
		}
		if all.Items[0].OwnerID != ownerA || all.Items[0].State != incident.StateOpen {
			t.Fatalf("item=%+v", all.Items[0])
		}
		openPage, err := repo.ListByOwner(ctx, ownerA, ports.IncidentListQuery{Status: ports.IncidentStatusOpen})
		if err != nil || len(openPage.Items) != 1 || openPage.Items[0].ID != active.ID {
			t.Fatalf("open=%v err=%v", ids(openPage.Items), err)
		}
		resolved, err := repo.ListByOwner(ctx, ownerA, ports.IncidentListQuery{Status: ports.IncidentStatusResolved})
		if err != nil || len(resolved.Items) != 1 || resolved.Items[0].ID != old.ID || resolved.Items[0].ResolvedAt == nil {
			t.Fatalf("resolved=%v err=%v", ids(resolved.Items), err)
		}
		other, err := repo.ListByOwner(ctx, ownerB, ports.IncidentListQuery{})
		if err != nil || len(other.Items) != 1 || other.Items[0].ID != foreign.ID {
			t.Fatalf("ownerB=%v err=%v", ids(other.Items), err)
		}
		// Resolving removes the incident from the open index.
		resolve(t, active, now)
		openPage, err = repo.ListByOwner(ctx, ownerA, ports.IncidentListQuery{Status: ports.IncidentStatusOpen})
		if err != nil || len(openPage.Items) != 0 {
			t.Fatalf("open after resolve=%v err=%v", ids(openPage.Items), err)
		}
	})

	t.Run("pagination_and_cursor_binding", func(t *testing.T) {
		owner := uniqueID(t, "owner")
		var want []string
		for i := 0; i < 5; i++ {
			inc := resolve(t, open(t, owner, uniqueID(t, "m")+string(rune('a'+i)), now.Add(-time.Duration(10-i)*time.Hour)), now.Add(-time.Duration(9-i)*time.Hour))
			want = append([]string{inc.ID}, want...)
		}
		var got []string
		cursor := ""
		for pages := 0; pages < 10; pages++ {
			p, err := repo.ListByOwner(ctx, owner, ports.IncidentListQuery{Limit: 2, Cursor: cursor})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Items) > 2 {
				t.Fatalf("page size %d", len(p.Items))
			}
			got = append(got, ids(p.Items)...)
			if p.NextCursor == "" {
				break
			}
			if pages == 0 {
				if _, err := repo.ListByOwner(ctx, uniqueID(t, "intruder"), ports.IncidentListQuery{Limit: 2, Cursor: p.NextCursor}); !errors.Is(err, ports.ErrInvalidCursor) {
					t.Fatalf("foreign owner cursor err=%v", err)
				}
				if _, err := repo.ListByOwner(ctx, owner, ports.IncidentListQuery{Status: ports.IncidentStatusOpen, Limit: 2, Cursor: p.NextCursor}); !errors.Is(err, ports.ErrInvalidCursor) {
					t.Fatalf("foreign status cursor err=%v", err)
				}
			}
			cursor = p.NextCursor
		}
		if len(got) != len(want) {
			t.Fatalf("got=%v want=%v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got=%v want=%v", got, want)
			}
		}
		if _, err := repo.ListByOwner(ctx, owner, ports.IncidentListQuery{Cursor: "%%%"}); !errors.Is(err, ports.ErrInvalidCursor) {
			t.Fatalf("garbage cursor err=%v", err)
		}
	})

	t.Run("owner_less_incidents_are_not_listed", func(t *testing.T) {
		mon := uniqueID(t, "m")
		open(t, "", mon, now.Add(-time.Hour))
		p, err := repo.ListByOwner(ctx, "", ports.IncidentListQuery{})
		if err != nil || len(p.Items) != 0 {
			t.Fatalf("empty owner list=%v err=%v", ids(p.Items), err)
		}
	})

	t.Run("list_by_monitor_window_and_get", func(t *testing.T) {
		owner, mon := uniqueID(t, "owner"), uniqueID(t, "m")
		before := resolve(t, open(t, owner, mon, now.Add(-10*time.Hour)), now.Add(-9*time.Hour))
		spanning := resolve(t, open(t, owner, mon, now.Add(-5*time.Hour)), now.Add(-3*time.Hour))
		current := open(t, owner, mon, now.Add(-time.Hour))

		got, err := repo.ListByMonitor(ctx, mon, now.Add(-4*time.Hour), now, 100)
		if err != nil {
			t.Fatal(err)
		}
		if !got.Complete || got.NextCursor != "" {
			t.Fatalf("complete=%v next=%q", got.Complete, got.NextCursor)
		}
		if g := ids(got.Items); len(g) != 2 || g[0] != current.ID || g[1] != spanning.ID {
			t.Fatalf("window=%v want [%s %s]", g, current.ID, spanning.ID)
		}
		// to before the current incident excludes it.
		got, err = repo.ListByMonitor(ctx, mon, now.Add(-11*time.Hour), now.Add(-2*time.Hour), 100)
		if err != nil {
			t.Fatal(err)
		}
		if g := ids(got.Items); len(g) != 2 || g[0] != spanning.ID || g[1] != before.ID {
			t.Fatalf("early window=%v", g)
		}
		// Truncation: limit 1 with more overlapping incidents must set Complete=false.
		short, err := repo.ListByMonitor(ctx, mon, now.Add(-4*time.Hour), now, 1)
		if err != nil {
			t.Fatal(err)
		}
		if short.Complete || short.NextCursor == "" || len(short.Items) != 1 || short.Items[0].ID != current.ID {
			t.Fatalf("truncated page=%+v", short)
		}

		inc, err := repo.GetIncident(ctx, mon, spanning.OpenedAt)
		if err != nil || inc.ID != spanning.ID || inc.OwnerID != owner || inc.State != incident.StateResolved || inc.ResolvedAt == nil {
			t.Fatalf("get=%+v err=%v", inc, err)
		}
		if _, err := repo.GetIncident(ctx, mon, now.Add(-7*time.Hour)); !errors.Is(err, ports.ErrNotFound) {
			t.Fatalf("missing get err=%v", err)
		}
	})
}
