package telemetry

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

// ErrOwnerRequired is returned when a write or read omits ownerId.
var ErrOwnerRequired = errors.New("telemetry owner required")

// Config is the local ClickHouse HTTP endpoint selected by ADR-0014.
type Config struct {
	Endpoint      string
	Database      string
	Username      string
	Password      string
	RetentionDays int
}

// Store persists tenant-scoped telemetry in ClickHouse.
type Store struct {
	cfg    Config
	client *http.Client
}

var _ ports.TelemetryStore = (*Store)(nil)

type recordRow struct {
	OwnerID     string            `json:"owner_id"`
	Signal      string            `json:"signal"`
	ServiceName string            `json:"service_name"`
	TraceID     string            `json:"trace_id"`
	SpanID      string            `json:"span_id"`
	Timestamp   string            `json:"ts"`
	Attributes  map[string]string `json:"attributes"`
	Body        string            `json:"body"`
	MetricValue *float64          `json:"metric_value,omitempty"`
	BatchID     string            `json:"batch_id,omitempty"`

	SeriesID         string    `json:"series_id,omitempty"`
	SourceID         string    `json:"source_id,omitempty"`
	ServiceNamespace string    `json:"service_namespace,omitempty"`
	Environment      string    `json:"environment,omitempty"`
	MetricType       string    `json:"metric_type,omitempty"`
	Temporality      string    `json:"temporality,omitempty"`
	Monotonic        bool      `json:"is_monotonic,omitempty"`
	Unit             string    `json:"unit,omitempty"`
	StartTime        string    `json:"start_ts,omitempty"`
	PointCount       uint64    `json:"point_count,omitempty"`
	PointSum         *float64  `json:"point_sum,omitempty"`
	ExplicitBounds   []float64 `json:"explicit_bounds,omitempty"`
	BucketCounts     []uint64  `json:"bucket_counts,omitempty"`
	PointState       string    `json:"point_state,omitempty"`
	Sanitized        bool      `json:"sanitized,omitempty"`

	EndTime      string `json:"end_ts,omitempty"`
	SpanKind     string `json:"span_kind,omitempty"`
	StatusCode   string `json:"status_code,omitempty"`
	ParentSpanID string `json:"parent_span_id,omitempty"`

	ExceptionTypes    []string `json:"exception_types,omitempty"`
	ExceptionMessages []string `json:"exception_messages,omitempty"`
	ExceptionStacks   []string `json:"exception_stacks,omitempty"`

	InfraKind      string            `json:"infra_kind,omitempty"`
	InfraID        string            `json:"infra_id,omitempty"`
	InfraPodID     string            `json:"infra_pod_id,omitempty"`
	InfraScope     string            `json:"infra_scope,omitempty"`
	InfraNamespace string            `json:"infra_namespace,omitempty"`
	InfraName      string            `json:"infra_name,omitempty"`
	InfraInstance  string            `json:"infra_instance,omitempty"`
	InfraLabels    map[string]string `json:"infra_labels,omitempty"`

	SeverityText   string `json:"severity_text,omitempty"`
	SeverityNumber int32  `json:"severity_number,omitempty"`
	BodyTruncated  bool   `json:"body_truncated,omitempty"`
}

// apmSchema adds the APM columns. Each has a default, so a process without this
// change keeps inserting and reading the table.
const apmSchema = `ALTER TABLE heimdall.telemetry_records
	ADD COLUMN IF NOT EXISTS series_id String,
	ADD COLUMN IF NOT EXISTS source_id String,
	ADD COLUMN IF NOT EXISTS service_namespace String,
	ADD COLUMN IF NOT EXISTS environment String,
	ADD COLUMN IF NOT EXISTS metric_type LowCardinality(String),
	ADD COLUMN IF NOT EXISTS temporality LowCardinality(String),
	ADD COLUMN IF NOT EXISTS is_monotonic Bool,
	ADD COLUMN IF NOT EXISTS unit String,
	ADD COLUMN IF NOT EXISTS start_ts DateTime64(9),
	ADD COLUMN IF NOT EXISTS point_count UInt64,
	ADD COLUMN IF NOT EXISTS point_sum Nullable(Float64),
	ADD COLUMN IF NOT EXISTS explicit_bounds Array(Float64),
	ADD COLUMN IF NOT EXISTS bucket_counts Array(UInt64),
	ADD COLUMN IF NOT EXISTS point_state LowCardinality(String),
	ADD COLUMN IF NOT EXISTS sanitized Bool,
	ADD COLUMN IF NOT EXISTS end_ts DateTime64(9),
	ADD COLUMN IF NOT EXISTS span_kind LowCardinality(String),
	ADD COLUMN IF NOT EXISTS status_code LowCardinality(String),
	ADD COLUMN IF NOT EXISTS parent_span_id String,
	ADD COLUMN IF NOT EXISTS exception_types Array(String),
	ADD COLUMN IF NOT EXISTS exception_messages Array(String),
	ADD COLUMN IF NOT EXISTS exception_stacks Array(String),
	ADD INDEX IF NOT EXISTS idx_ts ts TYPE minmax GRANULARITY 1,
	ADD INDEX IF NOT EXISTS idx_body body TYPE set(100) GRANULARITY 4`

