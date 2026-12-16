package http

import (
	"context"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

type stubClock struct{ now time.Time }

func (c stubClock) Now() time.Time { return c.now }

var historyClockNow = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

func seedHistoryMonitor(t *testing.T, repo *memory.MonitorRepository, id, owner string, enabled bool) {
	t.Helper()
	created := historyClockNow.Add(-48 * time.Hour)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: owner, Name: id, URL: "https://example.com/health",
		Interval: 30 * time.Second, Timeout: 2 * time.Second, Enabled: enabled,
		NextCheckAt: historyClockNow, CreatedAt: created, UpdatedAt: created, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
}

func seedHistoryCheck(t *testing.T, checks *memory.CheckRepository, monitorID string, ago time.Duration, res check.Result) {
	t.Helper()
	r, err := check.NewRecord(monitorID, historyClockNow.Add(-ago), res, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := checks.Put(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func getAs(t *testing.T, srv *Server, owner, target string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(stdhttp.MethodGet, target, nil)
	if owner != "" {
		req.Header.Set(ownerHeader, owner)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}

func TestMonitorSummary_NoChecksPendingWithNullRates(t *testing.T) {
	srv, repo, _ := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)

	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary")
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["status"] != "pending" {
		t.Fatalf("status=%v", body["status"])
	}
	for _, key := range []string{"uptimeRatio", "latencyMs", "latestCheck"} {
		v, present := body[key]
		if !present || v != nil {
			t.Fatalf("%s=%v present=%v want explicit null", key, v, present)
		}
	}
	window := body["window"].(map[string]any)
	if window["duration"] != "24h" || window["to"] != "2026-12-14T12:00:00Z" || window["from"] != "2026-12-13T12:00:00Z" {
		t.Fatalf("window=%v", window)
	}
	if body["retentionDays"] != float64(7) || body["calculatedAt"] != "2026-12-14T12:00:00Z" {
		t.Fatalf("retentionDays=%v calculatedAt=%v", body["retentionDays"], body["calculatedAt"])
	}
	if body["statusResolution"] != "no_eligible_checks" {
		t.Fatalf("statusResolution=%v", body["statusResolution"])
	}
	coverage := body["coverage"].(map[string]any)
	if coverage["complete"] != true || coverage["truncatedReason"] != nil || coverage["from"] != "2026-12-13T12:00:00Z" {
		t.Fatalf("coverage=%v", coverage)
	}
}

// stallingChecks blocks every read until the context deadline.
type stallingChecks struct{}

func (stallingChecks) Put(context.Context, check.Record) error { return nil }
func (stallingChecks) ListByMonitor(context.Context, string, int) ([]check.Record, error) {
	return nil, nil
}
func (stallingChecks) ListPage(ctx context.Context, _ string, _ ports.CheckQuery) (ports.CheckPage, error) {
	<-ctx.Done()
	return ports.CheckPage{}, ctx.Err()
}

func TestMonitorSummary_IncompleteSearchIsUnknownAndTruncated(t *testing.T) {
	srv, repo := newTestSummaryServer(t, stubClock{now: historyClockNow}, stallingChecks{}, 7*24*time.Hour,
		usecases.HistoryLimits{StatusTimeout: 10 * time.Millisecond, SummaryTimeout: 10 * time.Millisecond})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)

	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary")
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body summaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "unknown" || body.StatusResolution != "incomplete" {
		t.Fatalf("status=%q resolution=%q want unknown/incomplete (never pending)", body.Status, body.StatusResolution)
	}
	if !body.Truncated || body.Coverage.Complete || body.Coverage.TruncatedReason == nil || *body.Coverage.TruncatedReason != "deadline" {
		t.Fatalf("truncated=%v coverage=%+v", body.Truncated, body.Coverage)
	}
	if body.UptimeRatio != nil || body.LatencyMs != nil {
		t.Fatal("partial empty coverage must not report rates")
	}
}

func TestMonitorSummary_RetentionLimitedCoverageAndPrecision(t *testing.T) {
	clk := stubClock{now: historyClockNow}
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
	srv, repo := newTestSummaryServer(t, clk, checks, 24*time.Hour, usecases.HistoryLimits{})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)
	seedHistoryCheck(t, checks, "m1", time.Hour, check.Healthy(200, 1500*time.Microsecond, historyClockNow))

	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary?window=7d")
	var body summaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	c := body.Coverage
	if !c.RetentionLimited || c.Complete || body.Truncated || c.From != "2026-12-13T12:00:00Z" || body.Window.From != "2026-12-07T12:00:00Z" {
		t.Fatalf("window=%+v coverage=%+v", body.Window, c)
	}
	if body.LatencyMs == nil || body.LatencyMs.P99 != 1.5 || body.LatencyMs.Min != 1.5 {
		t.Fatalf("latency=%+v want sub-millisecond precision", body.LatencyMs)
	}
}

func TestMonitorChecks_CursorBoundToMonitorAndRange(t *testing.T) {
	srv, repo, checks := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)
	seedHistoryMonitor(t, repo, "m2", "owner-a", true)
	for i := 1; i <= 3; i++ {
		seedHistoryCheck(t, checks, "m1", time.Duration(i)*time.Minute, check.Healthy(200, time.Millisecond, historyClockNow))
		seedHistoryCheck(t, checks, "m2", time.Duration(i)*time.Minute, check.Healthy(200, time.Millisecond, historyClockNow))
	}
	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/checks?limit=1")
	var first checkListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &first); err != nil || first.NextCursor == "" {
		t.Fatalf("first page err=%v body=%s", err, rec.Body.String())
	}
	cursor := url.QueryEscape(first.NextCursor)

	for name, target := range map[string]string{
		"other monitor":    "/api/v1/monitors/m2/checks?cursor=" + cursor,
		"different from":   "/api/v1/monitors/m1/checks?from=2026-12-14T11:00:00Z&cursor=" + cursor,
		"different to":     "/api/v1/monitors/m1/checks?to=2026-12-14T11:59:30Z&cursor=" + cursor,
		"tampered version": "/api/v1/monitors/m1/checks?cursor=" + url.QueryEscape(first.NextCursor[:len(first.NextCursor)-2]),
	} {
		t.Run(name, func(t *testing.T) {
			if rec := getAs(t, srv, "owner-a", target); rec.Code != stdhttp.StatusBadRequest {
				t.Fatalf("status=%d want 400 body=%s", rec.Code, rec.Body.String())
			}
		})
	}
	t.Run("other owner still 404", func(t *testing.T) {
		if rec := getAs(t, srv, "owner-b", "/api/v1/monitors/m1/checks?cursor="+cursor); rec.Code != stdhttp.StatusNotFound {
			t.Fatalf("status=%d want 404", rec.Code)
		}
	})
}

