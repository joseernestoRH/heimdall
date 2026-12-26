package usecases_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

func seedOverviewMonitor(t *testing.T, repo ports.MonitorRepository, id, owner string, enabled bool, created time.Time) {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: owner, Name: "Fixture " + id, URL: "https://status.example.com/" + id,
		Interval: time.Minute, Timeout: 5 * time.Second, Enabled: enabled,
		CreatedAt: created, UpdatedAt: created, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
}

type overviewFixture struct {
	monitors  *memory.MonitorRepository
	checks    *memory.CheckRepository
	incidents *memory.IncidentRepository
}

func newOverviewFixture() overviewFixture {
	return overviewFixture{
		monitors:  memory.NewMonitorRepository(),
		checks:    memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: fixedClock{now: historyNow}}),
		incidents: memory.NewIncidentRepository(),
	}
}

func (f overviewFixture) uc(limits usecases.OverviewLimits) *usecases.GetOverview {
	return usecases.NewGetOverview(f.monitors, f.checks, f.incidents, fixedClock{now: historyNow}, 7*24*time.Hour, limits)
}

func TestOverview_CountsStatusesOwnerScopedWithOpenIncidents(t *testing.T) {
	f := newOverviewFixture()
	base := historyNow.Add(-48 * time.Hour)
	seedOverviewMonitor(t, f.monitors, "healthy", "owner-a", true, base)
	seedOverviewMonitor(t, f.monitors, "down", "owner-a", true, base.Add(time.Second))
	seedOverviewMonitor(t, f.monitors, "paused", "owner-a", false, base.Add(2*time.Second))
	seedOverviewMonitor(t, f.monitors, "new", "owner-a", true, base.Add(3*time.Second))
	seedOverviewMonitor(t, f.monitors, "foreign", "owner-b", true, base)
	for i := 1; i <= 3; i++ {
		putEligible(t, f.checks, "healthy", historyNow.Add(-time.Duration(i)*time.Minute), true)
		putEligible(t, f.checks, "down", historyNow.Add(-time.Duration(i)*time.Minute), false)
		putEligible(t, f.checks, "foreign", historyNow.Add(-time.Duration(i)*time.Minute), false)
	}
	putCanceled(t, f.checks, "healthy", historyNow.Add(-30*time.Second))
	inc, _ := incident.NewOpen("down", historyNow.Add(-2*time.Minute))
	inc.OwnerID = "owner-a"
	if err := f.incidents.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Tracker: incident.Tracker{MonitorID: "down", LastCheckSK: "x"},
	}); err != nil {
		t.Fatal(err)
	}

	got, err := f.uc(usecases.OverviewLimits{}).Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 4 || got.NextCursor != "" {
		t.Fatalf("rows=%d next=%q", len(got.Rows), got.NextCursor)
	}
	want := map[check.Status]int{check.StatusHealthy: 1, check.StatusUnhealthy: 1, check.StatusPaused: 1, check.StatusPending: 1}
	for s, n := range want {
		if got.Counts[s] != n {
			t.Fatalf("counts=%v want %v", got.Counts, want)
		}
	}
	if got.OpenIncidents != 1 || !got.OpenIncidentsComplete || got.OpenIncidentsUnknown != 0 {
		t.Fatalf("openIncidents=%d unknown=%d complete=%v", got.OpenIncidents, got.OpenIncidentsUnknown, got.OpenIncidentsComplete)
	}
	if !got.WholeFleet || got.HasMore {
		t.Fatalf("wholeFleet=%v hasMore=%v", got.WholeFleet, got.HasMore)
	}
	byID := map[string]usecases.OverviewRow{}
	for _, r := range got.Rows {
		if r.Monitor.OwnerID != "owner-a" {
			t.Fatalf("foreign row %s", r.Monitor.ID)
		}
		if !r.IncidentKnown {
			t.Fatalf("row %s IncidentKnown=false", r.Monitor.ID)
		}
		byID[r.Monitor.ID] = r
	}
	if byID["down"].OpenIncident == nil || byID["down"].OpenIncident.ID != inc.ID {
		t.Fatalf("down incident=%v", byID["down"].OpenIncident)
	}
	h := byID["healthy"]
	if len(h.Recent) != 4 || h.Recent[0].FailureReason != check.ReasonCanceled {
		t.Fatalf("recent=%v (canceled must be returned newest first)", h.Recent)
	}
	if h.Summary.Summary.Eligible != 3 || h.Summary.Summary.Excluded != 1 || h.Summary.Summary.UptimeRatio == nil || *h.Summary.Summary.UptimeRatio != 1 {
		t.Fatalf("healthy summary=%+v", h.Summary.Summary)
	}
	if p := byID["new"]; p.Summary.Summary.UptimeRatio != nil || p.Summary.Summary.Latency != nil || len(p.Recent) != 0 {
		t.Fatalf("pending row fabricated data: %+v", p.Summary.Summary)
	}
	// Pooled samples, never a percentile average.
	if got.Fleet.Eligible != 6 || got.Fleet.Healthy != 3 || got.Fleet.UptimeRatio == nil || *got.Fleet.UptimeRatio != 0.5 {
		t.Fatalf("fleet=%+v", got.Fleet)
	}
}