const logSchema = `ALTER TABLE heimdall.telemetry_records
	ADD COLUMN IF NOT EXISTS severity_text LowCardinality(String),
	ADD COLUMN IF NOT EXISTS severity_number Int32,
	ADD COLUMN IF NOT EXISTS body_truncated Bool`

// Open constructs a ClickHouse telemetry store.
func Open(cfg Config) (*Store, error) {
	cfg.Endpoint = strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if cfg.Endpoint == "" {
		return nil, fmt.Errorf("clickhouse endpoint required")
	}
	if cfg.Database == "" {
		cfg.Database = "heimdall"
	}
	if cfg.RetentionDays <= 0 {
		cfg.RetentionDays = 7
	}
	if cfg.RetentionDays > 30 {
		cfg.RetentionDays = 30
	}
	return &Store{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}}, nil
}

// Ping checks ClickHouse availability.
func (s *Store) Ping(ctx context.Context) error {
	_, err := s.query(ctx, "SELECT 1", nil)
	return err
}

// EnsureSchema creates the additive telemetry table.
func (s *Store) EnsureSchema(ctx context.Context) error {
	ttl := fmt.Sprintf("toDateTime(ts) + INTERVAL %d DAY", s.cfg.RetentionDays)
	if _, err := s.query(ctx, `CREATE TABLE IF NOT EXISTS heimdall.telemetry_records (
		owner_id String,
		signal String,
		service_name String,
		trace_id String,
		span_id String,
		ts DateTime64(9),
		attributes Map(String, String),
		body String,
		metric_value Nullable(Float64),
		batch_id String
	) ENGINE = MergeTree
	ORDER BY (owner_id, trace_id, ts)
	TTL `+ttl+`
	SETTINGS non_replicated_deduplication_window = 1000`, nil); err != nil {
		return err
	}
	if _, err := s.query(ctx, `ALTER TABLE heimdall.telemetry_records ADD COLUMN IF NOT EXISTS metric_value Nullable(Float64)`, nil); err != nil {
		return err
	}
	if _, err := s.query(ctx, `ALTER TABLE heimdall.telemetry_records ADD COLUMN IF NOT EXISTS batch_id String`, nil); err != nil {
		return err
	}
	if _, err := s.query(ctx, `ALTER TABLE heimdall.telemetry_records MODIFY SETTING non_replicated_deduplication_window = 1000`, nil); err != nil {
		return err
	}
	if _, err := s.query(ctx, apmSchema, nil); err != nil {
		return err
	}
	if _, err := s.query(ctx, infraSchema, nil); err != nil {
		return err
	}
	if _, err := s.query(ctx, logSchema, nil); err != nil {
		return err
	}
	_, err := s.query(ctx, `ALTER TABLE heimdall.telemetry_records MODIFY TTL `+ttl, nil)
	return err
}

// Write stores one owner-scoped record.
func (s *Store) Write(ctx context.Context, rec ports.Record) error {
	return s.WriteBatch(ctx, []ports.Record{rec})
}

