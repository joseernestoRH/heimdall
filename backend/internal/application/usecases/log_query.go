package usecases

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
)

var (
	// ErrLogInvalid rejects a request outside the documented bounds.
	ErrLogInvalid = errors.New("invalid log query")
	// ErrLogBusy means the owner already has the maximum queries in flight.
	ErrLogBusy = errors.New("too many log queries in flight")
	// ErrLogTooBroad means the selection exceeds the scan limit.
	ErrLogTooBroad = errors.New("log query too broad")
)

const (
	logMinWindow = time.Minute
	logMaxWindow = 24 * time.Hour
	logMaxID     = 64
)

// LogLimits bound one query. Zero values keep the current value.
type LogLimits struct {
	Timeout  time.Duration
	InFlight int
	MaxScan  int
	Page     int
}

// LogQuery searches owner logs inside a bounded window.
type LogQuery struct {
	store  ports.LogStore
	limits LogLimits
	gate   *QueryGate
}

// NewLogQuery constructs the query use case with the local limits.
func NewLogQuery(store ports.LogStore) *LogQuery {
	return &LogQuery{store: store, gate: NewQueryGate(), limits: LogLimits{
		Timeout: 5 * time.Second, InFlight: 4, MaxScan: 500_000, Page: 50,
	}}
}

// WithGate shares the APM in-flight slot.
func (uc *LogQuery) WithGate(gate *QueryGate) *LogQuery {
	if gate != nil {
		uc.gate = gate
	}
	return uc
}

// WithLimits overrides the positive fields.
func (uc *LogQuery) WithLimits(l LogLimits) *LogQuery {
	if l.Timeout > 0 {
		uc.limits.Timeout = l.Timeout
	}
	if l.InFlight > 0 {
		uc.limits.InFlight = l.InFlight
		uc.gate.setLimit(l.InFlight)
	}
	if l.MaxScan > 0 {
		uc.limits.MaxScan = l.MaxScan
	}
	if l.Page > 0 {
		uc.limits.Page = l.Page
	}
	return uc
}

// LogRange is the queried window [From, To].
type LogRange struct {
	From time.Time
	To   time.Time
}

// LogSearchRequest selects one page of owner logs.
type LogSearchRequest struct {
	Range       LogRange
	Service     string
	Namespace   string
	Environment string
	Severity    string
	TraceID     string
	SpanID      string
	Query       string
	Cursor      string
}

// LogHit is one stored log after identity and display mapping.
type LogHit struct {
	ID             string
	Timestamp      time.Time
	Severity       string
	SeverityNumber int32
	Service        string
	Namespace      string
	Environment    string
	Body           string
	Attributes     map[string]string
	TraceID        string
	SpanID         string
	TruncatedBody  bool
}

// LogPage is one search page.
type LogPage struct {
	Items      []LogHit
	NextCursor string
}