func TestOverview_EmptyOwnerHasNullFleetUptime(t *testing.T) {
	f := newOverviewFixture()
	got, err := f.uc(usecases.OverviewLimits{}).Execute(context.Background(), usecases.OverviewInput{OwnerID: "nobody"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 0 || got.Fleet.UptimeRatio != nil || got.Window != usecases.DefaultSummaryWindow {
		t.Fatalf("empty overview=%+v", got)
	}
}

func TestOverview_PerMonitorSampleLimitTruncates(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewMonitor(t, f.monitors, "busy", "owner-a", true, historyNow.Add(-48*time.Hour))
	for i := 1; i <= 40; i++ {
		putEligible(t, f.checks, "busy", historyNow.Add(-time.Duration(i)*time.Minute), true)
	}
	limits := usecases.OverviewLimits{RecentChecks: 5, PerMonitor: usecases.HistoryLimits{SummaryMaxSamples: 10}}
	got, err := f.uc(limits).Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: 24 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	r := got.Rows[0]
	if !r.Summary.Truncated() || r.Summary.Coverage.TruncatedReason != usecases.TruncatedSampleLimit || r.Summary.Coverage.Complete {
		t.Fatalf("coverage=%+v", r.Summary.Coverage)
	}
	if r.Summary.Summary.Eligible != 10 || len(r.Recent) != 5 {
		t.Fatalf("eligible=%d recent=%d", r.Summary.Summary.Eligible, len(r.Recent))
	}
	if got.Fleet.Complete || got.Fleet.TruncatedRows != 1 {
		t.Fatalf("fleet=%+v", got.Fleet)
	}
}

type blockingChecks struct{ ports.CheckRepository }

func (blockingChecks) ListPage(ctx context.Context, _ string, _ ports.CheckQuery) (ports.CheckPage, error) {
	<-ctx.Done()
	return ports.CheckPage{}, ctx.Err()
}

func TestOverview_DeadlineReportsUnknownNeverHealthy(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewMonitor(t, f.monitors, "slow", "owner-a", true, historyNow.Add(-48*time.Hour))
	seedOverviewMonitor(t, f.monitors, "slow-paused", "owner-a", false, historyNow.Add(-47*time.Hour))
	uc := usecases.NewGetOverview(f.monitors, blockingChecks{f.checks}, f.incidents, fixedClock{now: historyNow}, 7*24*time.Hour,
		usecases.OverviewLimits{Deadline: 30 * time.Millisecond})
	got, err := uc.Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a"})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got.Rows {
		want := check.StatusUnknown
		if !r.Monitor.Enabled {
			want = check.StatusPaused
		}
		if r.Summary.Status != want || r.Summary.Coverage.TruncatedReason != usecases.TruncatedDeadline || r.Summary.Summary.UptimeRatio != nil {
			t.Fatalf("row %s status=%s coverage=%+v", r.Monitor.ID, r.Summary.Status, r.Summary.Coverage)
		}
	}
	if got.Counts[check.StatusHealthy] != 0 || got.Fleet.UptimeRatio != nil {
		t.Fatalf("deadline fabricated health: %+v %+v", got.Counts, got.Fleet)
	}
	if got.OpenIncidentsComplete || got.OpenIncidentsUnknown != 2 {
		t.Fatalf("deadline must mark incidents unknown: complete=%v unknown=%d", got.OpenIncidentsComplete, got.OpenIncidentsUnknown)
	}
	for _, r := range got.Rows {
		if r.IncidentKnown || r.OpenIncident != nil {
			t.Fatalf("deadline row must not invent incident absence: %+v", r)
		}
	}
}

func TestOverview_CanceledRequestReturnsError(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewMonitor(t, f.monitors, "m", "owner-a", true, historyNow.Add(-time.Hour))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := f.uc(usecases.OverviewLimits{}).Execute(ctx, usecases.OverviewInput{OwnerID: "owner-a"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v", err)
	}
}

func TestOverview_PaginationScopeAndInvalidWindow(t *testing.T) {
	f := newOverviewFixture()
	for i := 0; i < 3; i++ {
		seedOverviewMonitor(t, f.monitors, fmt.Sprintf("m%d", i), "owner-a", true, historyNow.Add(-time.Duration(10-i)*time.Hour))
	}
	uc := f.uc(usecases.OverviewLimits{})
	first, err := uc.Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Limit: 2})
	if err != nil || len(first.Rows) != 2 || first.NextCursor == "" || first.WholeFleet || !first.HasMore {
		t.Fatalf("first rows=%d next=%q whole=%v more=%v err=%v", len(first.Rows), first.NextCursor, first.WholeFleet, first.HasMore, err)
	}
	second, err := uc.Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Limit: 2, Cursor: first.NextCursor})
	if err != nil || len(second.Rows) != 1 || second.NextCursor != "" {
		t.Fatalf("second rows=%d next=%q err=%v", len(second.Rows), second.NextCursor, err)
	}
	// Last page of a mid-list walk is pagination-complete but never wholeFleet.
	if second.HasMore || second.WholeFleet || second.InputCursor == "" {
		t.Fatalf("last mid-list page hasMore=%v wholeFleet=%v inputCursor=%q", second.HasMore, second.WholeFleet, second.InputCursor)
	}
	if _, err := uc.Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: 2 * time.Hour}); !errors.Is(err, usecases.ErrInvalidWindow) {
		t.Fatalf("window err=%v", err)
	}
}

