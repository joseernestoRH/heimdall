package http

import (
	"bytes"
	"context"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/localseal"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func TestTypedProbeCRUDRoundtrip(t *testing.T) {
	srv := newTestServer(t)
	body := `{
		"name":"checkout",
		"url":"https://example.com/health",
		"intervalSeconds":30,
		"timeoutSeconds":5,
		"probeType":"multi_step",
		"probe":{
			"type":"multi_step",
			"version":1,
			"steps":[
				{"id":"s1","url":"https://example.com/login","method":"GET","assert":{"expectStatus":200}},
				{"id":"s2","url":"https://example.com/me","method":"GET","assert":{"expectStatus":200,"jsonPath":"ok","jsonEquals":"true"}}
			]
		}
	}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created monitorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.ProbeType != "multi_step" || created.Probe == nil || len(created.Probe.Steps) != 2 {
		t.Fatalf("create probe=%#v", created.Probe)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors/"+created.ID, nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("get status=%d", rec.Code)
	}
	var got monitorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Probe == nil || got.Probe.Steps[1].URL != "https://example.com/me" {
		t.Fatalf("roundtrip=%#v", got.Probe)
	}

	patch := `{"probeType":"http_assert","probe":{"type":"http_assert","version":1,"assert":{"url":"https://example.com/health","expectStatus":200,"jsonPath":"status","jsonEquals":"up"}}}`
	req = httptest.NewRequest(stdhttp.MethodPatch, "/api/v1/monitors/"+created.ID, bytes.NewBufferString(patch))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	req.Header.Set("If-Match", "1")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("patch status=%d body=%s", rec.Code, rec.Body.String())
	}
	var patched monitorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatal(err)
	}
	if patched.ProbeType != "http_assert" || patched.Probe == nil || patched.Probe.Assert == nil || patched.Probe.Assert.JSONEquals != "up" {
		t.Fatalf("patched=%#v", patched)
	}
}

func TestTypedProbeRejectsNestedTimeoutAboveMonitorBudget(t *testing.T) {
	srv := newTestServer(t)
	body := `{
		"name":"tcp-budget",
		"url":"https://example.com/health",
		"intervalSeconds":30,
		"timeoutSeconds":5,
		"probeType":"tcp",
		"probe":{"type":"tcp","version":1,"tcp":{"host":"example.com","port":443,"timeoutSeconds":6}}
	}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestTypedProbeRejectsNegativeAndOverflowTimeout(t *testing.T) {
	srv := newTestServer(t)
	for _, timeout := range []string{"-1", "9223372036854775807"} {
		body := `{
			"name":"tcp-bad-timeout",
			"url":"https://example.com/health",
			"intervalSeconds":30,
			"timeoutSeconds":5,
			"probeType":"dns",
			"probe":{"type":"dns","version":1,"dns":{"name":"example.com","qtype":"A","timeoutSeconds":` + timeout + `}}
		}`
		req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set(ownerHeader, "owner-a")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusBadRequest {
			t.Fatalf("timeout %s status=%d body=%s", timeout, rec.Code, rec.Body.String())
		}
	}
}

func TestTypedProbeOmittedTimeoutInheritsMonitorTimeout(t *testing.T) {
	srv := newTestServer(t)
	body := `{
		"name":"tcp-default",
		"url":"https://example.com/health",
		"intervalSeconds":30,
		"timeoutSeconds":7,
		"probeType":"tcp",
		"probe":{"type":"tcp","version":1,"tcp":{"host":"example.com","port":443}}
	}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created monitorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Probe == nil || created.Probe.TCP == nil || created.Probe.TCP.TimeoutSeconds != 7 {
		t.Fatalf("inherited timeout=%#v", created.Probe)
	}

	patch := `{"probe":{"type":"tcp","version":1,"tcp":{"host":"example.com","port":443,"timeoutSeconds":8}}}`
	req = httptest.NewRequest(stdhttp.MethodPatch, "/api/v1/monitors/"+created.ID, bytes.NewBufferString(patch))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	req.Header.Set("If-Match", "1")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("patch status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestTypedProbeRejectsInterpolatedStepURL(t *testing.T) {
	srv := newTestServer(t)
	body := `{
		"name":"bad-step",
		"url":"https://example.com/health",
		"intervalSeconds":30,
		"timeoutSeconds":5,
		"probeType":"multi_step",
		"probe":{"type":"multi_step","version":1,"steps":[{"id":"s1","url":"https://example.com/step?t={{token}}"}]}
	}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestSecretsAPINeverReturnsPlaintext(t *testing.T) {
	api, _ := newTestMonitorAPI(t)
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i + 1)
	}
	seal, err := localseal.New(key)
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
		Secrets: &SecretsAPI{Service: usecases.NewSecretService(memory.NewSecretRepository(), seal, clock.System{}, idgen.UUID{})},
	})
	plaintext := "super-secret-token-value"
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/secrets", bytes.NewBufferString(`{"name":"api-token","value":"`+plaintext+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), plaintext) || strings.Contains(rec.Body.String(), `"value"`) {
		t.Fatalf("plaintext leaked in create response: %s", rec.Body.String())
	}
	var created secretResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || created.ID == "" {
		t.Fatalf("create decode: %v %#v", err, created)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/secrets", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), plaintext) {
		t.Fatalf("plaintext leaked in list: %s", rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/secrets", nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("foreign list status=%d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), created.ID) {
		t.Fatalf("cross-owner secret visible: %s", rec.Body.String())
	}
}

func TestSummaryIndependentLocationsNoAverage(t *testing.T) {
	clk := stubClock{now: historyClockNow}
	srv, repo, checks := newTestHistoryServer(t, clk)
	created := historyClockNow.Add(-48 * time.Hour)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m-loc", OwnerID: "owner-a", Name: "multi", URL: "https://example.com/health",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: historyClockNow, CreatedAt: created, UpdatedAt: created, Version: 1,
		Locations: []probe.Location{
			{Type: probe.LocationPublic},
			{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	pub, err := check.NewRecordAt(m.ID, "public", historyClockNow.Add(-2*time.Minute), check.Healthy(200, 20*time.Millisecond, historyClockNow), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentRec, err := check.NewRecordAt(m.ID, "agent:agent-a", historyClockNow.Add(-time.Minute), check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyClockNow), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := checks.Put(context.Background(), pub); err != nil {
		t.Fatal(err)
	}
	if err := checks.Put(context.Background(), agentRec); err != nil {
		t.Fatal(err)
	}

	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m-loc/summary?window=1h")
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body summaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Locations) != 2 {
		t.Fatalf("locations=%d body=%s", len(body.Locations), rec.Body.String())
	}
	if body.Status != "unknown" {
		t.Fatalf("status=%s want unknown when locations disagree", body.Status)
	}
	if body.UptimeRatio != nil || body.LatencyMs != nil {
		t.Fatalf("fabricated aggregate uptime=%v latency=%v", body.UptimeRatio, body.LatencyMs)
	}
	byID := map[string]locationSummaryJSON{}
	for _, loc := range body.Locations {
		byID[loc.LocationID] = loc
	}
	if byID["public"].Status != "healthy" || byID["agent:agent-a"].Status != "unhealthy" {
		t.Fatalf("independent statuses public=%s agent=%s", byID["public"].Status, byID["agent:agent-a"].Status)
	}
	spec := loadOpenAPISpec(t)
	spec.assertBody(t, "MonitorSummary", rec.Body.Bytes())
}

func TestSummaryReduceToOneLocationIgnoresRemoved(t *testing.T) {
	clk := stubClock{now: historyClockNow}
	srv, repo, checks := newTestHistoryServer(t, clk)
	created := historyClockNow.Add(-48 * time.Hour)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m-rebind", OwnerID: "owner-a", Name: "multi", URL: "https://example.com/health",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: true,
		NextCheckAt: historyClockNow, CreatedAt: created, UpdatedAt: created, Version: 1,
		Locations: []probe.Location{
			{Type: probe.LocationPublic},
			{Type: probe.LocationAgent, AgentID: "agent-a", Alias: "private-health"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	pub, err := check.NewRecordAt(m.ID, "public", historyClockNow.Add(-2*time.Minute), check.Healthy(200, 20*time.Millisecond, historyClockNow), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	agentRec, err := check.NewRecordAt(m.ID, "agent:agent-a", historyClockNow.Add(-time.Minute), check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyClockNow), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := checks.Put(context.Background(), pub); err != nil {
		t.Fatal(err)
	}
	if err := checks.Put(context.Background(), agentRec); err != nil {
		t.Fatal(err)
	}
	reduced, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: m.ID, OwnerID: m.OwnerID, Name: m.Name, URL: m.URL,
		Interval: m.Interval, Timeout: m.Timeout, Enabled: true,
		NextCheckAt: m.NextCheckAt, CreatedAt: m.CreatedAt, UpdatedAt: historyClockNow, Version: m.Version,
		Locations: []probe.Location{{Type: probe.LocationPublic}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Update(context.Background(), reduced); err != nil {
		t.Fatal(err)
	}

	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m-rebind/summary?window=1h")
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body summaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "healthy" {
		t.Fatalf("status=%s want remaining public location", body.Status)
	}
	if body.LatestCheck == nil || body.LatestCheck.LocationID != "public" {
		t.Fatalf("latest=%+v", body.LatestCheck)
	}

	hist := getAs(t, srv, "owner-a", "/api/v1/monitors/m-rebind/checks")
	if hist.Code != stdhttp.StatusOK {
		t.Fatalf("history status=%d body=%s", hist.Code, hist.Body.String())
	}
	if !strings.Contains(hist.Body.String(), "agent:agent-a") {
		t.Fatalf("removed location history missing: %s", hist.Body.String())
	}
}
