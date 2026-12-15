package usecases

import (
	"context"
	"errors"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

var (
	// ErrInvalidTimeRange is returned when from is after to.
	ErrInvalidTimeRange = errors.New("invalid time range")
	// ErrInvalidWindow is returned for unsupported summary windows.
	ErrInvalidWindow = errors.New("invalid summary window")
)

const (
	// DefaultSummaryWindow is used when no window is requested.
	DefaultSummaryWindow = 24 * time.Hour
	// MaxSummarySamples bounds how many checks one summary request reads.
	MaxSummarySamples = 25_000
	// statusLookback is how many recent checks are inspected to find the latest eligible one.
	statusLookback = ports.MaxCheckPageLimit
)

// SupportedSummaryWindows lists the windows accepted by GetMonitorSummary.
var SupportedSummaryWindows = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// checkHistory holds dependencies shared by the history and summary use cases.
type checkHistory struct {
	monitors  ports.MonitorRepository
	checks    ports.CheckRepository
	clock     ports.Clock
	retention time.Duration
}

func newCheckHistory(monitors ports.MonitorRepository, checks ports.CheckRepository, clock ports.Clock, retention time.Duration) checkHistory {
	if clock == nil {
		clock = systemClock{}
	}
	if retention <= 0 {
		retention = 7 * 24 * time.Hour
	}
	return checkHistory{monitors: monitors, checks: checks, clock: clock, retention: retention}
}

// ownedMonitor returns the monitor when it belongs to ownerID; otherwise ErrNotFound
// (identical to an unknown ID so other owners' monitors are not disclosed).
func (h checkHistory) ownedMonitor(ctx context.Context, ownerID, monitorID string) (monitor.Monitor, error) {
	m, err := h.monitors.GetByID(ctx, monitorID)
	if err != nil {
		return monitor.Monitor{}, err
	}
	if m.OwnerID != ownerID {
		return monitor.Monitor{}, ports.ErrNotFound
	}
	return m, nil
}

// ListMonitorChecksInput selects an owner's monitor history page.
// From/To default to [now-retention, now] (UTC).
type ListMonitorChecksInput struct {
	OwnerID   string
	MonitorID string
	From      *time.Time
	To        *time.Time
	Limit     int
	Cursor    string
}

// ListMonitorChecks returns paginated, owner-scoped check history.
type ListMonitorChecks struct{ checkHistory }

// NewListMonitorChecks constructs the use case.
func NewListMonitorChecks(monitors ports.MonitorRepository, checks ports.CheckRepository, clock ports.Clock, retention time.Duration) *ListMonitorChecks {
	return &ListMonitorChecks{newCheckHistory(monitors, checks, clock, retention)}
}

// Execute returns one newest-first page of checks.
func (uc *ListMonitorChecks) Execute(ctx context.Context, in ListMonitorChecksInput) (ports.CheckPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.CheckPage{}, err
	}
	now := uc.clock.Now().UTC()
	to := now
	if in.To != nil {
		to = in.To.UTC()
	}
	from := to.Add(-uc.retention)
	if in.From != nil {
		from = in.From.UTC()
	}
	if from.After(to) {
		return ports.CheckPage{}, ErrInvalidTimeRange
	}
	if _, err := uc.ownedMonitor(ctx, in.OwnerID, in.MonitorID); err != nil {
		return ports.CheckPage{}, err
	}
	return uc.checks.ListPage(ctx, in.MonitorID, ports.CheckQuery{
		From:   from,
		To:     to,
		Limit:  in.Limit,
		Cursor: in.Cursor,
	})
}

// GetMonitorSummaryInput selects an owner's monitor and summary window.
type GetMonitorSummaryInput struct {
	OwnerID   string
	MonitorID string
	Window    time.Duration // zero → DefaultSummaryWindow
}

// MonitorSummary is the current status plus windowed uptime/latency.
type MonitorSummary struct {
	MonitorID    string
	Status       check.Status
	LatestCheck  *check.Record
	Window       time.Duration
	Summary      check.Summary
	Truncated    bool // MaxSummarySamples reached; older samples in the window were not read
	CalculatedAt time.Time
	Retention    time.Duration
}

// GetMonitorSummary computes status, uptime and latency for an owner's monitor.
type GetMonitorSummary struct{ checkHistory }

// NewGetMonitorSummary constructs the use case.
func NewGetMonitorSummary(monitors ports.MonitorRepository, checks ports.CheckRepository, clock ports.Clock, retention time.Duration) *GetMonitorSummary {
	return &GetMonitorSummary{newCheckHistory(monitors, checks, clock, retention)}
}

// Execute reads the window's checks (bounded) and the latest checks for status.
func (uc *GetMonitorSummary) Execute(ctx context.Context, in GetMonitorSummaryInput) (MonitorSummary, error) {
	if err := ctx.Err(); err != nil {
		return MonitorSummary{}, err
	}
	window := in.Window
	if window == 0 {
		window = DefaultSummaryWindow
	}
	if !isSupportedWindow(window) {
		return MonitorSummary{}, ErrInvalidWindow
	}
	m, err := uc.ownedMonitor(ctx, in.OwnerID, in.MonitorID)
	if err != nil {
		return MonitorSummary{}, err
	}

	now := uc.clock.Now().UTC()
	w := check.Window{From: now.Add(-window), To: now}

	recent, err := uc.checks.ListPage(ctx, m.ID, ports.CheckQuery{
		From:  now.Add(-uc.retention),
		To:    now,
		Limit: statusLookback,
	})
	if err != nil {
		return MonitorSummary{}, err
	}
	status, latest := check.CurrentStatus(m.Enabled, recent.Items)

	records, truncated, err := uc.readWindow(ctx, m.ID, w)
	if err != nil {
		return MonitorSummary{}, err
	}

	return MonitorSummary{
		MonitorID:    m.ID,
		Status:       status,
		LatestCheck:  latest,
		Window:       window,
		Summary:      check.Summarize(records, w),
		Truncated:    truncated,
		CalculatedAt: now,
		Retention:    uc.retention,
	}, nil
}

func (uc *GetMonitorSummary) readWindow(ctx context.Context, monitorID string, w check.Window) ([]check.Record, bool, error) {
	records := make([]check.Record, 0, ports.MaxCheckPageLimit)
	cursor := ""
	for {
		page, err := uc.checks.ListPage(ctx, monitorID, ports.CheckQuery{
			From:   w.From,
			To:     w.To,
			Limit:  ports.MaxCheckPageLimit,
			Cursor: cursor,
		})
		if err != nil {
			return nil, false, err
		}
		records = append(records, page.Items...)
		if page.NextCursor == "" {
			return records, false, nil
		}
		if len(records) >= MaxSummarySamples {
			return records[:MaxSummarySamples], true, nil
		}
		cursor = page.NextCursor
	}
}

func isSupportedWindow(d time.Duration) bool {
	for _, w := range SupportedSummaryWindows {
		if d == w {
			return true
		}
	}
	return false
}
