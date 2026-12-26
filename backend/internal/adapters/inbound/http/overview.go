package http

import (
	stdhttp "net/http"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

type overviewScopeResponse struct {
	Monitors              int    `json:"monitors"`
	Complete              bool   `json:"complete"` // !hasMore (this page has no next cursor)
	HasMore               bool   `json:"hasMore"`
	WholeFleet            bool   `json:"wholeFleet"` // true only when input cursor was empty and !hasMore
	NextCursor            string `json:"nextCursor"`
	PageLimit             int    `json:"pageLimit"`
	PerMonitorSampleLimit int    `json:"perMonitorSampleLimit"`
	RecentLimit           int    `json:"recentLimit"`
	DeadlineMs            int64  `json:"deadlineMs"`
}

type overviewCountsResponse struct {
	Total     int `json:"total"`
	Healthy   int `json:"healthy"`
	Unhealthy int `json:"unhealthy"`
	Unknown   int `json:"unknown"`
	Pending   int `json:"pending"`
	Paused    int `json:"paused"`
}

type overviewFleetResponse struct {
	Samples          sampleCountsResponse `json:"samples"`
	UptimeRatio      *float64             `json:"uptimeRatio"`
	Complete         bool                 `json:"complete"`
	TruncatedRows    int                  `json:"truncatedMonitors"`
	RetentionLimited bool                 `json:"retentionLimited"`
}

type openIncidentRefResponse struct {
	ID         string `json:"id"`
	OpenedAt   string `json:"openedAt"`
	LocationID string `json:"locationId"`
}

type overviewRowResponse struct {
	Monitor           monitorResponse          `json:"monitor"`
	Status            string                   `json:"status"`
	StatusResolution  string                   `json:"statusResolution"`
	LatestCheck       *checkResponse           `json:"latestCheck"`
	Coverage          coverageResponse         `json:"coverage"`
	Samples           sampleCountsResponse     `json:"samples"`
	UptimeRatio       *float64                 `json:"uptimeRatio"`
	LatencyMs         *latencyResponse         `json:"latencyMs"`
	Truncated         bool                     `json:"truncated"`
	RecentChecks      []checkResponse          `json:"recentChecks"`
	OpenIncident      *openIncidentRefResponse `json:"openIncident"`
	OpenIncidentKnown bool                     `json:"openIncidentKnown"`
}

type overviewResponse struct {
	Window                summaryWindowResponse  `json:"window"`
	CalculatedAt          string                 `json:"calculatedAt"`
	RetentionDays         int                    `json:"retentionDays"`
	Scope                 overviewScopeResponse  `json:"scope"`
	Counts                overviewCountsResponse `json:"counts"`
	OpenIncidents         int                    `json:"openIncidents"`
	OpenIncidentsUnknown  int                    `json:"openIncidentsUnknown"`
	OpenIncidentsComplete bool                   `json:"openIncidentsComplete"`
	Fleet                 overviewFleetResponse  `json:"fleet"`
	Monitors              []overviewRowResponse  `json:"monitors"`
}

func (s *Server) handleOverview(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	q := r.URL.Query()
	windowName, window, ok := parseWindow(w, q.Get("window"))
	if !ok {
		return
	}
	limit, ok := parseLimit(w, q.Get("limit"))
	if !ok {
		return
	}
	got, err := s.monitors.Overview.Execute(r.Context(), usecases.OverviewInput{
		OwnerID: owner, Window: window, Limit: limit, Cursor: q.Get("cursor"),
	})
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, toOverviewResponse(got, windowName))
}

func toOverviewResponse(o usecases.Overview, windowName string) overviewResponse {
	resp := overviewResponse{
		Window: summaryWindowResponse{
			Duration: windowName,
			From:     o.RequestedWindow.From.UTC().Format(time.RFC3339Nano),
			To:       o.RequestedWindow.To.UTC().Format(time.RFC3339Nano),
		},
		CalculatedAt:  o.CalculatedAt.UTC().Format(time.RFC3339Nano),
		RetentionDays: int(o.Retention / (24 * time.Hour)),
		Scope: overviewScopeResponse{
			Monitors:              len(o.Rows),
			Complete:              !o.HasMore,
			HasMore:               o.HasMore,
			WholeFleet:            o.WholeFleet,
			NextCursor:            o.NextCursor,
			PageLimit:             o.Limits.MaxMonitors,
			PerMonitorSampleLimit: o.Limits.PerMonitor.SummaryMaxSamples,
			RecentLimit:           o.Limits.RecentChecks,
			DeadlineMs:            o.Limits.Deadline.Milliseconds(),
		},
		Counts: overviewCountsResponse{
			Total:     len(o.Rows),
			Healthy:   o.Counts[check.StatusHealthy],
			Unhealthy: o.Counts[check.StatusUnhealthy],
			Unknown:   o.Counts[check.StatusUnknown],
			Pending:   o.Counts[check.StatusPending],
			Paused:    o.Counts[check.StatusPaused],
		},
		OpenIncidents:         o.OpenIncidents,
		OpenIncidentsUnknown:  o.OpenIncidentsUnknown,
		OpenIncidentsComplete: o.OpenIncidentsComplete,
		Fleet: overviewFleetResponse{
			Samples: sampleCountsResponse{
				Eligible: o.Fleet.Eligible, Healthy: o.Fleet.Healthy,
				Unhealthy: o.Fleet.Unhealthy, Excluded: o.Fleet.Excluded,
			},
			UptimeRatio:      o.Fleet.UptimeRatio,
			Complete:         o.Fleet.Complete,
			TruncatedRows:    o.Fleet.TruncatedRows,
			RetentionLimited: o.Fleet.RetentionLimit,
		},
		Monitors: make([]overviewRowResponse, 0, len(o.Rows)),
	}
	for _, row := range o.Rows {
		sum := toSummaryResponse(row.Summary, windowName)
		rr := overviewRowResponse{
			Monitor:          toMonitorResponse(row.Monitor),
			Status:           sum.Status,
			StatusResolution: sum.StatusResolution,
			LatestCheck:      sum.LatestCheck,
			Coverage:         sum.Coverage,
			Samples:          sum.Samples,
			UptimeRatio:      sum.UptimeRatio,
			LatencyMs:        sum.LatencyMs,
			Truncated:        sum.Truncated,
			RecentChecks:     make([]checkResponse, 0, len(row.Recent)),
		}
		for _, rec := range row.Recent {
			rr.RecentChecks = append(rr.RecentChecks, toCheckResponse(rec))
		}
		rr.OpenIncidentKnown = row.IncidentKnown
		if row.OpenIncident != nil {
			rr.OpenIncident = &openIncidentRefResponse{
				ID:         row.OpenIncident.ID,
				OpenedAt:   row.OpenIncident.OpenedAt.UTC().Format(time.RFC3339Nano),
				LocationID: incidentLocationID(row.OpenIncident.LocationID),
			}
		}
		resp.Monitors = append(resp.Monitors, rr)
	}
	return resp
}
