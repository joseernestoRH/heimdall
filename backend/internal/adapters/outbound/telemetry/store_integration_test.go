package telemetry_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/telemetry"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
)

func TestClickHouseStoreRequiresOwnerAndIsolatesReads(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	traceID := fmt.Sprintf("%d", now.UnixNano())
	if err := store.Write(ctx, ports.Record{}); !errors.Is(err, telemetry.ErrOwnerRequired) {
		t.Fatalf("empty owner write err=%v", err)
	}
	spanA := ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: traceID, SpanID: "01", Timestamp: now, Body: "GET /checkout"}
	spanB := ports.Record{OwnerID: "owner-b", Signal: "span", ServiceName: "checkout", TraceID: traceID, SpanID: "02", Timestamp: now, Body: "GET /checkout"}
	metricA := ports.Record{OwnerID: "owner-a", Signal: "metric", ServiceName: "checkout", TraceID: traceID, SpanID: "01", Timestamp: now, Body: "http.server.duration"}
	if err := store.Write(ctx, spanA); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, spanB); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, metricA); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(ctx, "owner-a", traceID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Spans) != 1 || got.Spans[0].OwnerID != "owner-a" || got.Spans[0].SpanID != "01" {
		t.Fatalf("owner-a trace=%#v", got)
	}
	if _, err := store.GetTrace(ctx, "owner-b", traceID, 10); err != nil {
		t.Fatal(err)
	}
	foreign, err := store.GetTrace(ctx, "owner-c", traceID, 10)
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign owner trace=%#v err=%v", foreign, err)
	}
	signals, err := store.ListSignals(ctx, "owner-a", traceID, 10)
	if err != nil || len(signals) != 1 || signals[0].OwnerID != "owner-a" {
		t.Fatalf("signals=%#v err=%v", signals, err)
	}
	other, err := store.ListSignals(ctx, "owner-b", traceID, 10)
	if err != nil || len(other) != 0 {
		t.Fatalf("owner-b signals=%#v err=%v", other, err)
	}
}

func TestClickHouseGetTraceReturnsSpansWhenSerializedResponseExceedsIngestBudget(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	traceID := fmt.Sprintf("wide-%d", now.UnixNano())
	const spanCount = 32
	const bodySize = 160 << 10
	body := strings.Repeat("a", bodySize)
	for i := 0; i < spanCount; i++ {
		rec := ports.Record{
			OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: traceID,
			SpanID: fmt.Sprintf("%02d", i), Timestamp: now.Add(time.Duration(i) * time.Millisecond), Body: body,
		}
		if err := store.Write(ctx, rec); err != nil {
			t.Fatal(err)
		}
	}
	serialized := clickHouseQuery(t, fmt.Sprintf(`SELECT owner_id, signal, service_name, trace_id, span_id, ts, attributes, body
		FROM heimdall.telemetry_records
		WHERE owner_id = 'owner-a' AND trace_id = '%s' AND signal = 'span'
		ORDER BY ts
		FORMAT JSONEachRow`, traceID))
	if len(serialized) <= 4<<20 {
		t.Fatalf("serialized response=%d, want > 4 MiB", len(serialized))
	}
	got, err := store.GetTrace(ctx, "owner-a", traceID, spanCount)
	if err != nil {
		t.Fatalf("owner retrieve err=%v spans=%d", err, len(got.Spans))
	}
	if len(got.Spans) != spanCount {
		t.Fatalf("spans=%d want %d", len(got.Spans), spanCount)
	}
	foreign, err := store.GetTrace(ctx, "owner-b", traceID, spanCount)
	if !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign owner trace=%#v err=%v", foreign, err)
	}
}