func TestMonitorSummary_WithChecks(t *testing.T) {
	srv, repo, checks := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)
	seedHistoryCheck(t, checks, "m1", 30*time.Minute, check.Healthy(200, 120*time.Millisecond, historyClockNow))
	seedHistoryCheck(t, checks, "m1", 20*time.Minute, check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyClockNow))
	seedHistoryCheck(t, checks, "m1", 10*time.Minute, check.Unhealthy(check.ReasonCanceled, nil, 0, historyClockNow))

	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary?window=1h")
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body summaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "unhealthy" || body.LatestCheck == nil || body.LatestCheck.FailureReason == nil || *body.LatestCheck.FailureReason != "timeout" {
		t.Fatalf("status=%q latest=%+v", body.Status, body.LatestCheck)
	}
	if body.Samples != (sampleCountsResponse{Eligible: 2, Healthy: 1, Unhealthy: 1, Excluded: 1}) {
		t.Fatalf("samples=%+v", body.Samples)
	}
	if body.UptimeRatio == nil || *body.UptimeRatio != 0.5 {
		t.Fatalf("uptime=%v", body.UptimeRatio)
	}
	if body.LatencyMs == nil || body.LatencyMs.P95 != 120 {
		t.Fatalf("latency=%+v", body.LatencyMs)
	}
}

func TestMonitorSummary_MissingObservationKeepsPublicSemantics(t *testing.T) {
	srv, repo, checks := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)
	seedHistoryCheck(t, checks, "m1", 30*time.Minute, check.Healthy(200, 80*time.Millisecond, historyClockNow))
	seedHistoryCheck(t, checks, "m1", 5*time.Minute, check.Result{
		Outcome: check.OutcomeUnknown, FailureReason: check.ReasonDestinationDenied, CheckedAt: historyClockNow,
	})

	summaryRec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary?window=1h")
	if summaryRec.Code != stdhttp.StatusOK {
		t.Fatalf("summary status=%d body=%s", summaryRec.Code, summaryRec.Body.String())
	}
	var summary summaryResponse
	if err := json.Unmarshal(summaryRec.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.Status != "unknown" || summary.StatusResolution != "resolved" {
		t.Fatalf("status=%q resolution=%q", summary.Status, summary.StatusResolution)
	}
	if summary.LatestCheck == nil || summary.LatestCheck.Outcome != "unknown" || summary.LatestCheck.FailureReason == nil || *summary.LatestCheck.FailureReason != "destination_denied" {
		t.Fatalf("latest=%+v", summary.LatestCheck)
	}
	if summary.Samples != (sampleCountsResponse{Eligible: 1, Healthy: 1, Unhealthy: 0, Excluded: 1}) {
		t.Fatalf("samples=%+v", summary.Samples)
	}
	if summary.UptimeRatio == nil || *summary.UptimeRatio != 1 {
		t.Fatalf("uptime=%v", summary.UptimeRatio)
	}
	if summary.LatencyMs == nil || summary.LatencyMs.P95 != 80 {
		t.Fatalf("latency=%+v", summary.LatencyMs)
	}

	checksRec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/checks?limit=2")
	if checksRec.Code != stdhttp.StatusOK {
		t.Fatalf("checks status=%d body=%s", checksRec.Code, checksRec.Body.String())
	}
	var history checkListResponse
	if err := json.Unmarshal(checksRec.Body.Bytes(), &history); err != nil {
		t.Fatal(err)
	}
	if len(history.Items) != 2 || history.Items[0].Outcome != "unknown" || history.Items[0].FailureReason == nil || *history.Items[0].FailureReason != "destination_denied" {
		t.Fatalf("history=%+v", history.Items)
	}
}

