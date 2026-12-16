package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	stdhttp "net/http"
	"strconv"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

const maxAgentBodyBytes = 1 << 16

// AgentsAPI wires private-agent administration into the HTTP adapter.
type AgentsAPI struct {
	Create      *agents.Create
	Get         *agents.Get
	List        *agents.List
	CreateGrant *agents.CreateGrant
	Revoke      *agents.Revoke
	Jobs        ports.RemoteJobRepository
	Monitors    ports.MonitorRepository
	Clock       ports.Clock
}

type agentResponse struct {
	ID                   string  `json:"id"`
	OwnerID              string  `json:"ownerId"`
	Name                 string  `json:"name"`
	Status               string  `json:"status"`
	LastHeartbeatAt      *string `json:"lastHeartbeatAt,omitempty"`
	CertificateExpiresAt *string `json:"certificateExpiresAt,omitempty"`
	Capacity             int     `json:"capacity"`
	Pending              int     `json:"pending"`
	AssignedMonitors     int     `json:"assignedMonitors"`
}

type agentListResponse struct {
	Items      []agentResponse `json:"items"`
	NextCursor string          `json:"nextCursor"`
}

type createAgentRequest struct {
	Name string `json:"name"`
}

type enrollmentResponse struct {
	Token     string `json:"token"`
	ExpiresAt string `json:"expiresAt"`
}

func (s *Server) handleAgentsCollection(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.agents == nil {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "not found", nil)
		return
	}
	switch r.Method {
	case stdhttp.MethodGet:
		s.handleListAgents(w, r)
	case stdhttp.MethodPost:
		s.handleCreateAgent(w, r)
	default:
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
	}
}

func (s *Server) handleAgentItem(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.agents == nil {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "not found", nil)
		return
	}
	agentID := r.PathValue("agentId")
	if agentID == "" {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "agent not found", nil)
		return
	}
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	st, err := s.agents.Get.Execute(r.Context(), agents.GetInput{OwnerID: owner, AgentID: agentID})
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, s.toAgentResponse(r.Context(), st))
}

func (s *Server) handleAgentEnrollments(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.agents == nil {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "not found", nil)
		return
	}
	if r.Method != stdhttp.MethodPost {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	role, _ := roleFromContext(r.Context())
	grant, err := s.agents.CreateGrant.Execute(r.Context(), agents.CreateGrantInput{
		OwnerID: owner, AgentID: r.PathValue("agentId"), Role: role,
	})
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusCreated, enrollmentResponse{
		Token:     grant.Token,
		ExpiresAt: grant.ExpiresAt.UTC().Format(time.RFC3339Nano),
	})
}

func (s *Server) handleAgentRevoke(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.agents == nil {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "not found", nil)
		return
	}
	if r.Method != stdhttp.MethodPost {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	role, _ := roleFromContext(r.Context())
	st, err := s.agents.Revoke.Execute(r.Context(), agents.RevokeInput{
		OwnerID: owner, AgentID: r.PathValue("agentId"), Role: role,
	})
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusOK, s.toAgentResponse(r.Context(), st))
}

func (s *Server) handleListAgents(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	page, err := s.agents.List.Execute(r.Context(), agents.ListInput{
		OwnerID: owner, Limit: limit, Cursor: r.URL.Query().Get("cursor"),
	})
	if err != nil {
		writeAgentError(w, err)
		return
	}
	items := make([]agentResponse, 0, len(page.Items))
	for _, st := range page.Items {
		items = append(items, s.toAgentResponse(r.Context(), st))
	}
	writeJSONStatus(w, stdhttp.StatusOK, agentListResponse{Items: items, NextCursor: page.NextCursor})
}

func (s *Server) handleCreateAgent(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	role, _ := roleFromContext(r.Context())
	var req createAgentRequest
	if err := decodeAgentBody(r, &req); err != nil {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid agent input", nil)
		return
	}
	st, err := s.agents.Create.Execute(r.Context(), agents.CreateInput{
		OwnerID: owner, Name: req.Name, Role: role,
	})
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSONStatus(w, stdhttp.StatusCreated, s.toAgentResponse(r.Context(), st))
}

func (s *Server) toAgentResponse(ctx context.Context, st agent.State) agentResponse {
	now := time.Now().UTC()
	if s.agents.Clock != nil {
		now = s.agents.Clock.Now().UTC()
	}
	pending := 0
	if s.agents.Jobs != nil {
		if n, err := s.agents.Jobs.CountPending(ctx, st.Key); err == nil {
			pending = n
		}
	}
	assigned := 0
	if s.agents.Monitors != nil {
		assigned = countAssignedMonitors(ctx, s.agents.Monitors, st.Owner, st.ID)
	}
	resp := agentResponse{
		ID: st.ID, OwnerID: st.Owner, Name: st.Name, Status: st.Status(now),
		Capacity: st.Capacity, Pending: pending, AssignedMonitors: assigned,
	}
	if !st.LastBeat.IsZero() {
		t := st.LastBeat.UTC().Format(time.RFC3339Nano)
		resp.LastHeartbeatAt = &t
	}
	if !st.Expires.IsZero() {
		t := st.Expires.UTC().Format(time.RFC3339Nano)
		resp.CertificateExpiresAt = &t
	}
	return resp
}

func countAssignedMonitors(ctx context.Context, repo ports.MonitorRepository, ownerID, agentID string) int {
	n := 0
	cursor := ""
	for {
		page, err := repo.ListByOwner(ctx, ownerID, ports.MaxMonitorListLimit, cursor)
		if err != nil {
			return n
		}
		for _, m := range page.Items {
			if m.ExecutionMode() == monitor.ExecutionPrivateAgent && m.AgentID == agentID {
				n++
			}
		}
		if page.NextCursor == "" {
			return n
		}
		cursor = page.NextCursor
	}
}

func decodeAgentBody(r *stdhttp.Request, dst any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxAgentBodyBytes))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func writeAgentError(w stdhttp.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "agent not found", nil)
	case errors.Is(err, ports.ErrForbidden):
		writeError(w, stdhttp.StatusForbidden, codeUnauthorized, "insufficient permissions", nil)
	case errors.Is(err, ports.ErrConflict):
		writeError(w, stdhttp.StatusConflict, codeConflict, "agent conflict", nil)
	case errors.Is(err, ports.ErrQuotaExceeded):
		writeError(w, stdhttp.StatusTooManyRequests, "quota_exceeded", "owner agent quota exceeded", nil)
	case errors.Is(err, ports.ErrInvalidCursor):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid cursor", nil)
	case errors.Is(err, agent.ErrInvalid):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid agent input", nil)
	default:
		writeError(w, stdhttp.StatusInternalServerError, codeInternal, "internal server error", nil)
	}
}