func TestClickHouseWriteBatchStoresAllOrNothing(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	okTrace := fmt.Sprintf("batch-ok-%d", now.UnixNano())
	failTrace := fmt.Sprintf("batch-fail-%d", now.UnixNano())
	if err := store.WriteBatch(ctx, []ports.Record{
		{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: okTrace, SpanID: "01", Timestamp: now, Body: "one"},
		{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: okTrace, SpanID: "02", Timestamp: now, Body: "two"},
	}); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(ctx, "owner-a", okTrace, 10)
	if err != nil || len(got.Spans) != 2 {
		t.Fatalf("successful batch trace=%#v err=%v", got, err)
	}
	if err := store.WriteBatch(ctx, []ports.Record{
		{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: failTrace, SpanID: "01", Timestamp: now, Body: "partial"},
		{Signal: "span", ServiceName: "checkout", TraceID: failTrace, SpanID: "02", Timestamp: now, Body: "missing-owner"},
	}); err == nil {
		t.Fatal("batch with missing owner succeeded")
	}
	if _, err := store.GetTrace(ctx, "owner-a", failTrace, 10); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("failed batch stored a partial trace: %v", err)
	}

	idemTrace := fmt.Sprintf("batch-idemp-%d", now.UnixNano())
	batchID := fmt.Sprintf("batch-%d", now.UnixNano())
	batch := []ports.Record{
		{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: idemTrace, SpanID: "01", Timestamp: now, Body: "one", BatchID: batchID},
		{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: idemTrace, SpanID: "02", Timestamp: now, Body: "two", BatchID: batchID},
	}
	if err := store.WriteBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteBatch(ctx, batch); err != nil {
		t.Fatal(err)
	}
	stored, err := store.HasBatch(ctx, "owner-a", batchID)
	if err != nil || !stored {
		t.Fatalf("has batch=%t err=%v", stored, err)
	}
	got, err = store.GetTrace(ctx, "owner-a", idemTrace, 10)
	if err != nil || len(got.Spans) != 2 {
		t.Fatalf("idempotent batch trace=%#v err=%v", got, err)
	}

	concTrace := fmt.Sprintf("batch-conc-%d", now.UnixNano())
	concBatch := fmt.Sprintf("batch-conc-%d", now.UnixNano())
	conc := []ports.Record{
		{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: concTrace, SpanID: "01", Timestamp: now, Body: "one", BatchID: concBatch},
		{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: concTrace, SpanID: "02", Timestamp: now, Body: "two", BatchID: concBatch},
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			errs <- store.WriteBatch(ctx, conc)
		}()
	}
	close(start)
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	got, err = store.GetTrace(ctx, "owner-a", concTrace, 10)
	if err != nil || len(got.Spans) != 2 {
		t.Fatalf("concurrent same-batch rows=%d err=%v", len(got.Spans), err)
	}
}

func TestClickHouseTTLMatchesConfiguredRetentionWindow(t *testing.T) {
	store := openStoreWithRetention(t, 14)
	ctx := context.Background()
	ddl := clickHouseQuery(t, "SHOW CREATE TABLE heimdall.telemetry_records")
	if !strings.Contains(ddl, "toIntervalDay(14)") && !strings.Contains(ddl, "INTERVAL 14 DAY") {
		t.Fatalf("ttl ddl=%s", ddl)
	}
	t.Cleanup(func() {
		_ = openStoreWithRetention(t, 7)
	})
	now := time.Now().UTC()
	traceID := fmt.Sprintf("ttl-%d", now.UnixNano())
	if err := store.Write(ctx, ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: traceID, SpanID: "01", Timestamp: now, Body: "in-window"}); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(ctx, "owner-a", traceID, 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("in-window trace=%#v err=%v", got, err)
	}
}

func TestClickHouseExpireRemovesOldRecordsAndKeepsInWindow(t *testing.T) {
	store := openStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	oldTrace := fmt.Sprintf("old-%d", now.UnixNano())
	newTrace := fmt.Sprintf("new-%d", now.UnixNano())
	if err := store.Write(ctx, ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: oldTrace, SpanID: "01", Timestamp: now.Add(-3 * time.Second), Body: "old"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Write(ctx, ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: newTrace, SpanID: "02", Timestamp: now, Body: "new"}); err != nil {
		t.Fatal(err)
	}
	removed, err := store.Expire(ctx, "owner-a", now.Add(-2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if removed < 1 {
		t.Fatalf("removed=%d", removed)
	}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		_, oldErr := store.GetTrace(ctx, "owner-a", oldTrace, 10)
		got, newErr := store.GetTrace(ctx, "owner-a", newTrace, 10)
		if errors.Is(oldErr, ports.ErrNotFound) && newErr == nil && len(got.Spans) == 1 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("expiry did not hide the old record while keeping the in-window record")
}

func openStore(t *testing.T) *telemetry.Store {
	t.Helper()
	return openStoreWithRetention(t, 0)
}

func openStoreWithRetention(t *testing.T, days int) *telemetry.Store {
	t.Helper()
	endpoint := os.Getenv("HEIMDALL_CLICKHOUSE_HTTP")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:18123"
	}
	store, err := telemetry.Open(telemetry.Config{
		Endpoint: endpoint, Database: "heimdall", Username: "heimdall", Password: "local-compare", RetentionDays: days,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Ping(ctx); err != nil {
		if os.Getenv("HEIMDALL_REQUIRE_TELEMETRY_STORE") == "1" {
			t.Fatalf("clickhouse required: %v", err)
		}
		t.Skipf("clickhouse unavailable: %v", err)
	}
	if err := store.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	return store
}

func clickHouseQuery(t *testing.T, query string) string {
	t.Helper()
	endpoint := os.Getenv("HEIMDALL_CLICKHOUSE_HTTP")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:18123"
	}
	req, err := http.NewRequest(http.MethodPost, endpoint+"/", strings.NewReader(query))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth("heimdall", "local-compare")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode >= 300 {
		t.Fatalf("clickhouse query failed: %s", raw)
	}
	return string(raw)
}
