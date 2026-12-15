package memory

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

var _ ports.IncidentOwnerReconciler = (*IncidentRepository)(nil)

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
// Complete is false when the page stopped at Limit with more overlapping
// incidents remaining.
func (r *IncidentRepository) ListByMonitor(ctx context.Context, monitorID string, from, to time.Time, limit int) (ports.MonitorIncidentPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.MonitorIncidentPage{}, err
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
	out := make([]incident.Incident, 0, limit)
	for _, inc := range all {
		if inc.ResolvedAt != nil && inc.ResolvedAt.Before(from) {
			break
		}
		if len(out) == limit {
			next := encodeIncidentCursor(incidentCursor{
				Owner:  monitorID,
				Status: "monitor",
				SK:     incident.SortKey(inc.OpenedAt, inc.ID),
			})
			return ports.MonitorIncidentPage{Items: out, Complete: false, NextCursor: next}, nil
		}
		out = append(out, inc)
	}
	return ports.MonitorIncidentPage{Items: out, Complete: true}, nil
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

// ReconcileMissingOwnerAttributes backfills owner IDs in memory (idempotent).
// When ownerLookup is nil, rows without OwnerID are counted as unattributable.
func (r *IncidentRepository) ReconcileMissingOwnerAttributes(ctx context.Context, cursor string, limit int) (ports.IncidentOwnerReconcilePage, error) {
	if err := ctx.Err(); err != nil {
		return ports.IncidentOwnerReconcilePage{}, err
	}
	if limit <= 0 {
		limit = 50
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.incidents))
	for id := range r.incidents {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	start := 0
	if cursor != "" {
		for i, id := range ids {
			if id == cursor {
				start = i + 1
				break
			}
		}
	}
	page := ports.IncidentOwnerReconcilePage{}
	for i := start; i < len(ids) && page.Examined < limit; i++ {
		page.Examined++
		inc := r.incidents[ids[i]]
		if strings.TrimSpace(inc.OwnerID) != "" {
			if i+1 < len(ids) && page.Examined == limit {
				page.NextCursor = ids[i]
			}
			continue
		}
		if r.ownerLookup == nil {
			page.SkippedUnattributable++
		} else {
			owner, err := r.ownerLookup(ctx, inc.MonitorID)
			if errors.Is(err, ports.ErrNotFound) {
				page.SkippedUnattributable++
			} else if err != nil {
				return page, err
			} else {
				inc.OwnerID = owner
				r.incidents[ids[i]] = inc
				page.Updated++
			}
		}
		if i+1 < len(ids) && page.Examined == limit {
			page.NextCursor = ids[i]
		}
	}
	return page, nil
}

// SetOwnerLookup wires the monitor owner resolver for reconcile.
func (r *IncidentRepository) SetOwnerLookup(fn func(ctx context.Context, monitorID string) (string, error)) {
	r.ownerLookup = fn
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
