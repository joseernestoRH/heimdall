package http

import (
	"context"
	"encoding/json"
	stdhttp "net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

const secretHook = "https://hooks.example.com/services/T000/B000/secret-token"

func newTestIncidentServer(t *testing.T) (*Server, *memory.MonitorRepository, *memory.IncidentRepository) {
	t.Helper()
	clk := stubClock{now: historyClockNow}
	srv, repo, _ := newTestHistoryServer(t, clk)
	incidents := memory.NewIncidentRepository()
	srv.monitors.Incidents = usecases.NewListIncidents(incidents, repo)
	srv.monitors.Incident = usecases.NewGetIncident(incidents, incidents, repo)
	srv.monitors.MonitorIncidents = usecases.NewListMonitorIncidents(incidents, repo, clk)
	// Routes are registered at construction; rebuild with incident use cases set.
	return NewServer(":0", nil, srv.monitors, AuthDeps{}), repo, incidents
}

func openIncident(t *testing.T, repo *memory.IncidentRepository, owner, monitorID string, at time.Time, enqueue bool) incident.Incident {
	t.Helper()
	inc, err := incident.NewOpen(monitorID, at)
	if err != nil {
		t.Fatal(err)
	}
	inc.OwnerID = owner
	ev, err := incident.NewEvent(inc, incident.EventOpened, at)
	if err != nil {
		t.Fatal(err)
	}
	ev.Destination = incident.DestinationID(secretHook)
	tr, _ := repo.GetTracker(context.Background(), monitorID)
	tr.LastCheckSK, tr.LastCheckAt = at.String(), at
	if err := repo.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Event: ev, Enqueue: enqueue, Tracker: tr, ExpectedTrackerVersion: tr.Version,
	}); err != nil {
		t.Fatal(err)
	}
	return inc
}

func resolveIncident(t *testing.T, repo *memory.IncidentRepository, inc incident.Incident, at time.Time) {
	t.Helper()
	res, err := inc.Resolve(at, inc.Version)
	if err != nil {
		t.Fatal(err)
	}
	tr, _ := repo.GetTracker(context.Background(), inc.MonitorID)
	tr.LastCheckSK, tr.LastCheckAt = at.String(), at
	if err := repo.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionResolve, Incident: res, Tracker: tr, ExpectedTrackerVersion: tr.Version,
	}); err != nil {
		t.Fatal(err)
	}
}

func decode(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode %s: %v", raw, err)
	}
	return body
}

func TestIncidents_ListIsOwnerScopedWithMonitorNames(t *testing.T) {
	srv, monitors, incidents := newTestIncidentServer(t)
	seedHistoryMonitor(t, monitors, "m-a", "owner-a", true)
	seedHistoryMonitor(t, monitors, "m-b", "owner-b", true)
	a := openIncident(t, incidents, "owner-a", "m-a", historyClockNow.Add(-time.Hour), false)
	openIncident(t, incidents, "owner-b", "m-b", historyClockNow.Add(-30*time.Minute), false)

	rec := getAs(t, srv, "owner-a", "/api/v1/incidents")
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	body := decode(t, rec.Body.Bytes())
	items := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("items=%v", items)
	}
	item := items[0].(map[string]any)
	if item["id"] != a.ID || item["monitorName"] != "m-a" || item["state"] != "open" || item["durationSeconds"] != nil || item["resolvedAt"] != nil {
		t.Fatalf("item=%v", item)
	}
	if rec := getAs(t, srv, "", "/api/v1/incidents"); rec.Code != stdhttp.StatusUnauthorized {
		t.Fatalf("anonymous status=%d", rec.Code)
	}
	if rec := getAs(t, srv, "owner-a", "/api/v1/incidents?status=bogus"); rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("bad status filter=%d", rec.Code)
	}
}

