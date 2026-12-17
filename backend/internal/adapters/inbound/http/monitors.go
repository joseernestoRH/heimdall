package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	stdhttp "net/http"
	"strconv"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

const maxMonitorBodyBytes = 1 << 16

// MonitorAPI wires monitor use cases into the inbound HTTP adapter.
// Checks and Summary are optional; their routes are registered only when set.
type MonitorAPI struct {
	Create  *usecases.CreateMonitor
	Get     *usecases.GetMonitor
	List    *usecases.ListMonitors
	Update  *usecases.UpdateMonitor
	Delete  *usecases.DeleteMonitor
	Checks  *usecases.ListMonitorChecks
	Summary *usecases.GetMonitorSummary
	// Incident reads (T009); routes are mounted only when all are set.
	Incidents        *usecases.ListIncidents
	Incident         *usecases.GetIncident
	MonitorIncidents *usecases.ListMonitorIncidents
	Overview         *usecases.GetOverview
	// AuthorizeAgent verifies same-owner non-revoked agents before binding.
	// Nil fails closed for private create/rebind; provided by the parent.
	AuthorizeAgent func(ctx context.Context, ownerID, agentID string) error
}

type createMonitorRequest struct {
	Name            string  `json:"name"`
	Execution       string  `json:"execution"`
	AgentID         string  `json:"agentId"`
	Alias           string  `json:"alias"`
	URL             *string `json:"url"`
	IntervalSeconds int64   `json:"intervalSeconds"`
	TimeoutSeconds  int64   `json:"timeoutSeconds"`
}

type patchMonitorRequest struct {
	Name            *string `json:"name"`
	Execution       *string `json:"execution"`
	AgentID         *string `json:"agentId"`
	Alias           *string `json:"alias"`
	URL             *string `json:"url"`
	IntervalSeconds *int64  `json:"intervalSeconds"`
	TimeoutSeconds  *int64  `json:"timeoutSeconds"`
	Enabled         *bool   `json:"enabled"`
}

type monitorResponse struct {
	ID              string  `json:"id"`
	OwnerID         string  `json:"ownerId"`
	Name            string  `json:"name"`
	Execution       string  `json:"execution"`
	AgentID         string  `json:"agentId,omitempty"`
	Alias           string  `json:"alias,omitempty"`
	URL             string  `json:"url,omitempty"`
	IntervalSeconds int64   `json:"intervalSeconds"`
	TimeoutSeconds  int64   `json:"timeoutSeconds"`
	Enabled         bool    `json:"enabled"`
	NextCheckAt     *string `json:"nextCheckAt,omitempty"`
	Version         int     `json:"version"`
	CreatedAt       string  `json:"createdAt"`
	UpdatedAt       string  `json:"updatedAt"`
}

type monitorListResponse struct {
	Items      []monitorResponse `json:"items"`
	NextCursor string            `json:"nextCursor"`
}

func (s *Server) handleMonitorsCollection(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	switch r.Method {
	case stdhttp.MethodGet:
		s.handleListMonitors(w, r)
	case stdhttp.MethodPost:
		s.handleCreateMonitor(w, r)
	default:
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
	}
}

func (s *Server) handleMonitorItem(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id := r.PathValue("monitorId")
	if strings.TrimSpace(id) == "" {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "monitor not found", nil)
		return
	}

	switch r.Method {
	case stdhttp.MethodGet:
		s.handleGetMonitor(w, r, id)
	case stdhttp.MethodPatch:
		s.handlePatchMonitor(w, r, id)
	case stdhttp.MethodDelete:
		s.handleDeleteMonitor(w, r, id)
	default:
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
	}
}

