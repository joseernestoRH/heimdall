package http

import (
	stdhttp "net/http"
	"sort"
	"strings"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

type meOwnerResponse struct {
	OwnerID string `json:"ownerId"`
	Role    string `json:"role"`
}

type meResponse struct {
	Subject string            `json:"subject"`
	Email   string            `json:"email,omitempty"`
	Owners  []meOwnerResponse `json:"owners"`
}

// handleMe returns the authenticated subject's owner grants.
// It verifies the bearer token and does not accept X-Heimdall-Owner-Id as authority.
// A subject with no memberships is denied.
func (s *Server) handleMe(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if r.Method != stdhttp.MethodGet {
		w.WriteHeader(stdhttp.StatusMethodNotAllowed)
		return
	}
	if s.auth.Mode != AuthModeOIDC {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "authentication is not configured", nil)
		return
	}
	if s.auth.Verifier == nil || s.auth.Memberships == nil {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "authentication is not configured", nil)
		return
	}
	raw := strings.TrimSpace(r.Header.Get(authzHeader))
	if !strings.HasPrefix(raw, bearerPrefix) {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "missing bearer token", nil)
		return
	}
	token := strings.TrimSpace(strings.TrimPrefix(raw, bearerPrefix))
	principal, err := s.auth.Verifier.VerifyAccessToken(r.Context(), token)
	if err != nil {
		writeError(w, stdhttp.StatusUnauthorized, codeUnauthorized, "invalid or expired access token", nil)
		return
	}
	list, err := s.auth.Memberships.ListBySubject(r.Context(), principal.Subject)
	if err != nil {
		s.logger.Error("list memberships", "error", err)
		writeError(w, stdhttp.StatusInternalServerError, codeInternal, "membership lookup failed", nil)
		return
	}
	if len(list) == 0 {
		if s.auth.Auditor != nil {
			s.auth.Auditor.Record(r.Context(), ports.AuditEvent{
				Actor: principal.Subject, Action: "authz.deny", Resource: "membership", Result: "forbidden",
			})
		}
		writeError(w, stdhttp.StatusForbidden, codeUnauthorized, "no memberships for subject", nil)
		return
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].OwnerID < list[j].OwnerID
	})
	owners := make([]meOwnerResponse, 0, len(list))
	for _, mem := range list {
		if _, err := identity.ParseRole(string(mem.Role)); err != nil {
			s.logger.Error("membership role", "error", err)
			writeError(w, stdhttp.StatusInternalServerError, codeInternal, "membership lookup failed", nil)
			return
		}
		owners = append(owners, meOwnerResponse{OwnerID: mem.OwnerID, Role: string(mem.Role)})
	}
	email := strings.TrimSpace(principal.Email)
	writeJSONStatus(w, stdhttp.StatusOK, meResponse{
		Subject: principal.Subject,
		Email:   email,
		Owners:  owners,
	})
}