func TestIncidents_CursorFromAnotherOwnerRejected(t *testing.T) {
	srv, monitors, incidents := newTestIncidentServer(t)
	seedHistoryMonitor(t, monitors, "m-a", "owner-a", true)
	for i := 0; i < 3; i++ {
		inc := openIncident(t, incidents, "owner-a", "m-a", historyClockNow.Add(-time.Duration(10-2*i)*time.Hour), false)
		resolveIncident(t, incidents, inc, historyClockNow.Add(-time.Duration(9-2*i)*time.Hour))
	}
	rec := getAs(t, srv, "owner-a", "/api/v1/incidents?limit=1")
	body := decode(t, rec.Body.Bytes())
	cursor, _ := body["nextCursor"].(string)
	if cursor == "" {
		t.Fatalf("expected cursor: %v", body)
	}
	if rec := getAs(t, srv, "owner-b", "/api/v1/incidents?limit=1&cursor="+url.QueryEscape(cursor)); rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("foreign cursor status=%d body=%s", rec.Code, rec.Body)
	}
	resolved := decode(t, getAs(t, srv, "owner-a", "/api/v1/incidents?status=resolved").Body.Bytes())
	first := resolved["items"].([]any)[0].(map[string]any)
	if first["durationSeconds"].(float64) != 3600 {
		t.Fatalf("duration=%v", first["durationSeconds"])
	}
}

func TestIncidents_DetailHidesDestinationAndRejectsOtherOwners(t *testing.T) {
	srv, monitors, incidents := newTestIncidentServer(t)
	seedHistoryMonitor(t, monitors, "m-a", "owner-a", true)
	inc := openIncident(t, incidents, "owner-a", "m-a", historyClockNow.Add(-time.Hour), true)
	if err := incidents.MarkAttempt(context.Background(), incident.StableEventID(inc.ID, incident.EventOpened), 0, ports.DeliveryAttempt{
		Attempts: 1, NextAttempt: historyClockNow.Add(time.Minute), LastError: "http_status 503", At: historyClockNow,
	}); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/incidents/" + url.PathEscape(inc.ID)

	rec := getAs(t, srv, "owner-a", path)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
	raw := rec.Body.String()
	for _, leak := range []string{"hooks.example.com", "secret-token", "whd1_", "destination", "payload"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("detail leaks %q: %s", leak, raw)
		}
	}
	body := decode(t, rec.Body.Bytes())
	deliveries := body["deliveries"].([]any)
	if len(deliveries) != 1 {
		t.Fatalf("deliveries=%v", deliveries)
	}
	d := deliveries[0].(map[string]any)
	if d["type"] != "opened" || d["state"] != "pending" || d["attempts"].(float64) != 1 || d["lastError"] != "http_status 503" || d["nextAttemptAt"] == nil {
		t.Fatalf("delivery=%v", d)
	}

	for _, tc := range []struct{ owner, path string }{
		{"owner-b", path},
		{"owner-a", "/api/v1/incidents/not-an-id"},
		{"owner-a", "/api/v1/incidents/" + url.PathEscape(incident.StableIncidentID("m-a", historyClockNow))},
	} {
		rec := getAs(t, srv, tc.owner, tc.path)
		if rec.Code != stdhttp.StatusNotFound || !strings.Contains(rec.Body.String(), "incident not found") {
			t.Fatalf("%s %s status=%d body=%s", tc.owner, tc.path, rec.Code, rec.Body)
		}
	}
}

func TestMonitorIncidents_WindowAndOwnership(t *testing.T) {
	srv, monitors, incidents := newTestIncidentServer(t)
	seedHistoryMonitor(t, monitors, "m-a", "owner-a", true)
	old := openIncident(t, incidents, "owner-a", "m-a", historyClockNow.Add(-30*time.Hour), false)
	resolveIncident(t, incidents, old, historyClockNow.Add(-29*time.Hour))
	cur := openIncident(t, incidents, "owner-a", "m-a", historyClockNow.Add(-2*time.Hour), false)

	body := decode(t, getAs(t, srv, "owner-a", "/api/v1/monitors/m-a/incidents?window=24h").Body.Bytes())
	items := body["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["id"] != cur.ID {
		t.Fatalf("24h items=%v", items)
	}
	if name := items[0].(map[string]any)["monitorName"]; name == nil || name == "" {
		t.Fatalf("monitorName=%v, want the owned monitor's name", name)
	}
	if w := body["window"].(map[string]any); w["duration"] != "24h" {
		t.Fatalf("window=%v", w)
	}
	body = decode(t, getAs(t, srv, "owner-a", "/api/v1/monitors/m-a/incidents?window=7d").Body.Bytes())
	if items := body["items"].([]any); len(items) != 2 {
		t.Fatalf("7d items=%v", items)
	}
	if rec := getAs(t, srv, "owner-b", "/api/v1/monitors/m-a/incidents"); rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("cross-owner status=%d", rec.Code)
	}
	if rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m-a/incidents?window=2d"); rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("bad window status=%d", rec.Code)
	}
}

