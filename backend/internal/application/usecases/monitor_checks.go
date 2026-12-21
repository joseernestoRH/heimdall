package usecases

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/checkcursor"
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
	// MaxSummarySamples bounds how many checks one summary aggregates.
	MaxSummarySamples = 25_000
)

// SupportedSummaryWindows lists the windows accepted by GetMonitorSummary.
var SupportedSummaryWindows = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// HistoryLimits bounds the work of one summary request. Page and record
// limits are checked before every repository call, so empty pages count
// toward the page limit. Record limits count stored items read (CheckPage.Scanned)
// and may be exceeded by at most one page.
type HistoryLimits struct {
	StatusMaxPages   int
	StatusMaxRecords int
	StatusTimeout    time.Duration

	SummaryMaxSamples int
	SummaryMaxPages   int
	SummaryMaxRecords int
	SummaryTimeout    time.Duration
}

// DefaultHistoryLimits returns the production defaults.
func DefaultHistoryLimits() HistoryLimits {
	return HistoryLimits{
		StatusMaxPages:    20,
		StatusMaxRecords:  2_000,
		StatusTimeout:     2 * time.Second,
		SummaryMaxSamples: MaxSummarySamples,
		SummaryMaxPages:   400,
		SummaryMaxRecords: 40_000,
		SummaryTimeout:    5 * time.Second,
	}
}

func (l HistoryLimits) withDefaults() HistoryLimits {
	d := DefaultHistoryLimits()
	if l.StatusMaxPages <= 0 {
		l.StatusMaxPages = d.StatusMaxPages
	}
	if l.StatusMaxRecords <= 0 {
		l.StatusMaxRecords = d.StatusMaxRecords
	}
	if l.StatusTimeout <= 0 {
		l.StatusTimeout = d.StatusTimeout
	}
	if l.SummaryMaxSamples <= 0 {
		l.SummaryMaxSamples = d.SummaryMaxSamples
	}
	if l.SummaryMaxPages <= 0 {
		l.SummaryMaxPages = d.SummaryMaxPages
	}
	if l.SummaryMaxRecords <= 0 {
		l.SummaryMaxRecords = d.SummaryMaxRecords
	}
	if l.SummaryTimeout <= 0 {
		l.SummaryTimeout = d.SummaryTimeout
	}
	return l
}

// TruncationReason explains why a bounded history read stopped early.
type TruncationReason string

const (
	TruncatedSampleLimit          TruncationReason = "sample_limit"
	TruncatedPageLimit            TruncationReason = "page_limit"
	TruncatedReadLimit            TruncationReason = "read_limit"
	TruncatedDeadline             TruncationReason = "deadline"
	TruncatedNonProgressingCursor TruncationReason = "non_progressing_cursor"
)

// StatusResolution states how confidently the current status was derived.
type StatusResolution string

const (
	// StatusResolved: an eligible check or explicit missing observation was found.
	StatusResolved StatusResolution = "resolved"
	// StatusNoEligibleChecks: retained history was fully searched; neither was found.
	StatusNoEligibleChecks StatusResolution = "no_eligible_checks"
	// StatusIncomplete: the bounded search stopped before either outcome.
	StatusIncomplete StatusResolution = "incomplete"
)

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
// Without a cursor, From/To default to [To-retention, now] (UTC). With a
// cursor, omitted From/To are taken from the cursor so later pages keep the
// original boundaries even as the clock advances; explicit values must match.
type ListMonitorChecksInput struct {
	OwnerID    string
	MonitorID  string
	From       *time.Time
	To         *time.Time
	Limit      int
	Cursor     string
	LocationID string
}

// ListMonitorChecks returns paginated, owner-scoped check history.
type ListMonitorChecks struct{ checkHistory }

// NewListMonitorChecks constructs the use case.
func NewListMonitorChecks(monitors ports.MonitorRepository, checks ports.CheckRepository, clock ports.Clock, retention time.Duration) *ListMonitorChecks {
	return &ListMonitorChecks{newCheckHistory(monitors, checks, clock, retention)}
}

