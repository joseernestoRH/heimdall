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
