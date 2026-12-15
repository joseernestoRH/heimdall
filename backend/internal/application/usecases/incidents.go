package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
)

// IncidentView is one incident with the monitor name when the monitor still
// exists and is owned by the caller (MonitorName empty otherwise).
type IncidentView struct {
	Incident    incident.Incident
	MonitorName string
}

// DeliveryView is the operator-safe projection of an outbox event: no
// destination, URL or payload, and LastError is the sanitized class.
type DeliveryView struct {
	Type        incident.EventType
	State       incident.DeliveryState
	Attempts    int
	LastError   string
	NextAttempt *time.Time // pending events only
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// IncidentDetail is one incident plus its notification delivery status.
// Deliveries is empty when no webhook was configured at transition time.
type IncidentDetail struct {
	IncidentView
	Deliveries []DeliveryView
}

// IncidentListPage is one owner-scoped page of incidents.
type IncidentListPage struct {
	Items      []IncidentView
	NextCursor string
}

// ListIncidentsInput selects an owner's incidents.
type ListIncidentsInput struct {
	OwnerID string
	Status  ports.IncidentStatusFilter
	Limit   int
	Cursor  string
}

// ErrInvalidIncidentStatus is returned for an unsupported status filter.
var ErrInvalidIncidentStatus = errors.New("invalid incident status filter")

type incidentReads struct {
	reader   ports.IncidentReader
	events   ports.IncidentRepository
	monitors ports.MonitorRepository
	clock    ports.Clock
}

// monitorNames resolves names for the distinct monitors of a page (at most
// one keyed read per monitor, bounded by the page size). Monitors that were
// deleted or are not owned by ownerID get no name.
func (r incidentReads) monitorNames(ctx context.Context, ownerID string, items []incident.Incident) (map[string]string, error) {
	names := make(map[string]string)
	seen := make(map[string]bool)
	for _, inc := range items {
		if seen[inc.MonitorID] {
			continue
		}
		seen[inc.MonitorID] = true
		m, err := r.monitors.GetByID(ctx, inc.MonitorID)
		if errors.Is(err, ports.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if m.OwnerID == ownerID {
			names[m.ID] = m.Name
		}
	}
	return names, nil
}

// ListIncidents returns owner-scoped incident history, newest first.
type ListIncidents struct{ incidentReads }

// NewListIncidents constructs the use case.
func NewListIncidents(reader ports.IncidentReader, monitors ports.MonitorRepository) *ListIncidents {
	return &ListIncidents{incidentReads{reader: reader, monitors: monitors}}
}

// Execute returns one page. The owner index only contains the caller's
// incidents, and the cursor is bound to the owner and filter.
func (uc *ListIncidents) Execute(ctx context.Context, in ListIncidentsInput) (IncidentListPage, error) {
	if err := ctx.Err(); err != nil {
		return IncidentListPage{}, err
	}
	switch in.Status {
	case "":
		in.Status = ports.IncidentStatusAll
	case ports.IncidentStatusAll, ports.IncidentStatusOpen, ports.IncidentStatusResolved:
	default:
		return IncidentListPage{}, ErrInvalidIncidentStatus
	}
	page, err := uc.reader.ListByOwner(ctx, in.OwnerID, ports.IncidentListQuery{Status: in.Status, Limit: in.Limit, Cursor: in.Cursor})
	if err != nil {
		return IncidentListPage{}, err
	}
	names, err := uc.monitorNames(ctx, in.OwnerID, page.Items)
	if err != nil {
		return IncidentListPage{}, err
	}
	out := IncidentListPage{Items: make([]IncidentView, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, inc := range page.Items {
		// Defense in depth: never return a row stamped for another owner.
		if inc.OwnerID != in.OwnerID {
			continue
		}
		out.Items = append(out.Items, IncidentView{Incident: inc, MonitorName: names[inc.MonitorID]})
	}
	return out, nil
}

// GetIncident returns one owner-scoped incident with delivery status.
type GetIncident struct{ incidentReads }

// NewGetIncident constructs the use case.
func NewGetIncident(reader ports.IncidentReader, events ports.IncidentRepository, monitors ports.MonitorRepository) *GetIncident {
	return &GetIncident{incidentReads{reader: reader, events: events, monitors: monitors}}
}

// Execute resolves the incident ID to its key; malformed IDs, unknown
// incidents and other owners' incidents all return ErrNotFound.
func (uc *GetIncident) Execute(ctx context.Context, ownerID, incidentID string) (IncidentDetail, error) {
	if err := ctx.Err(); err != nil {
		return IncidentDetail{}, err
	}
	monitorID, openedAt, err := incident.ParseIncidentID(incidentID)
	if err != nil {
		return IncidentDetail{}, ports.ErrNotFound
	}
	inc, err := uc.reader.GetIncident(ctx, monitorID, openedAt)
	if err != nil {
		return IncidentDetail{}, err
	}
	if ownerID == "" || inc.OwnerID != ownerID {
		return IncidentDetail{}, ports.ErrNotFound
	}
	names, err := uc.monitorNames(ctx, ownerID, []incident.Incident{inc})
	if err != nil {
		return IncidentDetail{}, err
	}
	detail := IncidentDetail{IncidentView: IncidentView{Incident: inc, MonitorName: names[inc.MonitorID]}}
	for _, typ := range []incident.EventType{incident.EventOpened, incident.EventResolved} {
		ev, err := uc.events.GetEvent(ctx, incident.StableEventID(inc.ID, typ))
		if errors.Is(err, ports.ErrNotFound) {
			continue
		}
		if err != nil {
			return IncidentDetail{}, err
		}
		d := DeliveryView{
			Type: ev.Type, State: ev.State, Attempts: ev.Attempts, LastError: ev.LastError,
			CreatedAt: ev.CreatedAt, UpdatedAt: ev.UpdatedAt,
		}
		if ev.State == incident.DeliveryPending {
			next := ev.NextAttempt
			d.NextAttempt = &next
		}
		detail.Deliveries = append(detail.Deliveries, d)
	}
	return detail, nil
}

// ListMonitorIncidentsInput selects incidents of one owned monitor that
// overlap the trailing window ending now.
type ListMonitorIncidentsInput struct {
	OwnerID   string
	MonitorID string
	Window    time.Duration // zero → DefaultSummaryWindow
	Limit     int
}

// MonitorIncidents is the window-scoped incident list for chart markers.
// Complete is false when Items was truncated at the limit.
type MonitorIncidents struct {
	Items       []incident.Incident
	MonitorName string
	Window      time.Duration
	From        time.Time
	To          time.Time
	Complete    bool
	NextCursor  string
}

// ListMonitorIncidents returns incidents overlapping a summary window.
type ListMonitorIncidents struct {
	incidentReads
	history checkHistory
}

// NewListMonitorIncidents constructs the use case.
func NewListMonitorIncidents(reader ports.IncidentReader, monitors ports.MonitorRepository, clock ports.Clock) *ListMonitorIncidents {
	return &ListMonitorIncidents{
		incidentReads: incidentReads{reader: reader, monitors: monitors},
		history:       newCheckHistory(monitors, nil, clock, 0),
	}
}

// Execute verifies ownership before reading the monitor's incidents.
func (uc *ListMonitorIncidents) Execute(ctx context.Context, in ListMonitorIncidentsInput) (MonitorIncidents, error) {
	if err := ctx.Err(); err != nil {
		return MonitorIncidents{}, err
	}
	window := in.Window
	if window == 0 {
		window = DefaultSummaryWindow
	}
	if !isSupportedWindow(window) {
		return MonitorIncidents{}, ErrInvalidWindow
	}
	m, err := uc.history.ownedMonitor(ctx, in.OwnerID, in.MonitorID)
	if err != nil {
		return MonitorIncidents{}, err
	}
	to := uc.history.clock.Now().UTC()
	from := to.Add(-window)
	page, err := uc.reader.ListByMonitor(ctx, m.ID, from, to, in.Limit)
	if err != nil {
		return MonitorIncidents{}, err
	}
	return MonitorIncidents{
		Items: page.Items, MonitorName: m.Name, Window: window, From: from, To: to,
		Complete: page.Complete, NextCursor: page.NextCursor,
	}, nil
}