func TestMonitorSummary_PausedWinsOverMissingObservation(t *testing.T) {
	srv, repo, checks := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m1", "owner-a", false)
	seedHistoryCheck(t, checks, "m1", time.Minute, check.Result{
		Outcome: check.OutcomeUnknown, FailureReason: check.ReasonAgentOffline, CheckedAt: historyClockNow,
	})
	rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary")
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body summaryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Status != "paused" {
		t.Fatalf("status=%q want paused", body.Status)
	}
}

func TestMonitorChecks_PaginatesWithCursor(t *testing.T) {
	srv, repo, checks := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)
	for i := 1; i <= 5; i++ {
		seedHistoryCheck(t, checks, "m1", time.Duration(i)*time.Minute, check.Healthy(200, time.Millisecond, historyClockNow))
	}

	var seen []string
	cursor := ""
	for page := 0; page < 5; page++ {
		target := "/api/v1/monitors/m1/checks?limit=2"
		if cursor != "" {
			target += "&cursor=" + url.QueryEscape(cursor)
		}
		rec := getAs(t, srv, "owner-a", target)
		if rec.Code != stdhttp.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		var body checkListResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		for _, c := range body.Items {
			seen = append(seen, c.ScheduledAt)
		}
		if body.NextCursor == "" {
			break
		}
		cursor = body.NextCursor
	}
	want := []string{
		"2026-12-14T11:59:00Z", "2026-12-14T11:58:00Z", "2026-12-14T11:57:00Z",
		"2026-12-14T11:56:00Z", "2026-12-14T11:55:00Z",
	}
	if len(seen) != len(want) {
		t.Fatalf("seen=%v", seen)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("seen[%d]=%s want %s", i, seen[i], want[i])
		}
	}
}

func TestHistoryEndpoints_OwnerIsolationAndValidation(t *testing.T) {
	srv, repo, checks := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m-b", "owner-b", true)
	seedHistoryCheck(t, checks, "m-b", time.Minute, check.Healthy(200, time.Millisecond, historyClockNow))

	tests := []struct {
		name   string
		owner  string
		target string
		want   int
	}{
		{"checks other owner 404", "owner-a", "/api/v1/monitors/m-b/checks", stdhttp.StatusNotFound},
		{"summary other owner 404", "owner-a", "/api/v1/monitors/m-b/summary", stdhttp.StatusNotFound},
		{"checks unknown 404", "owner-a", "/api/v1/monitors/nope/checks", stdhttp.StatusNotFound},
		{"checks missing owner 401", "", "/api/v1/monitors/m-b/checks", stdhttp.StatusUnauthorized},
		{"summary missing owner 401", "", "/api/v1/monitors/m-b/summary", stdhttp.StatusUnauthorized},
		{"owner b allowed", "owner-b", "/api/v1/monitors/m-b/checks", stdhttp.StatusOK},
		{"bad limit", "owner-b", "/api/v1/monitors/m-b/checks?limit=-1", stdhttp.StatusBadRequest},
		{"bad from", "owner-b", "/api/v1/monitors/m-b/checks?from=yesterday", stdhttp.StatusBadRequest},
		{"from after to", "owner-b", "/api/v1/monitors/m-b/checks?from=2026-12-14T12:00:00Z&to=2026-12-14T11:00:00Z", stdhttp.StatusBadRequest},
		{"bad cursor", "owner-b", "/api/v1/monitors/m-b/checks?cursor=%25%25bad", stdhttp.StatusBadRequest},
		{"bad window", "owner-b", "/api/v1/monitors/m-b/summary?window=2h", stdhttp.StatusBadRequest},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := getAs(t, srv, tc.owner, tc.target)
			if rec.Code != tc.want {
				t.Fatalf("status=%d want %d body=%s", rec.Code, tc.want, rec.Body.String())
			}
		})
	}

	t.Run("method not allowed", func(t *testing.T) {
		req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors/m-b/checks", nil)
		req.Header.Set(ownerHeader, "owner-b")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusMethodNotAllowed {
			t.Fatalf("status=%d", rec.Code)
		}
	})
}
