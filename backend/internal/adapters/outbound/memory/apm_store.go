package memory

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
)

var _ ports.APMStore = (*TelemetryRepository)(nil)

var errOwnerRequired = errors.New("telemetry owner required")

func recordService(rec ports.Record) apm.Service {
	return apm.Service{Namespace: rec.ServiceNamespace, Name: rec.ServiceName, Environment: rec.Environment}
}

func compareServices(a, b apm.Service) int {
	if c := strings.Compare(a.Namespace, b.Namespace); c != 0 {
		return c
	}
	if c := strings.Compare(a.Name, b.Name); c != 0 {
		return c
	}
	return strings.Compare(a.Environment, b.Environment)
}

func within(at, from, to time.Time) bool { return !at.Before(from) && !at.After(to) }

// match copies the owner records that keep accepts, holding the lock only while
// copying so queries do not block ingest while they compute.
func (r *TelemetryRepository) match(ctx context.Context, ownerID string, keep func(ports.Record) bool) ([]ports.Record, error) {
	if ownerID == "" {
		return nil, errOwnerRequired
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []ports.Record
	for _, rec := range r.records {
		if rec.OwnerID == ownerID && keep(rec) {
			out = append(out, rec)
		}
	}
	return out, nil
}

// ListServices returns services with any record in the range.
func (r *TelemetryRepository) ListServices(ctx context.Context, ownerID string, from, to time.Time, after apm.Service, limit int) ([]apm.Service, error) {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return !classified(rec) && rec.ServiceName != "" && listable(recordService(rec)) && within(rec.Timestamp, from, to) && compareServices(recordService(rec), after) > 0
	})
	if err != nil {
		return nil, err
	}
	out := make([]apm.Service, 0, len(records))
	for _, rec := range records {
		out = append(out, recordService(rec))
	}
	slices.SortFunc(out, compareServices)
	out = slices.Compact(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// CountUnidentified counts stored records of the owner with an empty service name.
func (r *TelemetryRepository) CountUnidentified(ctx context.Context, ownerID string, from, to time.Time) (int, error) {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return !classified(rec) && rec.ServiceName == "" && within(rec.Timestamp, from, to)
	})
	return len(records), err
}

func listable(s apm.Service) bool {
	return len(s.Name) <= apm.MaxIdentityBytes && len(s.Namespace) <= apm.MaxIdentityBytes && len(s.Environment) <= apm.MaxIdentityBytes
}

// ServiceExists reports whether the owner has any record of the service.
func (r *TelemetryRepository) ServiceExists(ctx context.Context, ownerID string, service apm.Service) (bool, error) {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool { return !classified(rec) && recordService(rec) == service })
	return len(records) > 0, err
}

func (r *TelemetryRepository) metricRecords(ctx context.Context, ownerID string, filter ports.APMFilter, types ...string) ([]ports.Record, error) {
	return r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.Signal == "metric" && rec.Metric != nil && rec.Metric.SeriesID != "" &&
			slices.Contains(types, rec.Metric.Type) && slices.Contains(filter.Metrics, rec.Body) &&
			slices.Contains(filter.Services, recordService(rec)) && within(rec.Timestamp, filter.From, filter.To)
	})
}