// Execute returns one newest-first page of checks. Ownership is verified
// before the cursor is interpreted; the cursor never grants access.
func (uc *ListMonitorChecks) Execute(ctx context.Context, in ListMonitorChecksInput) (ports.CheckPage, error) {
	if err := ctx.Err(); err != nil {
		return ports.CheckPage{}, err
	}
	if _, err := uc.ownedMonitor(ctx, in.OwnerID, in.MonitorID); err != nil {
		return ports.CheckPage{}, err
	}
	var from, to time.Time
	if in.Cursor != "" {
		c, err := checkcursor.Decode(in.Cursor)
		if err != nil || c.MonitorID != in.MonitorID {
			return ports.CheckPage{}, ports.ErrInvalidCursor
		}
		from, to = c.From, c.To
	} else {
		to = uc.clock.Now().UTC()
		if in.To != nil {
			to = in.To.UTC()
		}
		from = to.Add(-uc.retention)
	}
	if in.To != nil {
		to = in.To.UTC()
	}
	if in.From != nil {
		from = in.From.UTC()
	}
	if from.After(to) {
		return ports.CheckPage{}, ErrInvalidTimeRange
	}
	return uc.checks.ListPage(ctx, in.MonitorID, ports.CheckQuery{
		From:       from,
		To:         to,
		Limit:      in.Limit,
		Cursor:     in.Cursor,
		LocationID: strings.TrimSpace(in.LocationID),
	})
}

// GetMonitorSummaryInput selects an owner's monitor and summary window.
type GetMonitorSummaryInput struct {
	OwnerID   string
	MonitorID string
	Window    time.Duration // zero → DefaultSummaryWindow
}

// Coverage describes the interval actually aggregated by a summary.
//
// From/To bound the samples included. Complete is true only when the whole
// requested window was read: no budget was hit and retention covers it.
// When RetentionLimited, From is clamped to now-retention. When truncated,
// From is the ScheduledAt of the oldest consumed position, so statistics
// describe [From, To] only — never the full requested window.
type Coverage struct {
	From             time.Time
	To               time.Time
	Complete         bool
	RetentionLimited bool
	TruncatedReason  TruncationReason // empty when not truncated
	PagesRead        int
	RecordsRead      int
}

// MonitorSummary is the current status plus windowed uptime/latency.
type MonitorSummary struct {
	MonitorID        string
	Status           check.Status
	StatusResolution StatusResolution
	LatestCheck      *check.Record
	Window           time.Duration
	RequestedWindow  check.Window
	Coverage         Coverage
	Summary          check.Summary // computed over Coverage.From..Coverage.To
	CalculatedAt     time.Time
	Retention        time.Duration
	Locations        []LocationSummary
}

// LocationSummary is an independent per-location view. It is never averaged
// across locations.
type LocationSummary struct {
	LocationID       string
	Status           check.Status
	StatusResolution StatusResolution
	LatestCheck      *check.Record
	Coverage         Coverage
	Summary          check.Summary
}

// Truncated reports whether a processing budget stopped the summary read.
func (s MonitorSummary) Truncated() bool { return s.Coverage.TruncatedReason != "" }

// GetMonitorSummary computes status, uptime and latency for an owner's monitor.
type GetMonitorSummary struct {
	checkHistory
	limits HistoryLimits
}

// NewGetMonitorSummary constructs the use case with DefaultHistoryLimits.
func NewGetMonitorSummary(monitors ports.MonitorRepository, checks ports.CheckRepository, clock ports.Clock, retention time.Duration) *GetMonitorSummary {
	return NewGetMonitorSummaryWithLimits(monitors, checks, clock, retention, DefaultHistoryLimits())
}

// NewGetMonitorSummaryWithLimits constructs the use case; zero limits use defaults.
func NewGetMonitorSummaryWithLimits(monitors ports.MonitorRepository, checks ports.CheckRepository, clock ports.Clock, retention time.Duration, limits HistoryLimits) *GetMonitorSummary {
	return &GetMonitorSummary{
		checkHistory: newCheckHistory(monitors, checks, clock, retention),
		limits:       limits.withDefaults(),
	}
}

// Execute resolves the current status and aggregates the window, each under
// its own page, read-work and time budget. Parent-context cancellation is
// returned as an error; budget exhaustion is reported in the result.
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
	sum, _, err := uc.summarize(ctx, m, window, uc.clock.Now().UTC())
	return sum, err
}

