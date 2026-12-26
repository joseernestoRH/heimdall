package usecases

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/incident"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

// OverviewLimits bounds one overview request. Work is O(monitors in page)
// bounded reads: per monitor one status search and one window read under
// PerMonitor budgets, plus one open-incident read per currently configured
// location (at most five); all under Deadline (including ListByOwner).
type OverviewLimits struct {
	MaxMonitors  int           // page size cap (and default)
	Workers      int           // concurrent per-monitor reads
	Deadline     time.Duration // whole-request budget from Execute start
	RecentChecks int           // newest window records returned per monitor
	PerMonitor   HistoryLimits
}

// DefaultOverviewLimits returns production defaults. Per-monitor budgets
// are much smaller than the detail summary, so 7d windows on short
// intervals are reported as truncated (sample_limit) rather than read fully.
func DefaultOverviewLimits() OverviewLimits {
	return OverviewLimits{
		MaxMonitors:  ports.MaxMonitorListLimit,
		Workers:      8,
		Deadline:     5 * time.Second,
		RecentChecks: 30,
		PerMonitor: HistoryLimits{
			StatusMaxPages:    5,
			StatusMaxRecords:  500,
			StatusTimeout:     time.Second,
			SummaryMaxSamples: 2_000,
			SummaryMaxPages:   25,
			SummaryMaxRecords: 2_500,
			SummaryTimeout:    2 * time.Second,
		},
	}
}

func (l OverviewLimits) withDefaults() OverviewLimits {
	d := DefaultOverviewLimits()
	if l.MaxMonitors <= 0 || l.MaxMonitors > ports.MaxMonitorListLimit {
		l.MaxMonitors = d.MaxMonitors
	}
	if l.Workers <= 0 {
		l.Workers = d.Workers
	}
	if l.Deadline <= 0 {
		l.Deadline = d.Deadline
	}
	if l.RecentChecks <= 0 {
		l.RecentChecks = d.RecentChecks
	}
	if l.PerMonitor == (HistoryLimits{}) {
		l.PerMonitor = d.PerMonitor
	}
	l.PerMonitor = l.PerMonitor.withDefaults()
	return l
}

// OverviewInput selects one page of the owner's monitors and a window.
type OverviewInput struct {
	OwnerID string
	Window  time.Duration // zero → DefaultSummaryWindow
	Limit   int           // zero → MaxMonitors
	Cursor  string        // monitor list cursor
}

// OverviewRow is one monitor's status and window statistics.
// Recent holds at most RecentChecks window records, newest first (canceled
// records included; they are excluded from uptime but are real outcomes).
// IncidentKnown is false when the open-incident lookup did not finish; in
// that case OpenIncident is nil and must not be treated as "no incident".
type OverviewRow struct {
	Monitor       monitor.Monitor
	Summary       MonitorSummary
	Recent        []check.Record
	OpenIncident  *incident.Incident
	IncidentKnown bool
}

// FleetSamples sums eligible samples across the page. Percentiles are never
// combined across monitors; uptime is pooled healthy/eligible over the
// coverage each row actually read (Complete only if every row is complete).
type FleetSamples struct {
	Eligible       int
	Healthy        int
	Unhealthy      int
	Excluded       int
	UptimeRatio    *float64
	Complete       bool
	TruncatedRows  int
	RetentionLimit bool
}

// Overview is the owner-scoped aggregate for one page of monitors.
//
// HasMore is true when NextCursor is set (more pages exist). WholeFleet is
// true only when the request started at the beginning of the owner list and
// HasMore is false — never infer whole-fleet coverage from HasMore alone.
// OpenIncidents counts known open incidents on this page; OpenIncidentsUnknown
// counts rows whose incident lookup did not complete.
type Overview struct {
	Window                time.Duration
	RequestedWindow       check.Window
	CalculatedAt          time.Time
	Retention             time.Duration
	Rows                  []OverviewRow
	Counts                map[check.Status]int
	OpenIncidents         int
	OpenIncidentsUnknown  int
	OpenIncidentsComplete bool
	Fleet                 FleetSamples
	InputCursor           string
	NextCursor            string
	HasMore               bool
	WholeFleet            bool
	Limits                OverviewLimits
}

