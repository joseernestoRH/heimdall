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
	Min int64   `json:"min"`
	Avg float64 `json:"avg"`
	P50 int64   `json:"p50"`
	P95 int64   `json:"p95"`
	Max int64   `json:"max"`
}

type summaryResponse struct {
	MonitorID     string                `json:"monitorId"`
	Status        string                `json:"status"`
	LatestCheck   *checkResponse        `json:"latestCheck"`
	Window        summaryWindowResponse `json:"window"`
	Samples       sampleCountsResponse  `json:"samples"`
	UptimeRatio   *float64              `json:"uptimeRatio"`
	LatencyMs     *latencyResponse      `json:"latencyMs"`
	Truncated     bool                  `json:"truncated"`
	CalculatedAt  string                `json:"calculatedAt"`
	RetentionDays int                   `json:"retentionDays"`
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
	in := usecases.ListMonitorChecksInput{OwnerID: owner, MonitorID: id, Cursor: query.Get("cursor")}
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
	resp := summaryResponse{
		MonitorID: m.MonitorID,
		Status:    string(m.Status),
		Window: summaryWindowResponse{
			Duration: windowName,
			From:     m.Summary.Window.From.UTC().Format(time.RFC3339Nano),
			To:       m.Summary.Window.To.UTC().Format(time.RFC3339Nano),
		},
		Samples: sampleCountsResponse{
			Eligible:  m.Summary.Eligible,
			Healthy:   m.Summary.Healthy,
			Unhealthy: m.Summary.Unhealthy,
			Excluded:  m.Summary.Excluded,
		},
		UptimeRatio:   m.Summary.UptimeRatio,
		Truncated:     m.Truncated,
		CalculatedAt:  m.CalculatedAt.UTC().Format(time.RFC3339Nano),
		RetentionDays: int(m.Retention / (24 * time.Hour)),
	}
	if m.LatestCheck != nil {
		c := toCheckResponse(*m.LatestCheck)
		resp.LatestCheck = &c
	}
	if l := m.Summary.Latency; l != nil {
		resp.LatencyMs = &latencyResponse{Min: l.MinMs, Avg: l.AvgMs, P50: l.P50Ms, P95: l.P95Ms, Max: l.MaxMs}
	}
	return resp
}