// summarize computes the summary of an already-authorized monitor and also
// returns the window records read (newest first) for callers that render
// recent samples.
func (uc *GetMonitorSummary) summarize(ctx context.Context, m monitor.Monitor, window time.Duration, now time.Time) (MonitorSummary, []check.Record, error) {
	retainedFrom := now.Add(-uc.retention)

	latest, resolution, err := uc.resolveStatus(ctx, m.ID, retainedFrom, now)
	if err != nil {
		return MonitorSummary{}, nil, err
	}

	requested := check.Window{From: now.Add(-window), To: now}
	records, coverage, err := uc.readWindow(ctx, m.ID, requested, retainedFrom)
	if err != nil {
		return MonitorSummary{}, nil, err
	}

	sum := MonitorSummary{
		MonitorID:        m.ID,
		Status:           check.ResolveStatus(m.Enabled, latest, resolution == StatusNoEligibleChecks),
		StatusResolution: resolution,
		LatestCheck:      latest,
		Window:           window,
		RequestedWindow:  requested,
		Coverage:         coverage,
		Summary:          check.Summarize(records, check.Window{From: coverage.From, To: coverage.To}),
		CalculatedAt:     now,
		Retention:        uc.retention,
	}
	locs := m.EffectiveLocations()
	if len(locs) > 1 {
		sum.Locations = make([]LocationSummary, 0, len(locs))
		statuses := map[check.Status]struct{}{}
		for _, loc := range locs {
			part := summarizeLocation(m, loc.ID(), records, coverage, now, uc.retention)
			sum.Locations = append(sum.Locations, part)
			statuses[part.Status] = struct{}{}
		}
		// Independent locations: never average uptime or percentiles.
		sum.Summary = check.Summary{}
		sum.LatestCheck = nil
		if !m.Enabled {
			sum.Status = check.StatusPaused
		} else if len(statuses) == 1 {
			for st := range statuses {
				sum.Status = st
			}
		} else {
			sum.Status = check.StatusUnknown
			sum.StatusResolution = StatusResolved
		}
	} else if len(locs) == 1 {
		sum.Locations = []LocationSummary{summarizeLocation(m, locs[0].ID(), records, coverage, now, uc.retention)}
	}
	return sum, records, nil
}

func locationOf(rec check.Record) string {
	if rec.LocationID == "" {
		return "public"
	}
	return rec.LocationID
}

func summarizeLocation(m monitor.Monitor, locationID string, records []check.Record, coverage Coverage, now time.Time, retention time.Duration) LocationSummary {
	filtered := make([]check.Record, 0, len(records))
	var latest *check.Record
	for i := range records {
		if locationOf(records[i]) != locationID {
			continue
		}
		filtered = append(filtered, records[i])
		if latest == nil && (check.IsEligible(records[i]) || records[i].Outcome == check.OutcomeUnknown) {
			latest = &filtered[len(filtered)-1]
		}
	}
	res := StatusNoEligibleChecks
	if latest != nil {
		res = StatusResolved
	} else if coverage.TruncatedReason != "" {
		res = StatusIncomplete
	}
	_ = now
	_ = retention
	return LocationSummary{
		LocationID:       locationID,
		Status:           check.ResolveStatus(m.Enabled, latest, res == StatusNoEligibleChecks),
		StatusResolution: res,
		LatestCheck:      latest,
		Coverage:         coverage,
		Summary:          check.Summarize(filtered, check.Window{From: coverage.From, To: coverage.To}),
	}
}

// resolveStatus skips canceled probes and empty pages. An explicit gap stops
// the search so older health evidence cannot mask a missing observation.
func (uc *GetMonitorSummary) resolveStatus(ctx context.Context, monitorID string, from, to time.Time) (*check.Record, StatusResolution, error) {
	var latest *check.Record
	res, err := scanChecks(ctx, uc.checks, monitorID,
		ports.CheckQuery{From: from, To: to, ConsistentRead: true},
		scanBudget{maxPages: uc.limits.StatusMaxPages, maxRecords: uc.limits.StatusMaxRecords, timeout: uc.limits.StatusTimeout},
		func(r check.Record) bool {
			if check.IsEligible(r) || r.Outcome == check.OutcomeUnknown {
				latest = &r
				return true
			}
			return false
		})
	switch {
	case err != nil:
		return nil, "", err
	case latest != nil:
		return latest, StatusResolved, nil
	case res.exhausted:
		return nil, StatusNoEligibleChecks, nil
	default:
		return nil, StatusIncomplete, nil
	}
}

