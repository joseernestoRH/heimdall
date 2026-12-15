package devfixtures_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/devfixtures"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

var now = time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)

func TestSeedMixedCoversEveryStatusThroughRealReadModels(t *testing.T) {
	ctx := context.Background()
	clk := fixedClock{now: now}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{
		Clock: clk, MaxRecordsPerMonitor: devfixtures.MinChecksPerMonitor, MaxRecordsTotal: devfixtures.MinChecksTotal,
	})
	incidents := memory.NewIncidentRepository()
	retention := 7 * 24 * time.Hour
	eval := usecases.NewEvaluateIncident(checks, incidents, clk, usecases.EvaluateIncidentOptions{
		Monitors: monitors, OpenAfter: 2, ResolveAfter: 2, Lookback: retention,
		WebhookURL: "https://hooks.fixture.invalid/heimdall",
	})
	res, err := devfixtures.Seed(ctx, "mixed", devfixtures.Deps{Monitors: monitors, Checks: checks, Evaluate: eval, Retention: retention}, now)
	if err != nil {
		t.Fatal(err)
	}
	if res.Monitors != 8 || res.Checks == 0 {
		t.Fatalf("result=%+v", res)
	}

	ov, err := usecases.NewGetOverview(monitors, checks, incidents, clk, retention, usecases.OverviewLimits{}).
		Execute(ctx, usecases.OverviewInput{OwnerID: devfixtures.PrimaryOwner})
	if err != nil {
		t.Fatal(err)
	}
	want := map[check.Status]int{
		check.StatusHealthy: 3, check.StatusUnhealthy: 1, check.StatusUnknown: 1,
		check.StatusPending: 1, check.StatusPaused: 1,
	}
	for s, n := range want {
		if ov.Counts[s] != n {
			t.Fatalf("counts=%v want %v", ov.Counts, want)
		}
	}
	if ov.OpenIncidents != 1 {
		t.Fatalf("open incidents=%d", ov.OpenIncidents)
	}
	truncated := 0
	for _, r := range ov.Rows {
		if !strings.HasPrefix(r.Monitor.Name, "Fixture: ") || !strings.HasSuffix(strings.SplitN(r.Monitor.URL, "/", 4)[2], ".fixture.invalid") {
			t.Fatalf("fixture not labeled: %q %q", r.Monitor.Name, r.Monitor.URL)
		}
		if r.Summary.Coverage.TruncatedReason == usecases.TruncatedSampleLimit {
			truncated++
		}
	}
	if truncated == 0 {
		t.Fatal("expected a truncated (sample_limit) fixture in the 24h overview")
	}

	page, err := incidents.ListByOwner(ctx, devfixtures.PrimaryOwner, ports.IncidentListQuery{})
	if err != nil {
		t.Fatal(err)
	}
	open, resolved := 0, 0
	for _, inc := range page.Items {
		if inc.State == incident.StateOpen {
			open++
		} else {
			resolved++
		}
		if _, err := incidents.GetEvent(ctx, incident.StableEventID(inc.ID, incident.EventOpened)); err != nil {
			t.Fatalf("incident %s has no outbox event: %v", inc.ID, err)
		}
	}
	if open != 1 || resolved < 2 {
		t.Fatalf("incidents open=%d resolved=%d", open, resolved)
	}

	other, err := usecases.NewGetOverview(monitors, checks, incidents, clk, retention, usecases.OverviewLimits{}).
		Execute(ctx, usecases.OverviewInput{OwnerID: devfixtures.SecondaryOwner})
	if err != nil || len(other.Rows) != 1 || other.Rows[0].Monitor.ID != "fx-tenant-b" {
		t.Fatalf("secondary owner rows=%v err=%v", other.Rows, err)
	}
}

func TestSeedEmptyAndUnknownScenario(t *testing.T) {
	monitors := memory.NewMonitorRepository()
	deps := devfixtures.Deps{Monitors: monitors, Checks: memory.NewCheckRepository()}
	if res, err := devfixtures.Seed(context.Background(), "empty", deps, now); err != nil || res.Monitors != 0 {
		t.Fatalf("empty res=%+v err=%v", res, err)
	}
	if _, err := devfixtures.Seed(context.Background(), "prod", deps, now); err == nil {
		t.Fatal("expected unknown scenario error")
	}
}
