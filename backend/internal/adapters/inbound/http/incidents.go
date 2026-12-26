package http

import (
	"errors"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

type incidentResponse struct {
	ID          string  `json:"id"`
	MonitorID   string  `json:"monitorId"`
	MonitorName *string `json:"monitorName"`
	LocationID  string  `json:"locationId"`
	State       string  `json:"state"`
	OpenedAt    string  `json:"openedAt"`
	ResolvedAt  *string `json:"resolvedAt"`
	// DurationSeconds is resolvedAt-openedAt for resolved incidents; null
	// while open (clients compute the running duration against their clock).
	DurationSeconds *float64 `json:"durationSeconds"`
}

type incidentListResponse struct {
	Items      []incidentResponse `json:"items"`
	NextCursor string             `json:"nextCursor"`
}

type deliveryResponse struct {
	Type          string  `json:"type"`
	State         string  `json:"state"`
	Attempts      int     `json:"attempts"`
	LastError     *string `json:"lastError"`
	NextAttemptAt *string `json:"nextAttemptAt"`
	CreatedAt     string  `json:"createdAt"`
	UpdatedAt     string  `json:"updatedAt"`
}

type incidentDetailResponse struct {
	incidentResponse
	Deliveries []deliveryResponse `json:"deliveries"`
}

type monitorIncidentsResponse struct {
	MonitorID  string                `json:"monitorId"`
	Window     summaryWindowResponse `json:"window"`
	Items      []incidentResponse    `json:"items"`
	Complete   bool                  `json:"complete"`
	NextCursor string                `json:"nextCursor"`
}

func (s *Server) handleIncidentsCollection(w stdhttp.ResponseWriter, r *stdhttp.Request) {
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
	in := usecases.ListIncidentsInput{
		OwnerID: owner,
		Status:  ports.IncidentStatusFilter(strings.TrimSpace(q.Get("status"))),
		Cursor:  q.Get("cursor"),
	}
	limit, ok := parseLimit(w, q.Get("limit"))
	if !ok {
		return
	}
	in.Limit = limit
	page, err := s.monitors.Incidents.Execute(r.Context(), in)
	if err != nil {
		writeIncidentError(w, err)
		return
	}
	items := make([]incidentResponse, 0, len(page.Items))
	for _, v := range page.Items {
		items = append(items, toIncidentResponse(v.Incident, v.MonitorName))
	}
	writeJSONStatus(w, stdhttp.StatusOK, incidentListResponse{Items: items, NextCursor: page.NextCursor})
}

func (s *Server) handleIncidentItem(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	got, err := s.monitors.Incident.Execute(r.Context(), owner, r.PathValue("incidentId"))
	if err != nil {
		writeIncidentError(w, err)
		return
	}
	resp := incidentDetailResponse{
		incidentResponse: toIncidentResponse(got.Incident, got.MonitorName),
		Deliveries:       make([]deliveryResponse, 0, len(got.Deliveries)),
	}
	for _, d := range got.Deliveries {
		dr := deliveryResponse{
			Type:      string(d.Type),
			State:     string(d.State),
			Attempts:  d.Attempts,
			CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339Nano),
			UpdatedAt: d.UpdatedAt.UTC().Format(time.RFC3339Nano),
		}
		if d.LastError != "" {
			le := d.LastError
			dr.LastError = &le
		}
		if d.NextAttempt != nil {
			na := d.NextAttempt.UTC().Format(time.RFC3339Nano)
			dr.NextAttemptAt = &na
		}
		resp.Deliveries = append(resp.Deliveries, dr)
	}
	writeJSONStatus(w, stdhttp.StatusOK, resp)
}

func (s *Server) handleMonitorIncidents(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	windowName, window, ok := parseWindow(w, r.URL.Query().Get("window"))
	if !ok {
		return
	}
	limit, ok := parseLimit(w, r.URL.Query().Get("limit"))
	if !ok {
		return
	}
	got, err := s.monitors.MonitorIncidents.Execute(r.Context(), usecases.ListMonitorIncidentsInput{
		OwnerID: owner, MonitorID: r.PathValue("monitorId"), Window: window, Limit: limit,
	})
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	items := make([]incidentResponse, 0, len(got.Items))
	for _, inc := range got.Items {
		items = append(items, toIncidentResponse(inc, got.MonitorName))
	}
	writeJSONStatus(w, stdhttp.StatusOK, monitorIncidentsResponse{
		MonitorID: r.PathValue("monitorId"),
		Window: summaryWindowResponse{
			Duration: windowName,
			From:     got.From.UTC().Format(time.RFC3339Nano),
			To:       got.To.UTC().Format(time.RFC3339Nano),
		},
		Items:      items,
		Complete:   got.Complete,
		NextCursor: got.NextCursor,
	})
}

func toIncidentResponse(inc incident.Incident, monitorName string) incidentResponse {
	resp := incidentResponse{
		ID:         inc.ID,
		MonitorID:  inc.MonitorID,
		LocationID: incidentLocationID(inc.LocationID),
		State:      string(inc.State),
		OpenedAt:   inc.OpenedAt.UTC().Format(time.RFC3339Nano),
	}
	if monitorName != "" {
		resp.MonitorName = &monitorName
	}
	if inc.ResolvedAt != nil {
		ra := inc.ResolvedAt.UTC().Format(time.RFC3339Nano)
		resp.ResolvedAt = &ra
		d := inc.ResolvedAt.Sub(inc.OpenedAt).Seconds()
		resp.DurationSeconds = &d
	}
	return resp
}

func incidentLocationID(locationID string) string {
	locationID = strings.TrimSpace(locationID)
	if locationID == "" {
		return "public"
	}
	return locationID
}

func writeIncidentError(w stdhttp.ResponseWriter, err error) {
	switch {
	case errors.Is(err, usecases.ErrInvalidIncidentStatus):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid incident status filter", []fieldDetail{{
			Field: "status", Message: "must be one of all, open, resolved",
		}})
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "incident not found", nil)
	default:
		writeUseCaseError(w, err)
	}
}

// parseLimit accepts an empty or non-negative integer limit (0 → default).
func parseLimit(w stdhttp.ResponseWriter, raw string) (int, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid limit", []fieldDetail{{
			Field: "limit", Message: "must be a non-negative integer",
		}})
		return 0, false
	}
	return n, true
}

// parseWindow accepts 1h, 24h or 7d (default 24h).
func parseWindow(w stdhttp.ResponseWriter, raw string) (string, time.Duration, bool) {
	name := strings.TrimSpace(raw)
	if name == "" {
		name = "24h"
	}
	d, ok := summaryWindows[name]
	if !ok {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid summary window", []fieldDetail{{
			Field: "window", Message: "must be one of 1h, 24h, 7d",
		}})
		return "", 0, false
	}
	return name, d, true
}