func (s *Server) handleCreateMonitor(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}

	var req createMonitorRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	interval, err := durationFromSeconds(req.IntervalSeconds, "intervalSeconds")
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid monitor input", []fieldDetail{{
			Field: "intervalSeconds", Message: err.Error(),
		}})
		return
	}
	timeout, err := durationFromSeconds(req.TimeoutSeconds, "timeoutSeconds")
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid monitor input", []fieldDetail{{
			Field: "timeoutSeconds", Message: err.Error(),
		}})
		return
	}

	execution := strings.TrimSpace(req.Execution)
	if execution == "" {
		execution = monitor.ExecutionPublicHTTP
	}
	role, _ := roleFromContext(r.Context())
	if execution == monitor.ExecutionPrivateAgent && (s.auth.Mode == AuthModeDev || role != identity.RoleAdmin) {
		writeError(w, stdhttp.StatusForbidden, codeUnauthorized, "insufficient permissions", nil)
		return
	}

	in := usecases.CreateMonitorInput{
		OwnerID:   owner,
		Name:      req.Name,
		Execution: execution,
		AgentID:   strings.TrimSpace(req.AgentID),
		Alias:     req.Alias,
		Interval:  interval,
		Timeout:   timeout,
		PrivateAccess: usecases.PrivateMonitorAccess{
			Role:           role,
			AuthorizeAgent: s.monitors.AuthorizeAgent,
		},
	}
	if req.URL != nil {
		in.URL = *req.URL
	}

	created, err := s.monitors.Create.Execute(r.Context(), in)
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusCreated, toMonitorResponse(created))
}

func (s *Server) handleListMonitors(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}

	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid limit", []fieldDetail{{
				Field: "limit", Message: "must be a non-negative integer",
			}})
			return
		}
		limit = parsed
	}

	page, err := s.monitors.List.Execute(r.Context(), usecases.ListMonitorsInput{
		OwnerID: owner,
		Limit:   limit,
		Cursor:  r.URL.Query().Get("cursor"),
	})
	if err != nil {
		if strings.Contains(err.Error(), "invalid list cursor") {
			writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid cursor", []fieldDetail{{
				Field: "cursor", Message: "must be a valid opaque cursor",
			}})
			return
		}
		writeUseCaseError(w, err)
		return
	}

	items := make([]monitorResponse, 0, len(page.Items))
	for _, m := range page.Items {
		items = append(items, toMonitorResponse(m))
	}
	writeJSONStatus(w, stdhttp.StatusOK, monitorListResponse{
		Items:      items,
		NextCursor: page.NextCursor,
	})
}

func (s *Server) handleGetMonitor(w stdhttp.ResponseWriter, r *stdhttp.Request, id string) {
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}

	got, err := s.monitors.Get.Execute(r.Context(), usecases.GetMonitorInput{
		OwnerID:   owner,
		MonitorID: id,
	})
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, toMonitorResponse(got))
}

func (s *Server) handlePatchMonitor(w stdhttp.ResponseWriter, r *stdhttp.Request, id string) {
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}

	version, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid If-Match header", []fieldDetail{{
			Field: "If-Match", Message: "must be the current monitor version",
		}})
		return
	}

	var req patchMonitorRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		writeBodyDecodeError(w, err)
		return
	}
	if req.Execution != nil {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid monitor input", []fieldDetail{{
			Field: "execution", Message: "cannot change execution mode",
		}})
		return
	}

	role, _ := roleFromContext(r.Context())
	in := usecases.UpdateMonitorInput{
		OwnerID:         owner,
		MonitorID:       id,
		ExpectedVersion: version,
		Name:            req.Name,
		AgentID:         req.AgentID,
		Alias:           req.Alias,
		URL:             req.URL,
		Enabled:         req.Enabled,
		PrivateAccess: usecases.PrivateMonitorAccess{
			Role:           role,
			AuthorizeAgent: s.monitors.AuthorizeAgent,
		},
	}
	if req.IntervalSeconds != nil {
		d, err := durationFromSeconds(*req.IntervalSeconds, "intervalSeconds")
		if err != nil {
			writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid monitor input", []fieldDetail{{
				Field: "intervalSeconds", Message: err.Error(),
			}})
			return
		}
		in.Interval = &d
	}
	if req.TimeoutSeconds != nil {
		d, err := durationFromSeconds(*req.TimeoutSeconds, "timeoutSeconds")
		if err != nil {
			writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid monitor input", []fieldDetail{{
				Field: "timeoutSeconds", Message: err.Error(),
			}})
			return
		}
		in.Timeout = &d
	}

	updated, err := s.monitors.Update.Execute(r.Context(), in)
	if err != nil {
		writeUseCaseError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, toMonitorResponse(updated))
}