// HasBatch reports whether one ingest batch identity is already stored.
func (s *Store) HasBatch(ctx context.Context, ownerID, batchID string) (bool, error) {
	if strings.TrimSpace(ownerID) == "" {
		return false, ErrOwnerRequired
	}
	if strings.TrimSpace(batchID) == "" {
		return false, nil
	}
	raw, err := s.query(ctx, `SELECT count() FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND batch_id = {batch:String}`, map[string]string{
		"owner": ownerID, "batch": batchID,
	})
	if err != nil {
		return false, err
	}
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// WriteBatch stores every record of one ingest request in a single insert.
func (s *Store) WriteBatch(ctx context.Context, recs []ports.Record) error {
	if len(recs) == 0 {
		return nil
	}
	if batchID := strings.TrimSpace(recs[0].BatchID); batchID != "" {
		stored, err := s.HasBatch(ctx, recs[0].OwnerID, batchID)
		if err != nil {
			return err
		}
		if stored {
			return nil
		}
	}
	var buf bytes.Buffer
	for _, rec := range recs {
		if strings.TrimSpace(rec.OwnerID) == "" {
			return ErrOwnerRequired
		}
		row := recordRow{
			OwnerID: rec.OwnerID, Signal: rec.Signal, ServiceName: rec.ServiceName,
			TraceID: rec.TraceID, SpanID: rec.SpanID, Timestamp: rec.Timestamp.UTC().Format("2006-01-02 15:04:05.000000000"),
			Attributes: rec.Attributes, Body: rec.Body, BatchID: rec.BatchID,
			ServiceNamespace: rec.ServiceNamespace, Environment: rec.Environment, Sanitized: rec.Sanitized,
			SeverityText: rec.SeverityText, SeverityNumber: rec.SeverityNumber, BodyTruncated: rec.BodyTruncated,
		}
		if m := rec.Metric; m != nil {
			row.SeriesID, row.SourceID, row.MetricType = m.SeriesID, m.SourceID, m.Type
			row.Temporality, row.Monotonic, row.Unit = string(m.Temporality), m.Monotonic, m.Unit
			row.PointCount, row.ExplicitBounds, row.BucketCounts = m.Count, m.Bounds, m.Counts
			row.PointState = string(m.State)
			if !m.StartTime.IsZero() {
				row.StartTime = m.StartTime.UTC().Format(chTimeLayout)
			}
			if m.HasSum {
				sum := m.Sum
				row.PointSum = &sum
			}
		}
		if c := rec.Infra; c != nil && c.Resource.ID != "" {
			row.InfraKind, row.InfraID, row.InfraPodID = string(c.Resource.Kind), c.Resource.ID, c.PodID
			row.InfraScope, row.InfraNamespace, row.InfraName = c.Resource.Scope, c.Resource.Namespace, c.Resource.Name
			row.InfraInstance, row.InfraLabels = c.Instance, c.Labels
		}
		if span := rec.Span; span != nil {
			row.SpanKind, row.StatusCode, row.ParentSpanID = span.Kind, span.Status, span.ParentID
			if !span.End.IsZero() {
				row.EndTime = span.End.UTC().Format(chTimeLayout)
			}
			for _, e := range span.Exceptions {
				row.ExceptionTypes = append(row.ExceptionTypes, e.Type)
				row.ExceptionMessages = append(row.ExceptionMessages, e.Message)
				row.ExceptionStacks = append(row.ExceptionStacks, e.Stack)
			}
		}
		if rec.HasMetricValue && !math.IsNaN(rec.MetricValue) && !math.IsInf(rec.MetricValue, 0) {
			value := rec.MetricValue
			row.MetricValue = &value
		}
		if row.Attributes == nil {
			row.Attributes = map[string]string{}
		}
		raw, err := json.Marshal(row)
		if err != nil {
			return err
		}
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	settings := map[string]string{}
	if batchID := strings.TrimSpace(recs[0].BatchID); batchID != "" {
		settings["insert_deduplication_token"] = recs[0].OwnerID + ":" + batchID
	}
	return s.insert(ctx, "INSERT INTO heimdall.telemetry_records FORMAT JSONEachRow", buf.Bytes(), settings)
}

// GetTrace returns owner spans for one trace.
func (s *Store) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	if strings.TrimSpace(ownerID) == "" {
		return ports.Trace{}, ErrOwnerRequired
	}
	if spanLimit <= 0 {
		spanLimit = 1000
	}
	rows, err := s.selectRecords(ctx, `SELECT owner_id, signal, service_name, trace_id, span_id, ts, attributes, body, metric_value
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND trace_id = {trace:String} AND signal = 'span'
		ORDER BY ts
		LIMIT {limit:UInt32}
		FORMAT JSONEachRow`, map[string]string{
		"owner": ownerID, "trace": traceID, "limit": fmt.Sprintf("%d", spanLimit),
	})
	if err != nil {
		return ports.Trace{}, err
	}
	if len(rows) == 0 {
		return ports.Trace{}, ports.ErrNotFound
	}
	return ports.Trace{OwnerID: ownerID, TraceID: traceID, Spans: rows}, nil
}

// ListSignals returns owner metrics and logs correlated to a trace.
func (s *Store) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	if strings.TrimSpace(ownerID) == "" {
		return nil, ErrOwnerRequired
	}
	if limit <= 0 {
		limit = 1000
	}
	return s.selectRecords(ctx, `SELECT owner_id, signal, service_name, trace_id, span_id, ts, attributes, body, metric_value, severity_text, severity_number, body_truncated
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND trace_id = {trace:String} AND signal != 'span'
		ORDER BY ts
		LIMIT {limit:UInt32}
		FORMAT JSONEachRow`, map[string]string{
		"owner": ownerID, "trace": traceID, "limit": fmt.Sprintf("%d", limit),
	})
}

