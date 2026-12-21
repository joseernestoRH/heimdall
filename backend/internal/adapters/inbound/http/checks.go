package http

import (
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

var summaryWindows = map[string]time.Duration{
	"1h":  time.Hour,
	"24h": 24 * time.Hour,
	"7d":  7 * 24 * time.Hour,
}

type checkResponse struct {
	ID            string  `json:"id"`
	MonitorID     string  `json:"monitorId"`
	LocationID    string  `json:"locationId,omitempty"`
	ScheduledAt   string  `json:"scheduledAt"`
	CheckedAt     string  `json:"checkedAt"`
	Outcome       string  `json:"outcome"`
	StatusCode    *int    `json:"statusCode"`
	DurationMs    int64   `json:"durationMs"`
	FailureReason *string `json:"failureReason"`
}

type checkListResponse struct {
	Items      []checkResponse `json:"items"`
	NextCursor string          `json:"nextCursor"`
}

type summaryWindowResponse struct {
	Duration string `json:"duration"`
	From     string `json:"from"`
	To       string `json:"to"`
}

type sampleCountsResponse struct {
	Eligible  int `json:"eligible"`
	Healthy   int `json:"healthy"`
	Unhealthy int `json:"unhealthy"`
	Excluded  int `json:"excluded"`
}

type latencyResponse struct {
	Min float64 `json:"min"`
	Avg float64 `json:"avg"`
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

type coverageResponse struct {
	From             string  `json:"from"`
	To               string  `json:"to"`
	Complete         bool    `json:"complete"`
	RetentionLimited bool    `json:"retentionLimited"`
	TruncatedReason  *string `json:"truncatedReason"`
	PagesRead        int     `json:"pagesRead"`
	RecordsRead      int     `json:"recordsRead"`
}

type summaryResponse struct {
	MonitorID        string                `json:"monitorId"`
	Status           string                `json:"status"`
	StatusResolution string                `json:"statusResolution"`
	LatestCheck      *checkResponse        `json:"latestCheck"`
	Window           summaryWindowResponse `json:"window"`
	Coverage         coverageResponse      `json:"coverage"`
	Samples          sampleCountsResponse  `json:"samples"`
	UptimeRatio      *float64              `json:"uptimeRatio"`
	LatencyMs        *latencyResponse      `json:"latencyMs"`
	Truncated        bool                  `json:"truncated"`
	CalculatedAt     string                `json:"calculatedAt"`
	RetentionDays    int                   `json:"retentionDays"`
	Locations        []locationSummaryJSON `json:"locations,omitempty"`
}

type locationSummaryJSON struct {
	LocationID       string               `json:"locationId"`
	Status           string               `json:"status"`
	StatusResolution string               `json:"statusResolution"`
	LatestCheck      *checkResponse       `json:"latestCheck"`
	Coverage         coverageResponse     `json:"coverage"`
	Samples          sampleCountsResponse `json:"samples"`
	UptimeRatio      *float64             `json:"uptimeRatio"`
	LatencyMs        *latencyResponse     `json:"latencyMs"`
}

func (s *Server) handleMonitorChecks(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	id := r.PathValue("monitorId")
	if strings.TrimSpace(id) == "" {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "monitor not found", nil)
		return
	}

	query := r.URL.Query()
	in := usecases.ListMonitorChecksInput{OwnerID: owner, MonitorID: id, Cursor: query.Get("cursor"), LocationID: strings.TrimSpace(query.Get("locationId"))}
	if raw := strings.TrimSpace(query.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid limit", []fieldDetail{{
				Field: "limit", Message: "must be a non-negative integer",
			}})
			return
		}
		in.Limit = n
	}
	for _, p := range []struct {
		name string
		dst  **time.Time
	}{{"from", &in.From}, {"to", &in.To}} {
		raw := strings.TrimSpace(query.Get(p.name))
		if raw == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid time range", []fieldDetail{{
				Field: p.name, Message: "must be an RFC 3339 timestamp",
			}})
			return
		}
		t = t.UTC()
		*p.dst = &t
	}

	page, err := s.monitors.Checks.Execute(r.Context(), in)
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	items := make([]checkResponse, 0, len(page.Items))
	for _, rec := range page.Items {
		items = append(items, toCheckResponse(rec))
	}
	writeJSONStatus(w, stdhttp.StatusOK, checkListResponse{Items: items, NextCursor: page.NextCursor})
}

func (s *Server) handleMonitorSummary(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	id := r.PathValue("monitorId")
	if strings.TrimSpace(id) == "" {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "monitor not found", nil)
		return
	}

	windowName := strings.TrimSpace(r.URL.Query().Get("window"))
	if windowName == "" {
		windowName = "24h"
	}
	window, ok := summaryWindows[windowName]
	if !ok {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid summary window", []fieldDetail{{
			Field: "window", Message: "must be one of 1h, 24h, 7d",
		}})
		return
	}

	got, err := s.monitors.Summary.Execute(r.Context(), usecases.GetMonitorSummaryInput{
		OwnerID:   owner,
		MonitorID: id,
		Window:    window,
	})
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, toSummaryResponse(got, windowName))
}