func (s *Server) handleDeleteMonitor(w stdhttp.ResponseWriter, r *stdhttp.Request, id string) {
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}

	version, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid If-Match header", []fieldDetail{{
			Field: "If-Match", Message: "must be the current monitor version",
		}})
		return
	}

	if err := s.monitors.Delete.Execute(r.Context(), usecases.DeleteMonitorInput{
		OwnerID:         owner,
		MonitorID:       id,
		ExpectedVersion: version,
	}); err != nil {
		writeUseCaseError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}

func toMonitorResponse(m monitor.Monitor) monitorResponse {
	resp := monitorResponse{
		ID:              m.ID,
		OwnerID:         m.OwnerID,
		Name:            m.Name,
		Execution:       m.ExecutionMode(),
		AgentID:         m.AgentID,
		Alias:           m.Alias,
		URL:             m.URL,
		IntervalSeconds: int64(m.Interval / time.Second),
		TimeoutSeconds:  int64(m.Timeout / time.Second),
		Enabled:         m.Enabled,
		Version:         m.Version,
		CreatedAt:       m.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt:       m.UpdatedAt.UTC().Format(time.RFC3339Nano),
	}
	if !m.NextCheckAt.IsZero() {
		s := m.NextCheckAt.UTC().Format(time.RFC3339Nano)
		resp.NextCheckAt = &s
	}
	return resp
}

func decodeJSONBody(w stdhttp.ResponseWriter, r *stdhttp.Request, dst any) error {
	r.Body = stdhttp.MaxBytesReader(w, r.Body, maxMonitorBodyBytes)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("trailing data")
	}
	return nil
}

func writeBodyDecodeError(w stdhttp.ResponseWriter, err error) {
	var maxBytes *stdhttp.MaxBytesError
	if errors.As(err, &maxBytes) {
		writeError(w, stdhttp.StatusRequestEntityTooLarge, codeValidation, "request body too large", nil)
		return
	}
	writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid JSON body", nil)
}

func parseIfMatch(raw string) (int, error) {
	value := strings.TrimSpace(raw)
	value = strings.Trim(value, `"`)
	if value == "" {
		return 0, errors.New("missing")
	}
	n, err := strconv.Atoi(value)
	if err != nil || n < 1 {
		return 0, errors.New("invalid")
	}
	return n, nil
}

func writeUseCaseError(w stdhttp.ResponseWriter, err error) {
	var denied *netpolicy.ErrDenied
	if errors.As(err, &denied) {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid monitor input", []fieldDetail{{
			Field: denied.Field, Message: denied.Reason,
		}})
		return
	}

	var validation *monitor.ValidationError
	if errors.As(err, &validation) {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid monitor input", []fieldDetail{{
			Field: validation.Field, Message: validation.Reason,
		}})
		return
	}

	switch {
	case errors.Is(err, ports.ErrInvalidCursor):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid cursor", []fieldDetail{{
			Field: "cursor", Message: "must be a valid opaque cursor for this query",
		}})
	case errors.Is(err, usecases.ErrInvalidTimeRange):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid time range", []fieldDetail{{
			Field: "from", Message: "must not be after to",
		}})
	case errors.Is(err, usecases.ErrInvalidWindow):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid summary window", []fieldDetail{{
			Field: "window", Message: "must be one of 1h, 24h, 7d",
		}})
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "monitor not found", nil)
	case errors.Is(err, ports.ErrForbidden):
		writeError(w, stdhttp.StatusForbidden, codeUnauthorized, "insufficient permissions", nil)
	case errors.Is(err, ports.ErrConflict):
		writeError(w, stdhttp.StatusConflict, codeConflict, "monitor version conflict", nil)
	case errors.Is(err, ports.ErrQuotaExceeded):
		writeError(w, stdhttp.StatusTooManyRequests, "quota_exceeded", "owner monitor quota exceeded", nil)
	case errors.Is(err, usecases.ErrInvalidVersion):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid version", []fieldDetail{{
			Field: "If-Match", Message: "must be the current monitor version",
		}})
	default:
		writeError(w, stdhttp.StatusInternalServerError, codeInternal, "internal server error", nil)
	}
}
