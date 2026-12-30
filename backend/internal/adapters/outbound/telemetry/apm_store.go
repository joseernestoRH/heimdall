package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
)

var _ ports.APMStore = (*Store)(nil)

const chTimeLayout = "2006-01-02 15:04:05.000000000"

// apmSettings makes ClickHouse stop an APM query at the deadline or when the
// caller goes away, and keeps mid-stream failures out of the result rows.
var apmSettings = map[string]string{
	"readonly": "2",
	"cancel_http_readonly_queries_on_client_close": "1",
	"max_execution_time":                           "5",
	"output_format_json_quote_64bit_integers":      "0",
	"http_write_exception_in_output_format":        "0",
}

var (
	paramText    = strings.NewReplacer(`\`, `\\`, "\t", `\t`, "\n", `\n`, "\r", `\r`, "\x00", `\0`)
	paramLiteral = strings.NewReplacer(`\`, `\\`, `'`, `\'`)
)

func quoteList(values []string) string {
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = "'" + paramLiteral.Replace(v) + "'"
	}
	return strings.Join(quoted, ",")
}

// maxServicesParam keeps one URL-encoded query parameter well under the
// ClickHouse HTTP field limit of 128 KiB.
const maxServicesParam = 48 << 10

// serviceChunks renders the services as array parameters of bounded size.
func serviceChunks(services []apm.Service) []string {
	var chunks, tuples []string
	size := 0
	flush := func() {
		chunks = append(chunks, "["+strings.Join(tuples, ",")+"]")
		tuples, size = nil, 0
	}
	for _, s := range services {
		tuple := "(" + quoteList([]string{s.Namespace, s.Name, s.Environment}) + ")"
		encoded := len(url.QueryEscape(tuple)) + len("%2C")
		if size > 0 && size+encoded > maxServicesParam {
			flush()
		}
		tuples = append(tuples, tuple)
		size += encoded
	}
	if len(tuples) > 0 || len(chunks) == 0 {
		flush()
	}
	return chunks
}

func rangeParams(ownerID string, from, to time.Time) map[string]string {
	return map[string]string{
		"owner": paramText.Replace(ownerID),
		"from":  from.UTC().Format(chTimeLayout),
		"to":    to.UTC().Format(chTimeLayout),
	}
}

const metricWhere = ` WHERE owner_id = {owner:String} AND signal = 'metric' AND series_id != ''
	AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}
	AND body IN {metrics:Array(String)}
	AND (service_namespace, service_name, environment) IN {services:Array(Tuple(String, String, String))}`

func filterParams(ownerID string, filter ports.APMFilter) map[string]string {
	params := rangeParams(ownerID, filter.From, filter.To)
	params["metrics"] = "[" + quoteList(filter.Metrics) + "]"
	return params
}

type apmRow struct {
	Namespace   string            `json:"a_namespace"`
	Name        string            `json:"a_name"`
	Environment string            `json:"a_environment"`
	SeriesID    string            `json:"series_id"`
	SourceID    string            `json:"a_source"`
	Metric      string            `json:"a_metric"`
	Type        string            `json:"a_type"`
	Unit        string            `json:"a_unit"`
	Attributes  map[string]string `json:"a_attributes"`
	Points      int               `json:"a_points"`
	Latest      string            `json:"a_latest"`
	Start       string            `json:"start_ts"`
	Timestamp   string            `json:"ts"`
	Temporality string            `json:"temporality"`
	Count       uint64            `json:"point_count"`
	Bounds      []float64         `json:"explicit_bounds"`
	Counts      []uint64          `json:"bucket_counts"`
	State       string            `json:"point_state"`
	Exception   string            `json:"exception"`

	TraceID   string `json:"a_trace"`
	SpanID    string `json:"a_span"`
	ParentID  string `json:"a_parent"`
	SpanName  string `json:"a_span_name"`
	Kind      string `json:"a_kind"`
	Status    string `json:"a_status"`
	End       string `json:"end_ts"`
	Sanitized bool   `json:"a_sanitized"`

	ExceptionTypes    []string `json:"a_exception_types"`
	ExceptionMessages []string `json:"a_exception_messages"`
	ExceptionStacks   []string `json:"a_exception_stacks"`

	Value     *float64 `json:"a_value"`
	Monotonic bool     `json:"a_monotonic"`
}