// Search returns one page of matching owner logs.
func (uc *LogQuery) Search(ctx context.Context, ownerID string, req LogSearchRequest) (LogPage, error) {
	if err := validateLogSearch(ownerID, req); err != nil {
		return LogPage{}, err
	}
	filters := telemetry.LogFilterKey(req.Service, req.Namespace, req.Environment, req.Severity, req.TraceID, req.SpanID, req.Query)
	lastAt, lastID, err := telemetry.DecodeLogCursor(ownerID, req.Cursor, req.Range.From, req.Range.To, filters)
	if err != nil {
		return LogPage{}, ErrLogInvalid
	}
	ctx, done, err := uc.begin(ctx, ownerID)
	if err != nil {
		return LogPage{}, err
	}
	defer done()

	if req.TraceID != "" {
		ok, err := uc.store.HasTrace(ctx, ownerID, req.TraceID)
		if err != nil {
			return LogPage{}, fmt.Errorf("find log trace: %w", err)
		}
		if !ok {
			return LogPage{}, ports.ErrNotFound
		}
	}

	count, err := uc.store.CountLogs(ctx, ownerID, req.Range.From, req.Range.To)
	if err != nil {
		return LogPage{}, fmt.Errorf("count logs: %w", err)
	}
	if count > uc.limits.MaxScan {
		return LogPage{}, ErrLogTooBroad
	}

	severity := ""
	if req.Severity != "" {
		severity = telemetry.DisplaySeverity(req.Severity, 0)
	}
	seen := map[string]struct{}{}
	kept := make([]LogHit, 0, uc.limits.Page+1)
	scanned := 0
	err = uc.store.ScanLogs(ctx, ownerID, req.Range.From, req.Range.To, func(rec ports.Record) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if scanned++; scanned > uc.limits.MaxScan {
			return ErrLogTooBroad
		}
		if rec.Signal != "log" {
			return nil
		}
		if req.Service != "" && rec.ServiceName != req.Service {
			return nil
		}
		if req.Namespace != "" && rec.ServiceNamespace != req.Namespace {
			return nil
		}
		if req.Environment != "" && rec.Environment != req.Environment {
			return nil
		}
		display := telemetry.DisplaySeverity(rec.SeverityText, rec.SeverityNumber)
		if severity != "" && display != severity {
			return nil
		}
		if req.TraceID != "" && rec.TraceID != req.TraceID {
			return nil
		}
		if req.SpanID != "" && rec.SpanID != req.SpanID {
			return nil
		}
		if !telemetry.LogMatchesText(rec.Body, rec.Attributes, req.Query) {
			return nil
		}
		id := telemetry.LogIdentity(telemetry.LogKey{
			OwnerID: rec.OwnerID, Timestamp: rec.Timestamp, Namespace: rec.ServiceNamespace, Service: rec.ServiceName,
			Environment: rec.Environment, Body: rec.Body, Attributes: rec.Attributes, TraceID: rec.TraceID, SpanID: rec.SpanID,
			Severity: display, SeverityNumber: rec.SeverityNumber,
		})
		if _, exists := seen[id]; exists {
			return nil
		}
		seen[id] = struct{}{}
		if !telemetry.AfterLogCursor(rec.Timestamp, id, lastAt, lastID) {
			return nil
		}
		kept = append(kept, LogHit{
			ID: id, Timestamp: rec.Timestamp, Severity: display, SeverityNumber: rec.SeverityNumber,
			Service: rec.ServiceName, Namespace: rec.ServiceNamespace, Environment: rec.Environment,
			Body: rec.Body, Attributes: rec.Attributes, TraceID: rec.TraceID, SpanID: rec.SpanID, TruncatedBody: rec.BodyTruncated,
		})
		slices.SortFunc(kept, func(a, b LogHit) int {
			return telemetry.CompareLogs(a.Timestamp, a.ID, b.Timestamp, b.ID)
		})
		if len(kept) > uc.limits.Page+1 {
			kept = kept[:uc.limits.Page+1]
		}
		return nil
	})
	if err != nil {
		return LogPage{}, err
	}
	if err := ctx.Err(); err != nil {
		return LogPage{}, err
	}

	out := LogPage{Items: kept}
	if len(kept) > uc.limits.Page {
		out.Items = kept[:uc.limits.Page]
		last := out.Items[len(out.Items)-1]
		out.NextCursor = telemetry.EncodeLogCursor(ownerID, req.Range.From, req.Range.To, filters, last.Timestamp, last.ID)
	}
	if err := ctx.Err(); err != nil {
		return LogPage{}, err
	}
	return out, nil
}

func (uc *LogQuery) begin(ctx context.Context, ownerID string) (context.Context, func(), error) {
	if !uc.gate.acquire(ownerID) {
		return nil, nil, ErrLogBusy
	}
	ctx, cancel := context.WithTimeout(ctx, uc.limits.Timeout)
	return ctx, func() {
		cancel()
		uc.gate.release(ownerID)
	}, nil
}

func validateLogSearch(ownerID string, req LogSearchRequest) error {
	length := req.Range.To.Sub(req.Range.From)
	if strings.TrimSpace(ownerID) == "" || req.Range.From.IsZero() || length < logMinWindow || length > logMaxWindow ||
		req.Range.From.Year() < 2000 || req.Range.To.Year() > 2200 {
		return ErrLogInvalid
	}
	for _, text := range []string{req.Service, req.Namespace, req.Environment, req.Severity, req.TraceID, req.SpanID, req.Query, req.Cursor} {
		if text == req.Cursor {
			if len(text) > telemetry.MaxLogCursorBytes || !utf8.ValidString(text) || strings.ContainsFunc(text, unicode.IsControl) {
				return ErrLogInvalid
			}
			continue
		}
		if !telemetry.ValidLogText(text) {
			return ErrLogInvalid
		}
	}
	if req.TraceID != "" && len(req.TraceID) > logMaxID || req.SpanID != "" && len(req.SpanID) > logMaxID {
		return ErrLogInvalid
	}
	return nil
}