type failingOpenIncidents struct {
	ports.IncidentRepository
}

func (f failingOpenIncidents) GetOpenByMonitor(ctx context.Context, monitorID string) (incident.Incident, error) {
	<-ctx.Done()
	return incident.Incident{}, ctx.Err()
}

func TestOverview_IncidentTimeoutKeepsSummary(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewMonitor(t, f.monitors, "ok", "owner-a", true, historyNow.Add(-48*time.Hour))
	for i := 1; i <= 3; i++ {
		putEligible(t, f.checks, "ok", historyNow.Add(-time.Duration(i)*time.Minute), true)
	}
	incRepo := failingOpenIncidents{IncidentRepository: f.incidents}
	// Short overall deadline: summarize is fast; incident lookup blocks until deadline.
	uc := usecases.NewGetOverview(f.monitors, f.checks, incRepo, fixedClock{now: historyNow}, 7*24*time.Hour,
		usecases.OverviewLimits{Deadline: 80 * time.Millisecond})
	got, err := uc.Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("rows=%d", len(got.Rows))
	}
	r := got.Rows[0]
	if r.Summary.Status != check.StatusHealthy || r.Summary.Summary.Eligible != 3 {
		t.Fatalf("expected preserved healthy summary, got %+v", r.Summary)
	}
	if r.IncidentKnown || r.OpenIncident != nil {
		t.Fatalf("incident must be unknown: known=%v open=%v", r.IncidentKnown, r.OpenIncident)
	}
}