func (uc *GetMonitorSummary) readWindow(ctx context.Context, monitorID string, requested check.Window, retainedFrom time.Time) ([]check.Record, Coverage, error) {
	cov := Coverage{From: requested.From, To: requested.To}
	if requested.From.Before(retainedFrom) {
		cov.From = retainedFrom
		cov.RetentionLimited = true
	}
	records := make([]check.Record, 0, ports.MaxCheckPageLimit)
	maxSamples := uc.limits.SummaryMaxSamples
	res, err := scanChecks(ctx, uc.checks, monitorID,
		ports.CheckQuery{From: cov.From, To: cov.To},
		scanBudget{maxPages: uc.limits.SummaryMaxPages, maxRecords: uc.limits.SummaryMaxRecords, timeout: uc.limits.SummaryTimeout},
		func(r check.Record) bool {
			records = append(records, r)
			return len(records) >= maxSamples
		})
	if err != nil {
		return nil, Coverage{}, err
	}
	cov.PagesRead, cov.RecordsRead = res.pages, res.scanned
	switch {
	case res.exhausted:
	case res.stopped && !res.more:
	case res.stopped:
		cov.TruncatedReason = TruncatedSampleLimit
	default:
		cov.TruncatedReason = res.reason
	}
	if cov.TruncatedReason != "" {
		cov.From = cov.To
		if res.lastSK != "" {
			if at, err := checkcursor.SortKeyTime(res.lastSK); err == nil {
				cov.From = at
			}
		}
	}
	cov.Complete = cov.TruncatedReason == "" && !cov.RetentionLimited
	return records, cov, nil
}

type scanBudget struct {
	maxPages   int
	maxRecords int
	timeout    time.Duration
}

type scanResult struct {
	pages     int
	scanned   int
	exhausted bool // reached the end of the range (no further cursor)
	stopped   bool // visit requested a stop
	more      bool // when stopped: unconsumed items or pages remained
	reason    TruncationReason
	lastSK    string // sort key of the oldest consumed position
}

// scanChecks pages newest-first through q under budget, calling visit for each
// record until it returns true. Every ListPage call (including empty pages)
// counts toward maxPages. Continuation cursors must strictly advance; a
// repeated or backwards cursor stops the scan as non-progressing. If the
// parent context is canceled its error is returned; if only the budget
// deadline expired the scan stops with TruncatedDeadline.
func scanChecks(parent context.Context, repo ports.CheckRepository, monitorID string, q ports.CheckQuery, b scanBudget, visit func(check.Record) bool) (scanResult, error) {
	ctx, cancel := context.WithTimeout(parent, b.timeout)
	defer cancel()

	var res scanResult
	prevCursorSK := ""
	q.Limit = ports.MaxCheckPageLimit
	q.Cursor = ""
	for {
		if err := parent.Err(); err != nil {
			return res, err
		}
		switch {
		case res.pages >= b.maxPages:
			res.reason = TruncatedPageLimit
			return res, nil
		case res.scanned >= b.maxRecords:
			res.reason = TruncatedReadLimit
			return res, nil
		case ctx.Err() != nil:
			res.reason = TruncatedDeadline
			return res, nil
		}

		page, err := repo.ListPage(ctx, monitorID, q)
		if err != nil {
			if perr := parent.Err(); perr != nil {
				return res, perr
			}
			if ctx.Err() != nil && errors.Is(err, context.DeadlineExceeded) {
				res.reason = TruncatedDeadline
				return res, nil
			}
			return res, err
		}
		res.pages++
		res.scanned += max(page.Scanned, len(page.Items))

		for i, r := range page.Items {
			res.lastSK = checkcursor.SortKey(r.ScheduledAt, r.ID)
			if visit(r) {
				res.stopped = true
				res.more = i < len(page.Items)-1 || page.NextCursor != ""
				return res, nil
			}
		}
		if page.NextCursor == "" {
			res.exhausted = true
			return res, nil
		}
		c, err := checkcursor.Decode(page.NextCursor)
		if err != nil || !c.Matches(monitorID, q.From, q.To, false) {
			return res, fmt.Errorf("check repository returned an invalid continuation cursor")
		}
		// The cursor must move strictly past the previous one and never back
		// above records already consumed from this page.
		if (prevCursorSK != "" && c.SortKey >= prevCursorSK) ||
			(len(page.Items) > 0 && c.SortKey > res.lastSK) {
			res.reason = TruncatedNonProgressingCursor
			return res, nil
		}
		res.lastSK, prevCursorSK = c.SortKey, c.SortKey
		q.Cursor = page.NextCursor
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
