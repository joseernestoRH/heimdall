package http

import (
	stdhttp "net/http"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/secret"
)

// SecretsAPI wires owner-scoped secret metadata endpoints.
type SecretsAPI struct {
	Service *usecases.SecretService
}

type createSecretRequest struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type secretResponse struct {
	ID        string `json:"id"`
	OwnerID   string `json:"ownerId"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
	Version   int    `json:"version"`
}

func (s *Server) handleSecretsCollection(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.secrets == nil || s.secrets.Service == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "secret store unavailable", nil)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	switch r.Method {
	case stdhttp.MethodGet:
		items, err := s.secrets.Service.List(r.Context(), owner)
		if err != nil {
			writeUseCaseError(w, err)
			return
		}
		out := make([]secretResponse, 0, len(items))
		for _, it := range items {
			out = append(out, toSecretResponse(it))
		}
		writeJSONStatus(w, stdhttp.StatusOK, map[string]any{"items": out})
	case stdhttp.MethodPost:
		var req createSecretRequest
		if err := decodeJSONBody(w, r, &req); err != nil {
			writeBodyDecodeError(w, err)
			return
		}
		got, err := s.secrets.Service.Create(r.Context(), usecases.CreateSecretInput{OwnerID: owner, Name: req.Name, Value: req.Value})
		req.Value = ""
		if err != nil {
			if err == secret.ErrInvalid {
				writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid secret input", nil)
				return
			}
			writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "secret store unavailable", nil)
			return
		}
		writeJSONStatus(w, stdhttp.StatusCreated, toSecretResponse(got))
	default:
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
	}
}

func (s *Server) handleSecretItem(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if s.secrets == nil || s.secrets.Service == nil {
		writeError(w, stdhttp.StatusServiceUnavailable, codeInternal, "secret store unavailable", nil)
		return
	}
	owner, ok := ownerFromContext(r.Context())
	if !ok {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing owner identity", nil)
		return
	}
	if r.Method != stdhttp.MethodDelete {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimSpace(r.PathValue("secretId"))
	version, err := parseIfMatch(r.Header.Get("If-Match"))
	if err != nil {
		writeError(w, stdhttp.StatusBadRequest, codeValidation, "invalid If-Match header", nil)
		return
	}
	if err := s.secrets.Service.Delete(r.Context(), owner, id, version); err != nil {
		writeUseCaseError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}

func toSecretResponse(v secret.PublicView) secretResponse {
	return secretResponse{
		ID: v.ID, OwnerID: v.OwnerID, Name: v.Name,
		CreatedAt: v.CreatedAt.UTC().Format(time.RFC3339Nano),
		UpdatedAt: v.UpdatedAt.UTC().Format(time.RFC3339Nano),
		Version:   v.Version,
	}
}