func TestOverview_ReduceToOneLocationIgnoresRemoved(t *testing.T) {
	f := newOverviewFixture()
	created := historyNow.Add(-48 * time.Hour)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m-loc", OwnerID: "owner-a", Name: "multi", URL: "https://example.com/health",
		Interval: time.Minute, Timeout: 5 * time.Second, Enabled: true,
		CreatedAt: created, UpdatedAt: created, Version: 1,
		Locations: []probe.Location{
			{Type: probe.LocationPublic},
			{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.monitors.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	pub, err := check.NewRecordAt("m-loc", "public", historyNow.Add(-2*time.Minute), check.Healthy(200, 20*time.Millisecond, historyNow), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentRec, err := check.NewRecordAt("m-loc", "agent:agent-a", historyNow.Add(-time.Minute), check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyNow), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.checks.Put(context.Background(), pub); err != nil {
		t.Fatal(err)
	}
	if err := f.checks.Put(context.Background(), agentRec); err != nil {
		t.Fatal(err)
	}
	reduced, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: m.ID, OwnerID: m.OwnerID, Name: m.Name, URL: m.URL,
		Interval: m.Interval, Timeout: m.Timeout, Enabled: true,
		CreatedAt: m.CreatedAt, UpdatedAt: historyNow, Version: m.Version,
		Locations: []probe.Location{{Type: probe.LocationPublic}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.monitors.Update(context.Background(), reduced); err != nil {
		t.Fatal(err)
	}

	got, err := f.uc(usecases.OverviewLimits{}).Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("rows=%d", len(got.Rows))
	}
	row := got.Rows[0]
	if row.Summary.Status != check.StatusHealthy {
		t.Fatalf("overview status=%s want remaining public location", row.Summary.Status)
	}
	if row.Summary.Summary.Eligible != 1 || row.Summary.Summary.Healthy != 1 {
		t.Fatalf("overview summary=%+v", row.Summary.Summary)
	}
	for _, rec := range row.Recent {
		if rec.LocationID == "agent:agent-a" {
			t.Fatalf("overview recent mixed removed location: %+v", rec)
		}
	}
}

func seedOverviewLocations(t *testing.T, repo ports.MonitorRepository, id string, locations []probe.Location) monitor.Monitor {
	t.Helper()
	created := historyNow.Add(-48 * time.Hour)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: "owner-a", Name: id, URL: "https://example.com/health",
		Interval: time.Minute, Timeout: 5 * time.Second, Enabled: true,
		CreatedAt: created, UpdatedAt: created, Version: 1, Locations: locations,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func openOverviewIncident(t *testing.T, repo *memory.IncidentRepository, owner, monitorID, locationID string, at time.Time) incident.Incident {
	t.Helper()
	inc, err := incident.NewOpenAt(monitorID, locationID, at)
	if err != nil {
		t.Fatal(err)
	}
	inc.OwnerID = owner
	scope := incident.LocationScope(monitorID, locationID)
	if err := repo.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Tracker: incident.Tracker{MonitorID: scope, LastCheckSK: "x"},
	}); err != nil {
		t.Fatal(err)
	}
	return inc
}

func TestOverview_PublicHealthyAgentIncidentReportsAgent(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewLocations(t, f.monitors, "m-mix", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	pub, err := check.NewRecordAt("m-mix", "public", historyNow.Add(-time.Minute), check.Healthy(200, 20*time.Millisecond, historyNow), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.checks.Put(context.Background(), pub); err != nil {
		t.Fatal(err)
	}
	agentInc := openOverviewIncident(t, f.incidents, "owner-a", "m-mix", "agent:agent-a", historyNow.Add(-2*time.Minute))

	got, err := f.uc(usecases.OverviewLimits{}).Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Rows) != 1 {
		t.Fatalf("rows=%d", len(got.Rows))
	}
	row := got.Rows[0]
	if !row.IncidentKnown || row.OpenIncident == nil || row.OpenIncident.ID != agentInc.ID {
		t.Fatalf("want agent incident, known=%v open=%v", row.IncidentKnown, row.OpenIncident)
	}
}

func TestOverview_RemovedLocationOpenIncidentIgnored(t *testing.T) {
	f := newOverviewFixture()
	m := seedOverviewLocations(t, f.monitors, "m-rm", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	openOverviewIncident(t, f.incidents, "owner-a", "m-rm", "public", historyNow.Add(-3*time.Minute))
	reduced, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: m.ID, OwnerID: m.OwnerID, Name: m.Name, URL: m.URL,
		Interval: m.Interval, Timeout: m.Timeout, Enabled: true,
		CreatedAt: m.CreatedAt, UpdatedAt: historyNow, Version: m.Version,
		Locations: []probe.Location{{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.monitors.Update(context.Background(), reduced); err != nil {
		t.Fatal(err)
	}

	got, err := f.uc(usecases.OverviewLimits{}).Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	row := got.Rows[0]
	if !row.IncidentKnown {
		t.Fatal("remaining location incident lookup must complete")
	}
	if row.OpenIncident != nil {
		t.Fatalf("removed public incident still shown: %+v", row.OpenIncident)
	}
}

func TestOverview_LegacyPublicMonitorOpenIncident(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewMonitor(t, f.monitors, "legacy", "owner-a", true, historyNow.Add(-48*time.Hour))
	inc := openOverviewIncident(t, f.incidents, "owner-a", "legacy", "public", historyNow.Add(-time.Minute))

	got, err := f.uc(usecases.OverviewLimits{}).Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	row := got.Rows[0]
	if !row.IncidentKnown || row.OpenIncident == nil || row.OpenIncident.ID != inc.ID {
		t.Fatalf("legacy public incident=%v known=%v", row.OpenIncident, row.IncidentKnown)
	}
}

func TestOverview_TwoCurrentOpenIncidentsReturnsOldest(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewLocations(t, f.monitors, "m-two", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	oldest := openOverviewIncident(t, f.incidents, "owner-a", "m-two", "agent:agent-a", historyNow.Add(-5*time.Minute))
	openOverviewIncident(t, f.incidents, "owner-a", "m-two", "public", historyNow.Add(-time.Minute))

	got, err := f.uc(usecases.OverviewLimits{}).Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	row := got.Rows[0]
	if !row.IncidentKnown || row.OpenIncident == nil || row.OpenIncident.ID != oldest.ID {
		t.Fatalf("want oldest current incident %s, got %+v", oldest.ID, row.OpenIncident)
	}
}

type failAgentOpenIncidents struct {
	ports.IncidentRepository
}

func (f failAgentOpenIncidents) GetOpenByMonitor(ctx context.Context, monitorID string) (incident.Incident, error) {
	_, loc := incident.SplitLocationScope(monitorID)
	if loc != "public" {
		return incident.Incident{}, errors.New("agent open pointer unavailable")
	}
	return f.IncidentRepository.GetOpenByMonitor(ctx, monitorID)
}

func TestOverview_IncompleteLocationReadDoesNotReportNone(t *testing.T) {
	f := newOverviewFixture()
	seedOverviewLocations(t, f.monitors, "m-inc", []probe.Location{
		{Type: probe.LocationPublic},
		{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
	})
	uc := usecases.NewGetOverview(f.monitors, f.checks, failAgentOpenIncidents{IncidentRepository: f.incidents}, fixedClock{now: historyNow}, 7*24*time.Hour, usecases.OverviewLimits{})
	got, err := uc.Execute(context.Background(), usecases.OverviewInput{OwnerID: "owner-a", Window: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	row := got.Rows[0]
	if row.IncidentKnown {
		t.Fatal("incomplete agent read must not be known none")
	}
	if got.OpenIncidentsComplete || got.OpenIncidentsUnknown != 1 {
		t.Fatalf("complete=%v unknown=%d", got.OpenIncidentsComplete, got.OpenIncidentsUnknown)
	}
}
