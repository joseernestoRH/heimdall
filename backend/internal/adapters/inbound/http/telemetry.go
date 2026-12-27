package http

import (
	"errors"
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
)

// TelemetryAPI wires owner-scoped ingest credential and query endpoints.
type TelemetryAPI struct {
	Credentials *usecases.IngestCredentialService
	Query       *usecases.TelemetryQuery
	Store       ports.TelemetryStore
}

type createCredentialRequest struct {
	Name string `json:"name"`
}

type credentialResponse struct {
	ID        string   `json:"id"`
	OwnerID   string   `json:"ownerId"`
	Name      string   `json:"name"`
	CreatedAt string   `json:"createdAt"`
	RotatedAt string   `json:"rotatedAt,omitempty"`
	RevokedAt string   `json:"revokedAt,omitempty"`
	Scopes    []string `json:"scopes"`
	Token     string   `json:"token,omitempty"`
}

func (s *Server) handleTelemetryCredentials(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.telemetry == nil || s.telemetry.Credentials == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "telemetry credentials unavailable", nil)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	switch r.Method {
	case stdhttp.MethodGet:
		items, err := s.telemetry.Credentials.List(r.Context(), owner)
		if err != nil {
			writeTelemetryCredentialError(w, err)
			return
		}
		out := make([]credentialResponse, 0, len(items))
		for _, item := range items {
			out = append(out, toCredentialResponse(item, ""))
		}
		writeJSONStatus(w, stdhttp.StatusOK, map[string]any{"items": out})
	case stdhttp.MethodPost:
		var req createCredentialRequest
		if err := decodeJSONBody(w, r, &req); err != nil {
			writeBodyDecodeError(w, err)
			return
		}
		issued, err := s.telemetry.Credentials.Create(r.Context(), usecases.CreateIngestCredentialInput{OwnerID: owner, Name: req.Name})
		if err != nil {
			writeTelemetryCredentialError(w, err)
			return
		}
		writeJSONStatus(w, stdhttp.StatusCreated, toCredentialResponse(issued.Credential, issued.Token))
	default:
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
	}
}

func (s *Server) handleTelemetryCredentialRotate(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleTelemetryCredentialAction(w, r, true)
}

func (s *Server) handleTelemetryCredentialRevoke(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleTelemetryCredentialAction(w, r, false)
}

func (s *Server) handleTelemetryCredentialAction(w stdhttp.ResponseWriter, r *stdhttp.Request, rotate bool) {
	if s.telemetry == nil || s.telemetry.Credentials == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "telemetry credentials unavailable", nil)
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
	id := strings.TrimSpace(r.PathValue("credentialId"))
	if rotate {
		issued, err := s.telemetry.Credentials.Rotate(r.Context(), owner, id)
		if err != nil {
			writeTelemetryCredentialError(w, err)
			return
		}
		writeJSONStatus(w, stdhttp.StatusOK, toCredentialResponse(issued.Credential, issued.Token))
		return
	}
	if err := s.telemetry.Credentials.Revoke(r.Context(), owner, id); err != nil {
		writeTelemetryCredentialError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}

func toCredentialResponse(cred ingestcred.Credential, token string) credentialResponse {
	out := credentialResponse{
		ID: cred.ID, OwnerID: cred.OwnerID, Name: cred.Name,
		CreatedAt: cred.CreatedAt.UTC().Format(time.RFC3339Nano),
		Scopes:    append([]string(nil), cred.Scopes...),
		Token:     token,
	}
	if !cred.RotatedAt.IsZero() {
		out.RotatedAt = cred.RotatedAt.UTC().Format(time.RFC3339Nano)
	}
	if !cred.RevokedAt.IsZero() {
		out.RevokedAt = cred.RevokedAt.UTC().Format(time.RFC3339Nano)
	}
	return out
}

func (s *Server) handleTelemetryTrace(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleTelemetryQuery(w, r, false)
}

func (s *Server) handleTelemetryTraceSignals(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	s.handleTelemetryQuery(w, r, true)
}

func (s *Server) handleTelemetryQuery(w stdhttp.ResponseWriter, r *stdhttp.Request, signals bool) {
	if s.telemetry == nil || s.telemetry.Query == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "telemetry query unavailable", nil)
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
	traceID := strings.TrimSpace(r.PathValue("traceId"))
	if signals {
		items, err := s.telemetry.Query.ListSignals(r.Context(), owner, traceID)
		if err != nil {
			writeTelemetryQueryError(w, err)
			return
		}
		out := make([]telemetryRecordResponse, 0, len(items))
		for _, item := range items {
			out = append(out, toTelemetryRecordResponse(item))
		}
		writeJSONStatus(w, stdhttp.StatusOK, map[string]any{"traceId": traceID, "items": out})
		return
	}
	trace, err := s.telemetry.Query.GetTrace(r.Context(), owner, traceID)
	if err != nil {
		writeTelemetryQueryError(w, err)
		return
	}
	spans := make([]telemetryRecordResponse, 0, len(trace.Spans))
	for _, span := range trace.Spans {
		spans = append(spans, toTelemetryRecordResponse(span))
	}
	writeJSONStatus(w, stdhttp.StatusOK, map[string]any{"ownerId": trace.OwnerID, "traceId": trace.TraceID, "spans": spans})
}

type telemetryRecordResponse struct {
	OwnerID     string            `json:"ownerId"`
	Signal      string            `json:"signal"`
	ServiceName string            `json:"serviceName"`
	TraceID     string            `json:"traceId"`
	SpanID      string            `json:"spanId"`
	Timestamp   string            `json:"timestamp"`
	Attributes  map[string]string `json:"attributes,omitempty"`
	Body        string            `json:"body,omitempty"`
	Value       *float64          `json:"value,omitempty"`
}

func toTelemetryRecordResponse(rec ports.Record) telemetryRecordResponse {
	out := telemetryRecordResponse{
		OwnerID: rec.OwnerID, Signal: rec.Signal, ServiceName: rec.ServiceName,
		TraceID: rec.TraceID, SpanID: rec.SpanID, Timestamp: rec.Timestamp.UTC().Format(time.RFC3339Nano),
		Attributes: rec.Attributes, Body: rec.Body,
	}
	if rec.HasMetricValue {
		value := rec.MetricValue
		out.Value = &value
	}
	return out
}

func writeTelemetryQueryError(w stdhttp.ResponseWriter, err error) {
	if errors.Is(err, ports.ErrNotFound) {
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "trace not found", nil)
		return
	}
	writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "telemetry query unavailable", nil)
}

func writeTelemetryCredentialError(w stdhttp.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ingestcred.ErrInvalid):
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid ingest credential", nil)
	case errors.Is(err, ingestcred.ErrDenied):
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "ingest credential denied", nil)
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, stdhttp.StatusNotFound, codeNotFound, "ingest credential not found", nil)
	default:
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "telemetry credentials unavailable", nil)
	}
}