// each streams JSONEachRow results. Any failure, including one raised after rows
// were sent, is returned so that partial data is never used.
func (s *Store) each(ctx context.Context, query string, params map[string]string, visit func(apmRow) error) error {
	resp, err := s.post(ctx, query+" FORMAT JSONEachRow", params, apmSettings, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
		if readErr != nil {
			return readErr
		}
		return fmt.Errorf("clickhouse status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	dec := json.NewDecoder(resp.Body)
	for {
		var row apmRow
		if err := dec.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				return ctx.Err()
			}
			return fmt.Errorf("clickhouse result: %w", err)
		}
		if row.Exception != "" {
			return errors.New("clickhouse failed while sending the result")
		}
		if err := visit(row); err != nil {
			return err
		}
	}
}

// ListServices returns services with any record in the range.
func (s *Store) ListServices(ctx context.Context, ownerID string, from, to time.Time, after apm.Service, limit int) ([]apm.Service, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	params := rangeParams(ownerID, from, to)
	params["ns"], params["name"], params["env"] = paramText.Replace(after.Namespace), paramText.Replace(after.Name), paramText.Replace(after.Environment)
	params["limit"] = fmt.Sprintf("%d", limit)
	params["max"] = fmt.Sprintf("%d", apm.MaxIdentityBytes)
	var out []apm.Service
	err := s.each(ctx, `SELECT DISTINCT service_namespace AS a_namespace, service_name AS a_name, environment AS a_environment
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)} AND service_name != '' AND infra_kind = ''
			AND length(service_name) <= {max:UInt32} AND length(service_namespace) <= {max:UInt32} AND length(environment) <= {max:UInt32}
			AND (service_namespace, service_name, environment) > ({ns:String}, {name:String}, {env:String})
		ORDER BY a_namespace, a_name, a_environment
		LIMIT {limit:UInt32}`, params, func(row apmRow) error {
		out = append(out, apm.Service{Namespace: row.Namespace, Name: row.Name, Environment: row.Environment})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// CountUnidentified counts stored records of the owner with an empty service name.
func (s *Store) CountUnidentified(ctx context.Context, ownerID string, from, to time.Time) (int, error) {
	if strings.TrimSpace(ownerID) == "" {
		return 0, ErrOwnerRequired
	}
	count := 0
	err := s.each(ctx, `SELECT count() AS a_points FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)} AND service_name = '' AND infra_kind = ''`,
		rangeParams(ownerID, from, to), func(row apmRow) error {
			count = row.Points
			return nil
		})
	return count, err
}

// ServiceExists reports whether the owner has any record of the service.
func (s *Store) ServiceExists(ctx context.Context, ownerID string, service apm.Service) (bool, error) {
	if strings.TrimSpace(ownerID) == "" {
		return false, ErrOwnerRequired
	}
	params := map[string]string{
		"owner": paramText.Replace(ownerID), "ns": paramText.Replace(service.Namespace),
		"name": paramText.Replace(service.Name), "env": paramText.Replace(service.Environment),
	}
	found := false
	err := s.each(ctx, `SELECT service_name AS a_name FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND service_namespace = {ns:String} AND service_name = {name:String} AND environment = {env:String} AND infra_kind = ''
		LIMIT 1`, params, func(apmRow) error {
		found = true
		return nil
	})
	return found, err
}

// MetricSeries describes the series matched by the filter.
func (s *Store) MetricSeries(ctx context.Context, ownerID string, filter ports.APMFilter, limit int) ([]apm.Series, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	params := filterParams(ownerID, filter)
	var out []apm.Series
	// A series belongs to one service, so chunks never split it.
	for _, services := range serviceChunks(filter.Services) {
		if len(out) >= limit {
			break
		}
		params["services"], params["limit"] = services, fmt.Sprintf("%d", limit-len(out))
		err := s.each(ctx, `SELECT series_id, any(source_id) AS a_source, any(service_namespace) AS a_namespace,
			any(service_name) AS a_name, any(environment) AS a_environment, any(body) AS a_metric,
			any(metric_type) AS a_type, any(unit) AS a_unit, any(attributes) AS a_attributes, count() AS a_points,
			max(ts) AS a_latest
		FROM heimdall.telemetry_records`+metricWhere+`
			AND metric_type IN ('histogram', 'exponential_histogram', 'summary')
		GROUP BY series_id
		ORDER BY series_id
		LIMIT {limit:UInt32}`, params, func(row apmRow) error {
			latest, err := parseCHTime(row.Latest)
			if err != nil {
				return err
			}
			out = append(out, apm.Series{
				ID: row.SeriesID, SourceID: row.SourceID, Latest: latest,
				Service: apm.Service{Namespace: row.Namespace, Name: row.Name, Environment: row.Environment},
				Metric:  row.Metric, Type: row.Type, Unit: row.Unit, Attributes: row.Attributes, Points: row.Points,
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// SeriesCounts returns the number of series of each service in the filter.
func (s *Store) SeriesCounts(ctx context.Context, ownerID string, filter ports.APMFilter) (map[apm.Service]int, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	params := filterParams(ownerID, filter)
	out := map[apm.Service]int{}
	for _, services := range serviceChunks(filter.Services) {
		params["services"] = services
		err := s.each(ctx, `SELECT any(service_namespace) AS a_namespace, any(service_name) AS a_name,
			any(environment) AS a_environment, uniqExact(series_id) AS a_points
		FROM heimdall.telemetry_records`+metricWhere+`
			AND metric_type IN ('histogram', 'exponential_histogram', 'summary')
		GROUP BY service_namespace, service_name, environment`, params, func(row apmRow) error {
			out[apm.Service{Namespace: row.Namespace, Name: row.Name, Environment: row.Environment}] = row.Points
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ScanPoints streams the histogram points of each series together, ordered by
// start time and time.
func (s *Store) ScanPoints(ctx context.Context, ownerID string, filter ports.APMFilter, visit func(apm.Point) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	params := filterParams(ownerID, filter)
	send := func(row apmRow) error {
		at, err := parseCHTime(row.Timestamp)
		if err != nil {
			return err
		}
		start, err := parseCHTime(row.Start)
		if err != nil {
			return err
		}
		if start.Unix() == 0 && start.Nanosecond() == 0 {
			start = time.Time{}
		}
		return visit(apm.Point{
			SeriesID: row.SeriesID, Start: start, Time: at, Temporality: apm.Temporality(row.Temporality),
			Count: row.Count, Bounds: row.Bounds, Counts: row.Counts, State: apm.PointState(row.State),
		})
	}
	for _, services := range serviceChunks(filter.Services) {
		params["services"] = services
		err := s.each(ctx, `SELECT series_id, start_ts, ts, temporality, point_count, explicit_bounds, bucket_counts, point_state
			FROM heimdall.telemetry_records`+metricWhere+`
				AND metric_type = 'histogram'
			ORDER BY series_id, start_ts, ts`, params, send)
		if err != nil {
			return err
		}
	}
	return nil
}

const spanColumns = `trace_id AS a_trace, span_id AS a_span, parent_span_id AS a_parent, body AS a_span_name,
	span_kind AS a_kind, status_code AS a_status, ts, end_ts, sanitized AS a_sanitized,
	service_namespace AS a_namespace, service_name AS a_name, environment AS a_environment`

// parseOptionalTime reads a column whose epoch zero means "no value".
func parseOptionalTime(raw string) (time.Time, error) {
	at, err := parseCHTime(raw)
	if err != nil || (at.Unix() == 0 && at.Nanosecond() == 0) {
		return time.Time{}, err
	}
	return at, nil
}

func toSpan(row apmRow) (apm.Span, error) {
	start, err := parseCHTime(row.Timestamp)
	if err != nil {
		return apm.Span{}, err
	}
	end, err := parseOptionalTime(row.End)
	if err != nil {
		return apm.Span{}, err
	}
	status := row.Status
	if status == "" {
		status = apm.SpanUnset
	}
	return apm.Span{
		TraceID: row.TraceID, SpanID: row.SpanID, ParentID: row.ParentID,
		Service: apm.Service{Namespace: row.Namespace, Name: row.Name, Environment: row.Environment},
		Name:    row.SpanName, Kind: row.Kind, Status: status, Start: start, End: end,
		Sanitized: row.Sanitized, Attributes: row.Attributes,
	}, nil
}

// ScanServerSpans streams the matching server spans.
func (s *Store) ScanServerSpans(ctx context.Context, ownerID string, filter ports.SpanFilter, visit func(apm.Span) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	params := rangeParams(ownerID, filter.From, filter.To)
	params["ns"], params["name"] = paramText.Replace(filter.Service.Namespace), paramText.Replace(filter.Service.Name)
	params["env"] = paramText.Replace(filter.Service.Environment)
	params["keys"] = "[" + quoteList(apm.SpanEndpointKeys()) + "]"
	return s.each(ctx, `SELECT `+spanColumns+`, mapFilter((k, v) -> has({keys:Array(String)}, k), attributes) AS a_attributes
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND signal = 'span' AND span_kind = 'server' AND trace_id != '' AND span_id != ''
			AND service_namespace = {ns:String} AND service_name = {name:String} AND environment = {env:String}
			AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}`, params, func(row apmRow) error {
		span, err := toSpan(row)
		if err != nil {
			return err
		}
		return visit(span)
	})
}

// TraceSpans returns the spans of one trace, one per span id.
func (s *Store) TraceSpans(ctx context.Context, ownerID, traceID string, limit int) ([]apm.Span, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	params := map[string]string{
		"owner": paramText.Replace(ownerID), "trace": paramText.Replace(traceID), "limit": fmt.Sprintf("%d", limit),
	}
	var out []apm.Span
	err := s.each(ctx, `SELECT `+spanColumns+` FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND trace_id = {trace:String} AND signal = 'span'
		ORDER BY ts, span_id, end_ts DESC, body
		LIMIT 1 BY span_id
		LIMIT {limit:UInt32}`, params, func(row apmRow) error {
		span, err := toSpan(row)
		if err != nil {
			return err
		}
		out = append(out, span)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// TraceRows returns stored span rows of one trace, including retries.
func (s *Store) TraceRows(ctx context.Context, ownerID, traceID string, limit int) ([]apm.Span, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	params := map[string]string{
		"owner": paramText.Replace(ownerID), "trace": paramText.Replace(traceID), "limit": fmt.Sprintf("%d", limit),
		"keys": "[" + quoteList(apm.EnrichmentKeys()) + "]",
	}
	var out []apm.Span
	err := s.each(ctx, `SELECT `+spanColumns+`, mapFilter((k, v) -> has({keys:Array(String)}, k), attributes) AS a_attributes
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND trace_id = {trace:String} AND signal = 'span' AND span_id != ''
		ORDER BY ts, span_id, end_ts DESC, body
		LIMIT {limit:UInt32}`, params, func(row apmRow) error {
		span, err := toSpan(row)
		if err != nil {
			return err
		}
		out = append(out, span)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ScanTraceSpans visits the owner span rows in the window.
func (s *Store) ScanTraceSpans(ctx context.Context, ownerID string, filter ports.TraceScanFilter, visit func(apm.Span) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	params := rangeParams(ownerID, filter.From, filter.To)
	params["keys"] = "[" + quoteList(apm.EnrichmentKeys()) + "]"
	query := `SELECT ` + spanColumns + `, mapFilter((k, v) -> has({keys:Array(String)}, k), attributes) AS a_attributes
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND signal = 'span' AND trace_id != '' AND span_id != ''
			AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}`
	if filter.TraceID != "" {
		params["trace"] = paramText.Replace(filter.TraceID)
		query += ` AND trace_id = {trace:String}`
	}
	if !filter.AnyService {
		params["ns"], params["name"] = paramText.Replace(filter.Service.Namespace), paramText.Replace(filter.Service.Name)
		params["env"] = paramText.Replace(filter.Service.Environment)
		query += ` AND service_namespace = {ns:String} AND service_name = {name:String} AND environment = {env:String}`
	}
	query += ` ORDER BY ts, trace_id, span_id`
	return s.each(ctx, query, params, func(row apmRow) error {
		span, err := toSpan(row)
		if err != nil {
			return err
		}
		return visit(span)
	})
}

const spanWhere = ` FROM heimdall.telemetry_records
	WHERE owner_id = {owner:String} AND signal = 'span' AND trace_id != '' AND span_id != ''
		AND service_namespace = {ns:String} AND service_name = {name:String} AND environment = {env:String}
		AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}`

func serviceParams(ownerID string, service apm.Service, from, to time.Time) map[string]string {
	params := rangeParams(ownerID, from, to)
	params["ns"], params["name"] = paramText.Replace(service.Namespace), paramText.Replace(service.Name)
	params["env"] = paramText.Replace(service.Environment)
	return params
}

// ScanExceptionSpans streams the spans that recorded exceptions.
func (s *Store) ScanExceptionSpans(ctx context.Context, ownerID string, filter ports.SpanFilter, visit func(apm.Span) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	params := serviceParams(ownerID, filter.Service, filter.From, filter.To)
	return s.each(ctx, `SELECT `+spanColumns+`, exception_types AS a_exception_types,
		exception_messages AS a_exception_messages, exception_stacks AS a_exception_stacks`+spanWhere+`
		AND notEmpty(exception_types)
		ORDER BY ts DESC, trace_id, span_id`, params, func(row apmRow) error {
		span, err := toSpan(row)
		if err != nil {
			return err
		}
		if len(row.ExceptionMessages) != len(row.ExceptionTypes) || len(row.ExceptionStacks) != len(row.ExceptionTypes) {
			return errors.New("clickhouse exception columns differ in length")
		}
		for i, name := range row.ExceptionTypes {
			span.Exceptions = append(span.Exceptions, apm.Exception{Type: name, Message: row.ExceptionMessages[i], Stack: row.ExceptionStacks[i]})
		}
		return visit(span)
	})
}

// ScanDatabaseSpans streams the sanitized database client spans.
func (s *Store) ScanDatabaseSpans(ctx context.Context, ownerID string, filter ports.SpanFilter, visit func(apm.Span) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	params := serviceParams(ownerID, filter.Service, filter.From, filter.To)
	params["keys"] = "[" + quoteList(apm.DatabaseKeys()) + "]"
	return s.each(ctx, `SELECT `+spanColumns+`, mapFilter((k, v) -> has({keys:Array(String)}, k), attributes) AS a_attributes`+spanWhere+`
		AND span_kind = 'client' AND sanitized AND (attributes['db.system.name'] != '' OR attributes['db.system'] != '')
		ORDER BY ts DESC, trace_id, span_id`,
		params, func(row apmRow) error {
			span, err := toSpan(row)
			if err != nil {
				return err
			}
			return visit(span)
		})
}

// ScanRuntimePoints streams recorded runtime values by metric, series and time.
func (s *Store) ScanRuntimePoints(ctx context.Context, ownerID string, filter ports.RuntimeFilter, visit func(apm.RuntimePoint) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	params := serviceParams(ownerID, filter.Service, filter.From, filter.To)
	params["prefixes"] = "[" + quoteList(filter.Prefixes) + "]"
	params["labelPrefixes"] = "[" + quoteList(apm.RuntimeLabelPrefixes()) + "]"
	params["labelKeys"] = "[" + quoteList(append(apm.RuntimeLabelKeys(), "service.instance.id")) + "]"
	return s.each(ctx, `SELECT series_id, source_id AS a_source, body AS a_metric, unit AS a_unit, metric_type AS a_type,
		temporality, is_monotonic AS a_monotonic, ts, metric_value AS a_value,
		mapFilter((k, v) -> has({labelKeys:Array(String)}, k) OR arrayExists(p -> startsWith(k, p), {labelPrefixes:Array(String)}), attributes) AS a_attributes
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND signal = 'metric' AND series_id != '' AND metric_type IN ('gauge', 'sum')
			AND point_state = 'ok' AND metric_value IS NOT NULL
			AND service_namespace = {ns:String} AND service_name = {name:String} AND environment = {env:String}
			AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}
			AND arrayExists(p -> startsWith(body, p), {prefixes:Array(String)})
		ORDER BY body, series_id, ts`, params, func(row apmRow) error {
		at, err := parseCHTime(row.Timestamp)
		if err != nil {
			return err
		}
		if row.Value == nil {
			return nil
		}
		return visit(apm.RuntimePoint{
			SeriesID: row.SeriesID, SourceID: row.SourceID, Name: row.Metric, Unit: row.Unit, Type: row.Type,
			Temporality: apm.Temporality(row.Temporality), Monotonic: row.Monotonic, Attributes: row.Attributes,
			Time: at, Value: *row.Value,
		})
	})
}
