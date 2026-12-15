package audit

import (
	"context"
	"log/slog"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// SlogAuditor writes redacted audit events to structured logs.
type SlogAuditor struct {
	log *slog.Logger
}

// NewSlogAuditor constructs an auditor.
func NewSlogAuditor(log *slog.Logger) *SlogAuditor {
	if log == nil {
		log = slog.Default()
	}
	return &SlogAuditor{log: log}
}

// Record emits a single audit line without secrets.
func (a *SlogAuditor) Record(ctx context.Context, ev ports.AuditEvent) {
	a.log.InfoContext(ctx, "audit",
		"actor", ev.Actor,
		"action", ev.Action,
		"resource", ev.Resource,
		"resourceId", ev.ResourceID,
		"ownerId", ev.OwnerID,
		"result", ev.Result,
	)
}

var _ ports.Auditor = (*SlogAuditor)(nil)
