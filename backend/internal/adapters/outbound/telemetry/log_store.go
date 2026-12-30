package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

var _ ports.LogStore = (*Store)(nil)

type logRow struct {
	OwnerID          string            `json:"owner_id"`
	Signal           string            `json:"signal"`
	ServiceName      string            `json:"service_name"`
	ServiceNamespace string            `json:"service_namespace"`
	Environment      string            `json:"environment"`
	TraceID          string            `json:"trace_id"`
	SpanID           string            `json:"span_id"`
	Timestamp        string            `json:"ts"`
	Attributes       map[string]string `json:"attributes"`
	Body             string            `json:"body"`
	SeverityText     string            `json:"severity_text"`
	SeverityNumber   int32             `json:"severity_number"`
	BodyTruncated    bool              `json:"body_truncated"`
}

// CountLogs counts owner log rows in [from, to].
func (s *Store) CountLogs(ctx context.Context, ownerID string, from, to time.Time) (int, error) {
	if strings.TrimSpace(ownerID) == "" {
		return 0, ErrOwnerRequired
	}
	raw, err := s.query(ctx, `SELECT count() FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND signal = 'log'
			AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}`, rangeParams(ownerID, from, to))
	if err != nil {
		return 0, err
	}
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(string(raw)), "%d", &n); err != nil {
		return 0, err
	}
	return n, nil
}

// ScanLogs visits owner log rows in [from, to].
func (s *Store) ScanLogs(ctx context.Context, ownerID string, from, to time.Time, visit func(ports.Record) error) error {
	if strings.TrimSpace(ownerID) == "" {
		return ErrOwnerRequired
	}
	resp, err := s.post(ctx, `SELECT owner_id, signal, service_name, service_namespace, environment, trace_id, span_id, ts, attributes, body, severity_text, severity_number, body_truncated
		FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND signal = 'log'
			AND ts >= {from:DateTime64(9)} AND ts <= {to:DateTime64(9)}
		FORMAT JSONEachRow`, rangeParams(ownerID, from, to), apmSettings, nil)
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
		if err := ctx.Err(); err != nil {
			return err
		}
		var row logRow
		if err := dec.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				return ctx.Err()
			}
			return fmt.Errorf("clickhouse result: %w", err)
		}
		ts, err := parseCHTime(row.Timestamp)
		if err != nil {
			return err
		}
		if err := visit(ports.Record{
			OwnerID: row.OwnerID, Signal: row.Signal, ServiceName: row.ServiceName,
			ServiceNamespace: row.ServiceNamespace, Environment: row.Environment,
			TraceID: row.TraceID, SpanID: row.SpanID, Timestamp: ts, Attributes: row.Attributes, Body: row.Body,
			SeverityText: row.SeverityText, SeverityNumber: row.SeverityNumber, BodyTruncated: row.BodyTruncated,
		}); err != nil {
			return err
		}
	}
}

// HasTrace reports whether the owner stored any record for the trace id.
func (s *Store) HasTrace(ctx context.Context, ownerID, traceID string) (bool, error) {
	if strings.TrimSpace(ownerID) == "" {
		return false, ErrOwnerRequired
	}
	if strings.TrimSpace(traceID) == "" {
		return false, nil
	}
	raw, err := s.query(ctx, `SELECT count() FROM heimdall.telemetry_records
		WHERE owner_id = {owner:String} AND trace_id = {trace:String}`, map[string]string{
		"owner": paramText.Replace(ownerID), "trace": paramText.Replace(traceID),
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