// Expire deletes records older than cutoff for one owner, or every owner when ownerID is empty.
func (s *Store) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	params := map[string]string{"cutoff": cutoff.UTC().Format("2006-01-02 15:04:05.000000000")}
	countSQL := `SELECT count() FROM heimdall.telemetry_records WHERE ts < {cutoff:DateTime64(9)}`
	deleteSQL := `ALTER TABLE heimdall.telemetry_records DELETE WHERE ts < {cutoff:DateTime64(9)} SETTINGS mutations_sync = 1`
	if strings.TrimSpace(ownerID) != "" {
		params["owner"] = ownerID
		countSQL = `SELECT count() FROM heimdall.telemetry_records WHERE owner_id = {owner:String} AND ts < {cutoff:DateTime64(9)}`
		deleteSQL = `ALTER TABLE heimdall.telemetry_records DELETE WHERE owner_id = {owner:String} AND ts < {cutoff:DateTime64(9)} SETTINGS mutations_sync = 1`
	}
	raw, err := s.query(ctx, countSQL, params)
	if err != nil {
		return 0, err
	}
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &n); err != nil {
		return 0, err
	}
	if n == 0 {
		return 0, nil
	}
	if _, err := s.query(ctx, deleteSQL, params); err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) selectRecords(ctx context.Context, query string, params map[string]string) ([]ports.Record, error) {
	resp, err := s.post(ctx, query, params, nil, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if readErr != nil {
			return nil, readErr
		}
		return nil, fmt.Errorf("clickhouse status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	dec := json.NewDecoder(resp.Body)
	out := make([]ports.Record, 0)
	for {
		var row recordRow
		if err := dec.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return nil, err
		}
		ts, err := parseCHTime(row.Timestamp)
		if err != nil {
			return nil, err
		}
		rec := ports.Record{
			OwnerID: row.OwnerID, Signal: row.Signal, ServiceName: row.ServiceName,
			TraceID: row.TraceID, SpanID: row.SpanID, Timestamp: ts, Attributes: row.Attributes, Body: row.Body,
			SeverityText: row.SeverityText, SeverityNumber: row.SeverityNumber, BodyTruncated: row.BodyTruncated,
		}
		if row.MetricValue != nil {
			rec.MetricValue = *row.MetricValue
			rec.HasMetricValue = true
		}
		out = append(out, rec)
	}
	return out, nil
}

func (s *Store) insert(ctx context.Context, query string, body []byte, settings map[string]string) error {
	_, err := s.doSettings(ctx, query, nil, settings, body)
	return err
}

func (s *Store) query(ctx context.Context, query string, params map[string]string) ([]byte, error) {
	return s.do(ctx, query, params, nil)
}

func (s *Store) do(ctx context.Context, query string, params map[string]string, body []byte) ([]byte, error) {
	return s.doSettings(ctx, query, params, nil, body)
}

func (s *Store) doSettings(ctx context.Context, query string, params, settings map[string]string, body []byte) ([]byte, error) {
	resp, err := s.post(ctx, query, params, settings, body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("clickhouse status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

func (s *Store) post(ctx context.Context, query string, params, settings map[string]string, body []byte) (*http.Response, error) {
	u, err := url.Parse(s.cfg.Endpoint + "/")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("database", s.cfg.Database)
	q.Set("query", query)
	for key, value := range params {
		q.Set("param_"+key, value)
	}
	for key, value := range settings {
		q.Set(key, value)
	}
	u.RawQuery = q.Encode()
	var reader io.Reader
	if len(body) > 0 {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), reader)
	if err != nil {
		return nil, err
	}
	if s.cfg.Username != "" {
		req.SetBasicAuth(s.cfg.Username, s.cfg.Password)
	}
	return s.client.Do(req)
}

func parseCHTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
		time.RFC3339Nano,
	} {
		if ts, err := time.ParseInLocation(layout, raw, time.UTC); err == nil {
			return ts.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid clickhouse timestamp %q", raw)
}