func openIncidentAt(t *testing.T, repo *memory.IncidentRepository, owner, monitorID, locationID string, at time.Time) incident.Incident {
	t.Helper()
	inc, err := incident.NewOpenAt(monitorID, locationID, at)
	if err != nil {
		t.Fatal(err)
	}
	inc.OwnerID = owner
	scope := incident.LocationScope(monitorID, locationID)
	tr, _ := repo.GetTracker(context.Background(), scope)
	tr.LastCheckSK, tr.LastCheckAt = at.String(), at
	if err := repo.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Tracker: tr,
	}); err != nil {
		t.Fatal(err)
	}
	return inc
}

func TestIncidents_ReadsIncludeLocationID(t *testing.T) {
	srv, monitors, incidents := newTestIncidentServer(t)
	seedHistoryMonitor(t, monitors, "m-a", "owner-a", true)
	pub := openIncident(t, incidents, "owner-a", "m-a", historyClockNow.Add(-time.Hour), false)
	agent := openIncidentAt(t, incidents, "owner-a", "m-a", "agent:agent-a", historyClockNow.Add(-30*time.Minute))

	list := decode(t, getAs(t, srv, "owner-a", "/api/v1/incidents").Body.Bytes())
	items := list["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items=%v", items)
	}
	got := map[string]string{}
	for _, raw := range items {
		item := raw.(map[string]any)
		got[item["id"].(string)] = item["locationId"].(string)
	}
	if got[pub.ID] != "public" || got[agent.ID] != "agent:agent-a" {
		t.Fatalf("list locations=%v", got)
	}

	detail := decode(t, getAs(t, srv, "owner-a", "/api/v1/incidents/"+url.PathEscape(agent.ID)).Body.Bytes())
	if detail["locationId"] != "agent:agent-a" {
		t.Fatalf("detail locationId=%v", detail["locationId"])
	}

	window := decode(t, getAs(t, srv, "owner-a", "/api/v1/monitors/m-a/incidents?window=24h").Body.Bytes())
	windowItems := window["items"].([]any)
	if len(windowItems) != 2 {
		t.Fatalf("window items=%v", windowItems)
	}
	windowGot := map[string]string{}
	for _, raw := range windowItems {
		item := raw.(map[string]any)
		loc, _ := item["locationId"].(string)
		windowGot[item["id"].(string)] = loc
	}
	if windowGot[pub.ID] != "public" || windowGot[agent.ID] != "agent:agent-a" {
		t.Fatalf("window locations=%v", windowGot)
	}
}

func TestIncidents_LegacyEmptyLocationReadsAsPublic(t *testing.T) {
	srv, monitors, incidents := newTestIncidentServer(t)
	seedHistoryMonitor(t, monitors, "m-a", "owner-a", true)
	inc, err := incident.NewOpen("m-a", historyClockNow.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	inc.OwnerID = "owner-a"
	inc.LocationID = ""
	tr, _ := incidents.GetTracker(context.Background(), "m-a")
	if err := incidents.ApplyTransition(context.Background(), ports.IncidentTransition{
		Action: incident.ActionOpen, Incident: inc, Tracker: tr,
	}); err != nil {
		t.Fatal(err)
	}

	item := decode(t, getAs(t, srv, "owner-a", "/api/v1/incidents").Body.Bytes())["items"].([]any)[0].(map[string]any)
	if item["locationId"] != "public" {
		t.Fatalf("legacy locationId=%v want public", item["locationId"])
	}

	window := decode(t, getAs(t, srv, "owner-a", "/api/v1/monitors/m-a/incidents?window=24h").Body.Bytes())
	windowItems := window["items"].([]any)
	if len(windowItems) != 1 {
		t.Fatalf("legacy window items=%v", windowItems)
	}
	if windowItems[0].(map[string]any)["locationId"] != "public" {
		t.Fatalf("legacy window locationId=%v want public", windowItems[0].(map[string]any)["locationId"])
	}
}