// MetricSeries describes the series matched by the filter.
func (r *TelemetryRepository) MetricSeries(ctx context.Context, ownerID string, filter ports.APMFilter, limit int) ([]apm.Series, error) {
	records, err := r.metricRecords(ctx, ownerID, filter, apm.TypeHistogram, apm.TypeExponentialHistogram, apm.TypeSummary)
	if err != nil {
		return nil, err
	}
	index := map[string]int{}
	var out []apm.Series
	for _, rec := range records {
		i, ok := index[rec.Metric.SeriesID]
		if !ok {
			i = len(out)
			index[rec.Metric.SeriesID] = i
			out = append(out, apm.Series{
				ID: rec.Metric.SeriesID, SourceID: rec.Metric.SourceID, Service: recordService(rec), Metric: rec.Body,
				Type: rec.Metric.Type, Unit: rec.Metric.Unit, Attributes: rec.Attributes,
			})
		}
		out[i].Points++
		if rec.Timestamp.After(out[i].Latest) {
			out[i].Latest = rec.Timestamp
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// SeriesCounts returns the number of series of each service in the filter.
func (r *TelemetryRepository) SeriesCounts(ctx context.Context, ownerID string, filter ports.APMFilter) (map[apm.Service]int, error) {
	records, err := r.metricRecords(ctx, ownerID, filter, apm.TypeHistogram, apm.TypeExponentialHistogram, apm.TypeSummary)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	out := map[apm.Service]int{}
	for _, rec := range records {
		if seen[rec.Metric.SeriesID] {
			continue
		}
		seen[rec.Metric.SeriesID] = true
		out[recordService(rec)]++
	}
	return out, nil
}

// ScanPoints visits histogram points ordered by series, start time and time.
func (r *TelemetryRepository) ScanPoints(ctx context.Context, ownerID string, filter ports.APMFilter, visit func(apm.Point) error) error {
	records, err := r.metricRecords(ctx, ownerID, filter, apm.TypeHistogram)
	if err != nil {
		return err
	}
	sort.SliceStable(records, func(i, j int) bool {
		a, b := records[i], records[j]
		if a.Metric.SeriesID != b.Metric.SeriesID {
			return a.Metric.SeriesID < b.Metric.SeriesID
		}
		if !a.Metric.StartTime.Equal(b.Metric.StartTime) {
			return a.Metric.StartTime.Before(b.Metric.StartTime)
		}
		return a.Timestamp.Before(b.Timestamp)
	})
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		m := rec.Metric
		if err := visit(apm.Point{
			SeriesID: m.SeriesID, Start: m.StartTime, Time: rec.Timestamp, Temporality: m.Temporality,
			Count: m.Count, Bounds: m.Bounds, Counts: m.Counts, State: m.State,
		}); err != nil {
			return err
		}
	}
	return nil
}

func toSpan(rec ports.Record) apm.Span {
	span := apm.Span{
		TraceID: rec.TraceID, SpanID: rec.SpanID, Service: recordService(rec), Name: rec.Body,
		Start: rec.Timestamp, Sanitized: rec.Sanitized, Status: apm.SpanUnset,
	}
	if data := rec.Span; data != nil {
		span.ParentID, span.Kind, span.Status, span.End = data.ParentID, data.Kind, data.Status, data.End
	}
	return span
}

// ScanServerSpans visits the matching server spans.
func (r *TelemetryRepository) ScanServerSpans(ctx context.Context, ownerID string, filter ports.SpanFilter, visit func(apm.Span) error) error {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.Signal == "span" && rec.TraceID != "" && rec.SpanID != "" && rec.Span != nil && rec.Span.Kind == apm.KindServer &&
			recordService(rec) == filter.Service && within(rec.Timestamp, filter.From, filter.To)
	})
	if err != nil {
		return err
	}
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		span := toSpan(rec)
		span.Attributes = map[string]string{}
		for _, key := range apm.SpanEndpointKeys() {
			if value, ok := rec.Attributes[key]; ok {
				span.Attributes[key] = value
			}
		}
		if err := visit(span); err != nil {
			return err
		}
	}
	return nil
}

// TraceSpans returns the spans of one trace, one per span id.
func (r *TelemetryRepository) TraceSpans(ctx context.Context, ownerID, traceID string, limit int) ([]apm.Span, error) {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.Signal == "span" && rec.TraceID == traceID
	})
	if err != nil {
		return nil, err
	}
	spans := make([]apm.Span, 0, len(records))
	for _, rec := range records {
		spans = append(spans, toSpan(rec))
	}
	slices.SortStableFunc(spans, func(a, b apm.Span) int {
		return cmp.Or(a.Start.Compare(b.Start), strings.Compare(a.SpanID, b.SpanID), b.End.Compare(a.End), strings.Compare(a.Name, b.Name))
	})
	seen := map[string]bool{}
	var out []apm.Span
	for _, span := range spans {
		if len(out) >= limit {
			break
		}
		if !seen[span.SpanID] {
			seen[span.SpanID] = true
			out = append(out, span)
		}
	}
	return out, nil
}

// TraceRows returns stored span rows of one trace, including retries.
func (r *TelemetryRepository) TraceRows(ctx context.Context, ownerID, traceID string, limit int) ([]apm.Span, error) {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.Signal == "span" && rec.TraceID == traceID && rec.SpanID != ""
	})
	if err != nil {
		return nil, err
	}
	spans := make([]apm.Span, 0, len(records))
	for _, rec := range records {
		spans = append(spans, enrich(toSpan(rec), rec.Attributes))
	}
	slices.SortStableFunc(spans, func(a, b apm.Span) int {
		return cmp.Or(a.Start.Compare(b.Start), strings.Compare(a.SpanID, b.SpanID), b.End.Compare(a.End), strings.Compare(a.Name, b.Name))
	})
	if len(spans) > limit {
		spans = spans[:limit]
	}
	return spans, nil
}