func toCheckResponse(rec check.Record) checkResponse {
	resp := checkResponse{
		ID:          rec.ID,
		MonitorID:   rec.MonitorID,
		LocationID:  rec.LocationID,
		ScheduledAt: rec.ScheduledAt.UTC().Format(time.RFC3339Nano),
		CheckedAt:   rec.CheckedAt.UTC().Format(time.RFC3339Nano),
		Outcome:     string(rec.Outcome),
		StatusCode:  rec.StatusCode,
		DurationMs:  rec.Duration.Milliseconds(),
	}
	if rec.FailureReason != "" {
		reason := string(rec.FailureReason)
		resp.FailureReason = &reason
	}
	return resp
}

func toSummaryResponse(m usecases.MonitorSummary, windowName string) summaryResponse {
	c := m.Coverage
	resp := summaryResponse{
		MonitorID:        m.MonitorID,
		Status:           string(m.Status),
		StatusResolution: string(m.StatusResolution),
		Window: summaryWindowResponse{
			Duration: windowName,
			From:     m.RequestedWindow.From.UTC().Format(time.RFC3339Nano),
			To:       m.RequestedWindow.To.UTC().Format(time.RFC3339Nano),
		},
		Coverage: coverageResponse{
			From:             c.From.UTC().Format(time.RFC3339Nano),
			To:               c.To.UTC().Format(time.RFC3339Nano),
			Complete:         c.Complete,
			RetentionLimited: c.RetentionLimited,
			PagesRead:        c.PagesRead,
			RecordsRead:      c.RecordsRead,
		},
		Samples: sampleCountsResponse{
			Eligible:  m.Summary.Eligible,
			Healthy:   m.Summary.Healthy,
			Unhealthy: m.Summary.Unhealthy,
			Excluded:  m.Summary.Excluded,
		},
		UptimeRatio:   m.Summary.UptimeRatio,
		Truncated:     m.Truncated(),
		CalculatedAt:  m.CalculatedAt.UTC().Format(time.RFC3339Nano),
		RetentionDays: int(m.Retention / (24 * time.Hour)),
	}
	if c.TruncatedReason != "" {
		reason := string(c.TruncatedReason)
		resp.Coverage.TruncatedReason = &reason
	}
	if m.LatestCheck != nil {
		c := toCheckResponse(*m.LatestCheck)
		resp.LatestCheck = &c
	}
	if l := m.Summary.Latency; l != nil {
		resp.LatencyMs = &latencyResponse{
			Min: durationMs(l.Min), Avg: durationMs(l.Avg), P50: durationMs(l.P50),
			P95: durationMs(l.P95), P99: durationMs(l.P99), Max: durationMs(l.Max),
		}
	}
	for _, loc := range m.Locations {
		item := locationSummaryJSON{
			LocationID: loc.LocationID, Status: string(loc.Status), StatusResolution: string(loc.StatusResolution),
			Coverage: coverageResponse{
				From: loc.Coverage.From.UTC().Format(time.RFC3339Nano), To: loc.Coverage.To.UTC().Format(time.RFC3339Nano),
				Complete: loc.Coverage.Complete, RetentionLimited: loc.Coverage.RetentionLimited,
				PagesRead: loc.Coverage.PagesRead, RecordsRead: loc.Coverage.RecordsRead,
			},
			Samples: sampleCountsResponse{
				Eligible: loc.Summary.Eligible, Healthy: loc.Summary.Healthy,
				Unhealthy: loc.Summary.Unhealthy, Excluded: loc.Summary.Excluded,
			},
			UptimeRatio: loc.Summary.UptimeRatio,
		}
		if loc.Coverage.TruncatedReason != "" {
			reason := string(loc.Coverage.TruncatedReason)
			item.Coverage.TruncatedReason = &reason
		}
		if loc.LatestCheck != nil {
			c := toCheckResponse(*loc.LatestCheck)
			item.LatestCheck = &c
		}
		if l := loc.Summary.Latency; l != nil {
			item.LatencyMs = &latencyResponse{
				Min: durationMs(l.Min), Avg: durationMs(l.Avg), P50: durationMs(l.P50),
				P95: durationMs(l.P95), P99: durationMs(l.P99), Max: durationMs(l.Max),
			}
		}
		resp.Locations = append(resp.Locations, item)
	}
	return resp
}

// durationMs converts at the response boundary, keeping sub-millisecond precision.
func durationMs(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}