// GetOverview builds the bounded overview read model.
type GetOverview struct {
	monitors  ports.MonitorRepository
	incidents ports.IncidentRepository
	summary   *GetMonitorSummary
	clock     ports.Clock
	limits    OverviewLimits
}

// NewGetOverview constructs the use case; zero limits use defaults.
func NewGetOverview(monitors ports.MonitorRepository, checks ports.CheckRepository, incidents ports.IncidentRepository, clock ports.Clock, retention time.Duration, limits OverviewLimits) *GetOverview {
	limits = limits.withDefaults()
	if clock == nil {
		clock = systemClock{}
	}
	return &GetOverview{
		monitors:  monitors,
		incidents: incidents,
		summary:   NewGetMonitorSummaryWithLimits(monitors, checks, clock, retention, limits.PerMonitor),
		clock:     clock,
		limits:    limits,
	}
}

// Execute lists one owner page and summarizes each monitor concurrently.
// The whole-request deadline starts before ListByOwner. A monitor whose
// summary does not finish before the deadline is reported as unknown with
// truncatedReason=deadline and no samples. When the summary succeeds but the
// incident lookup does not, the summary is preserved and IncidentKnown=false.
// Hard repository failures (while the deadline context is still live) fail
// the whole request.
func (uc *GetOverview) Execute(ctx context.Context, in OverviewInput) (Overview, error) {
	if err := ctx.Err(); err != nil {
		return Overview{}, err
	}
	window := in.Window
	if window == 0 {
		window = DefaultSummaryWindow
	}
	if !isSupportedWindow(window) {
		return Overview{}, ErrInvalidWindow
	}
	limit := in.Limit
	if limit <= 0 || limit > uc.limits.MaxMonitors {
		limit = uc.limits.MaxMonitors
	}

	dctx, cancel := context.WithTimeout(ctx, uc.limits.Deadline)
	defer cancel()

	page, err := uc.monitors.ListByOwner(dctx, in.OwnerID, limit, in.Cursor)
	if err != nil {
		if dctx.Err() != nil && !errors.Is(err, context.Canceled) {
			// List itself exhausted the budget: empty page with no inventing.
			return Overview{}, fmt.Errorf("overview list monitors: %w", err)
		}
		return Overview{}, err
	}

	now := uc.clock.Now().UTC()
	out := Overview{
		Window:          window,
		RequestedWindow: check.Window{From: now.Add(-window), To: now},
		CalculatedAt:    now,
		Retention:       uc.summary.retention,
		Rows:            make([]OverviewRow, len(page.Items)),
		Counts:          map[check.Status]int{},
		InputCursor:     in.Cursor,
		NextCursor:      page.NextCursor,
		HasMore:         page.NextCursor != "",
		WholeFleet:      in.Cursor == "" && page.NextCursor == "",
		Limits:          uc.limits,
	}

	jobs := make(chan int)
	errs := make([]error, len(page.Items))
	var wg sync.WaitGroup
	for w := 0; w < min(uc.limits.Workers, len(page.Items)); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				out.Rows[i], errs[i] = uc.row(dctx, page.Items[i], window, now)
			}
		}()
	}
	for i := range page.Items {
		jobs <- i
	}
	close(jobs)
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return Overview{}, err
	}
	for i, err := range errs {
		if err == nil {
			continue
		}
		if dctx.Err() != nil {
			out.Rows[i] = deadlineRow(page.Items[i], window, now, uc.summary.retention)
			continue
		}
		return Overview{}, fmt.Errorf("overview monitor %s: %w", page.Items[i].ID, err)
	}

	out.Fleet.Complete = true
	out.OpenIncidentsComplete = true
	for _, r := range out.Rows {
		out.Counts[r.Summary.Status]++
		if !r.IncidentKnown {
			out.OpenIncidentsUnknown++
			out.OpenIncidentsComplete = false
		} else if r.OpenIncident != nil {
			out.OpenIncidents++
		}
		s := r.Summary.Summary
		out.Fleet.Eligible += s.Eligible
		out.Fleet.Healthy += s.Healthy
		out.Fleet.Unhealthy += s.Unhealthy
		out.Fleet.Excluded += s.Excluded
		if !r.Summary.Coverage.Complete {
			out.Fleet.Complete = false
		}
		if r.Summary.Truncated() {
			out.Fleet.TruncatedRows++
		}
		if r.Summary.Coverage.RetentionLimited {
			out.Fleet.RetentionLimit = true
		}
	}
	if out.Fleet.Eligible > 0 {
		ratio := float64(out.Fleet.Healthy) / float64(out.Fleet.Eligible)
		out.Fleet.UptimeRatio = &ratio
	}
	return out, nil
}