// ScanTraceSpans visits the owner span rows in the window.
func (r *TelemetryRepository) ScanTraceSpans(ctx context.Context, ownerID string, filter ports.TraceScanFilter, visit func(apm.Span) error) error {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		if rec.Signal != "span" || rec.TraceID == "" || rec.SpanID == "" || !within(rec.Timestamp, filter.From, filter.To) {
			return false
		}
		if filter.TraceID != "" && rec.TraceID != filter.TraceID {
			return false
		}
		return filter.AnyService || recordService(rec) == filter.Service
	})
	if err != nil {
		return err
	}
	slices.SortStableFunc(records, func(a, b ports.Record) int {
		return cmp.Or(a.Timestamp.Compare(b.Timestamp), strings.Compare(a.TraceID, b.TraceID), strings.Compare(a.SpanID, b.SpanID))
	})
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(enrich(toSpan(rec), rec.Attributes)); err != nil {
			return err
		}
	}
	return nil
}

func enrich(span apm.Span, attrs map[string]string) apm.Span {
	span.Attributes = selectedAttributes(attrs, apm.EnrichmentKeys())
	return span
}

// scanSpans visits the owner spans of the filtered service that keep accepts.
func (r *TelemetryRepository) scanSpans(ctx context.Context, ownerID string, filter ports.SpanFilter,
	keep func(ports.Record) bool, span func(ports.Record) apm.Span, visit func(apm.Span) error) error {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		return rec.Signal == "span" && rec.TraceID != "" && rec.SpanID != "" && rec.Span != nil &&
			recordService(rec) == filter.Service && within(rec.Timestamp, filter.From, filter.To) && keep(rec)
	})
	if err != nil {
		return err
	}
	// Newest first, so a bounded grouping keeps the recent ones.
	slices.SortStableFunc(records, func(a, b ports.Record) int {
		return cmp.Or(b.Timestamp.Compare(a.Timestamp), strings.Compare(a.TraceID, b.TraceID), strings.Compare(a.SpanID, b.SpanID))
	})
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := visit(span(rec)); err != nil {
			return err
		}
	}
	return nil
}

func selectedAttributes(attrs map[string]string, keys []string) map[string]string {
	out := map[string]string{}
	for _, key := range keys {
		if value, ok := attrs[key]; ok {
			out[key] = value
		}
	}
	return out
}

// ScanExceptionSpans visits the spans that recorded exceptions.
func (r *TelemetryRepository) ScanExceptionSpans(ctx context.Context, ownerID string, filter ports.SpanFilter, visit func(apm.Span) error) error {
	return r.scanSpans(ctx, ownerID, filter,
		func(rec ports.Record) bool { return len(rec.Span.Exceptions) > 0 },
		func(rec ports.Record) apm.Span {
			span := toSpan(rec)
			span.Exceptions = slices.Clone(rec.Span.Exceptions)
			return span
		}, visit)
}

// ScanDatabaseSpans visits the sanitized database client spans.
func (r *TelemetryRepository) ScanDatabaseSpans(ctx context.Context, ownerID string, filter ports.SpanFilter, visit func(apm.Span) error) error {
	return r.scanSpans(ctx, ownerID, filter,
		func(rec ports.Record) bool {
			return rec.Sanitized && rec.Span.Kind == apm.KindClient &&
				(rec.Attributes["db.system.name"] != "" || rec.Attributes["db.system"] != "")
		},
		func(rec ports.Record) apm.Span {
			span := toSpan(rec)
			span.Attributes = selectedAttributes(rec.Attributes, apm.DatabaseKeys())
			return span
		}, visit)
}

// ScanRuntimePoints visits recorded runtime values by metric, series and time.
func (r *TelemetryRepository) ScanRuntimePoints(ctx context.Context, ownerID string, filter ports.RuntimeFilter, visit func(apm.RuntimePoint) error) error {
	records, err := r.match(ctx, ownerID, func(rec ports.Record) bool {
		m := rec.Metric
		return rec.Signal == "metric" && m != nil && m.SeriesID != "" && rec.HasMetricValue && m.State == apm.PointOK &&
			(m.Type == apm.TypeGauge || m.Type == apm.TypeSum) && recordService(rec) == filter.Service &&
			within(rec.Timestamp, filter.From, filter.To) &&
			slices.ContainsFunc(filter.Prefixes, func(p string) bool { return strings.HasPrefix(rec.Body, p) })
	})
	if err != nil {
		return err
	}
	slices.SortStableFunc(records, func(a, b ports.Record) int {
		return cmp.Or(strings.Compare(a.Body, b.Body), strings.Compare(a.Metric.SeriesID, b.Metric.SeriesID), a.Timestamp.Compare(b.Timestamp))
	})
	for _, rec := range records {
		if err := ctx.Err(); err != nil {
			return err
		}
		m := rec.Metric
		if err := visit(apm.RuntimePoint{
			SeriesID: m.SeriesID, SourceID: m.SourceID, Name: rec.Body, Unit: m.Unit, Type: m.Type,
			Temporality: m.Temporality, Monotonic: m.Monotonic, Attributes: rec.Attributes,
			Time: rec.Timestamp, Value: rec.MetricValue,
		}); err != nil {
			return err
		}
	}
	return nil
}
