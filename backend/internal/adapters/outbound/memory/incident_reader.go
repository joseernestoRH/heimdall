package memory

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

var _ ports.IncidentReader = (*IncidentRepository)(nil)

type incidentCursor struct {
	Owner  string `json:"o"`
	Status string `json:"s"`
	SK     string `json:"k"`
}

// ListByOwner returns the owner's incidents newest first.
func (r *IncidentRepository) ListByOwner(ctx context.Context, ownerID string, q ports.IncidentListQuery) (ports.IncidentPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.IncidentPage{}, err
	}
	ownerID = strings.TrimSpace(ownerID)
	status := normalizeIncidentStatus(q.Status)
	limit := normalizeIncidentLimit(q.Limit)
	after := ""
	if q.Cursor != "" {
		c, err := decodeIncidentCursor(q.Cursor)
		if err != nil || c.Owner != ownerID || c.Status != string(status) {
			return ports.IncidentPage{}, ports.ErrInvalidCursor
		}
		after = c.SK
	}

	r.mu.Lock()
	matches := make([]incident.Incident, 0)
	for _, inc := range r.incidents {
		if ownerID == "" || inc.OwnerID != ownerID {
			continue
		}
		if !statusMatches(status, inc.State) {
			continue
		}
		matches = append(matches, inc)
	}
	r.mu.Unlock()

	sort.Slice(matches, func(i, j int) bool {
		return incident.SortKey(matches[i].OpenedAt, matches[i].ID) > incident.SortKey(matches[j].OpenedAt, matches[j].ID)
	})
	out := make([]incident.Incident, 0, limit)
	next := ""
	for _, inc := range matches {
		sk := incident.SortKey(inc.OpenedAt, inc.ID)
		if after != "" && sk >= after {
			continue
		}
		if len(out) == limit {
			next = encodeIncidentCursor(incidentCursor{Owner: ownerID, Status: string(status), SK: incident.SortKey(out[len(out)-1].OpenedAt, out[len(out)-1].ID)})
			break
		}
		out = append(out, inc)
	}
	return ports.IncidentPage{Items: out, NextCursor: next}, nil
}

// ListByMonitor returns incidents overlapping [from, to], newest first.
func (r *IncidentRepository) ListByMonitor(ctx context.Context, monitorID string, from, to time.Time, limit int) ([]incident.Incident, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	monitorID = strings.TrimSpace(monitorID)
	limit = normalizeIncidentLimit(limit)
	r.mu.Lock()
	all := make([]incident.Incident, 0)
	for _, inc := range r.incidents {
		if inc.MonitorID == monitorID && !inc.OpenedAt.After(to) {
			all = append(all, inc)
		}
	}
	r.mu.Unlock()
	sort.Slice(all, func(i, j int) bool {
		return incident.SortKey(all[i].OpenedAt, all[i].ID) > incident.SortKey(all[j].OpenedAt, all[j].ID)
	})
	out := make([]incident.Incident, 0)
	for _, inc := range all {
		if inc.ResolvedAt != nil && inc.ResolvedAt.Before(from) {
			break
		}
		out = append(out, inc)
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

// GetIncident returns one incident by monitor and open instant.
func (r *IncidentRepository) GetIncident(ctx context.Context, monitorID string, openedAt time.Time) (incident.Incident, error) {
	if err := ctx.Err(); err != nil {
		return incident.Incident{}, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	inc, ok := r.incidents[incident.StableIncidentID(monitorID, openedAt)]
	if !ok {
		return incident.Incident{}, ports.ErrNotFound
	}
	return inc, nil
}

func normalizeIncidentStatus(s ports.IncidentStatusFilter) ports.IncidentStatusFilter {
	switch s {
	case ports.IncidentStatusOpen, ports.IncidentStatusResolved:
		return s
	default:
		return ports.IncidentStatusAll
	}
}

func normalizeIncidentLimit(limit int) int {
	if limit <= 0 {
		return ports.DefaultIncidentPageLimit
	}
	return min(limit, ports.MaxIncidentPageLimit)
}

func statusMatches(f ports.IncidentStatusFilter, s incident.State) bool {
	switch f {
	case ports.IncidentStatusOpen:
		return s == incident.StateOpen
	case ports.IncidentStatusResolved:
		return s == incident.StateResolved
	default:
		return true
	}
}

func encodeIncidentCursor(c incidentCursor) string {
	raw, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func decodeIncidentCursor(raw string) (incidentCursor, error) {
	var c incidentCursor
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(decoded, &c); err != nil {
		return c, err
	}
	if c.SK == "" {
		return c, ports.ErrInvalidCursor
	}
	return c, nil
}