func (uc *GetOverview) row(ctx context.Context, m monitor.Monitor, window time.Duration, now time.Time) (OverviewRow, error) {
	sum, records, err := uc.summary.summarize(ctx, m, window, now)
	if err != nil {
		return OverviewRow{}, err
	}
	recent := currentLocationRecords(m, records)
	if len(recent) > uc.limits.RecentChecks {
		recent = recent[:uc.limits.RecentChecks]
	}
	row := OverviewRow{
		Monitor:       m,
		Summary:       sum,
		Recent:        append([]check.Record(nil), recent...),
		IncidentKnown: true,
	}
	open, known, err := uc.currentOpenIncident(ctx, m)
	if err != nil {
		return OverviewRow{}, err
	}
	row.OpenIncident = open
	row.IncidentKnown = known
	return row, nil
}

// currentOpenIncident looks up open incidents for currently configured
// locations only. A missing pointer is known none for that location. Any
// unfinished read marks the row unknown so a null incident is not treated
// as "no incident". When several current locations are open, the oldest
// incident is returned to keep the existing single openIncident field.
func (uc *GetOverview) currentOpenIncident(ctx context.Context, m monitor.Monitor) (*incident.Incident, bool, error) {
	var oldest *incident.Incident
	for _, loc := range m.EffectiveLocations() {
		if err := ctx.Err(); err != nil {
			return oldest, false, nil
		}
		open, err := uc.incidents.GetOpenByMonitor(ctx, incident.LocationScope(m.ID, loc.ID()))
		switch {
		case err == nil:
			if oldest == nil || open.OpenedAt.Before(oldest.OpenedAt) {
				cp := open
				oldest = &cp
			}
		case errors.Is(err, ports.ErrNotFound):
		default:
			// Preserve the successful summary. Treat the incident as unknown
			// rather than inventing "no incident" or discarding samples.
			return oldest, false, nil
		}
	}
	return oldest, true, nil
}

func currentLocationRecords(m monitor.Monitor, records []check.Record) []check.Record {
	allowed := map[string]struct{}{}
	for _, loc := range m.EffectiveLocations() {
		allowed[loc.ID()] = struct{}{}
	}
	out := make([]check.Record, 0, len(records))
	for _, rec := range records {
		loc := rec.LocationID
		if loc == "" {
			loc = "public"
		}
		if _, ok := allowed[loc]; ok {
			out = append(out, rec)
		}
	}
	return out
}

// deadlineRow reports a monitor the request budget could not reach for summary.
// Paused stays paused (configuration, not measurement); otherwise unknown.
// IncidentKnown is false — absence of OpenIncident is not "no open incident".
func deadlineRow(m monitor.Monitor, window time.Duration, now time.Time, retention time.Duration) OverviewRow {
	status := check.StatusUnknown
	if !m.Enabled {
		status = check.StatusPaused
	}
	requested := check.Window{From: now.Add(-window), To: now}
	return OverviewRow{
		Monitor:       m,
		IncidentKnown: false,
		Summary: MonitorSummary{
			MonitorID:        m.ID,
			Status:           status,
			StatusResolution: StatusIncomplete,
			Window:           window,
			RequestedWindow:  requested,
			Coverage:         Coverage{From: now, To: now, TruncatedReason: TruncatedDeadline},
			Summary:          check.Summary{Window: check.Window{From: now, To: now}},
			CalculatedAt:     now,
			Retention:        retention,
		},
	}
}
