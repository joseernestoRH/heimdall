package otlp_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func TestOTLPHTTPWriteTimeoutMatchesRetryElapsedBudget(t *testing.T) {
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 10_000, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 20 * time.Second, MaxSeries: 10_000,
	})
	srv := otlp.NewServer("", "", ingest)
	got := srv.HTTPWriteTimeout()
	if got < 20*time.Second {
		t.Fatalf("write timeout=%s, want at least retry elapsed 20s", got)
	}
	if got <= 0 {
		t.Fatalf("write timeout=%s, want a finite bound", got)
	}

	defaultSrv := otlp.NewServer("", "", usecases.NewTelemetryIngest(creds, store))
	got = defaultSrv.HTTPWriteTimeout()
	if got < 15*time.Second {
		t.Fatalf("default write timeout=%s, want at least retry elapsed 15s", got)
	}
	if got <= 0 {
		t.Fatalf("default write timeout=%s, want a finite bound", got)
	}
}

func TestOTLPHTTPRejectsMissingCredentialAndStoresNothing(t *testing.T) {
	srv, store, _ := newOTLPHTTP(t)
	body := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeSpans":[{"spans":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","name":"GET /checkout","startTimeUnixNano":"1","endTimeUnixNano":"2"}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("unauthenticated ingest stored a trace")
	}
}

func TestOTLPHTTPAcceptsAuthenticatedTrace(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	payload := map[string]any{"resourceSpans": []any{map[string]any{
		"resource": map[string]any{"attributes": []any{map[string]any{"key": "service.name", "value": map[string]any{"stringValue": "checkout"}}}},
		"scopeSpans": []any{map[string]any{"spans": []any{map[string]any{
			"traceId": "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "spanId": "bbbbbbbbbbbbbbbb", "name": "GET /checkout",
			"startTimeUnixNano": "1766750400000000000", "endTimeUnixNano": "1766750400005000000",
		}}}},
	}}}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
}

func TestOTLPHTTPAcceptsAuthenticatedMetricsAndLogs(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	metric := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},{"key":"trace.id","value":{"stringValue":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration","sum":{"dataPoints":[{"asInt":"1","timeUnixNano":"1766750400000000000","attributes":[{"key":"http.route","value":{"stringValue":"/checkout"}}]}]}}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader(metric))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status=%d body=%s", rec.Code, rec.Body.String())
	}
	logBody := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeLogs":[{"logRecords":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","timeUnixNano":"1766750400000000000","body":{"stringValue":"ok"}}]}]}]}`)
	req = httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader(logBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs status=%d body=%s", rec.Code, rec.Body.String())
	}
	signals, err := store.ListSignals(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(signals) != 2 {
		t.Fatalf("signals=%#v err=%v", signals, err)
	}
}

func TestOTLPHTTPCorrelatedAndUncorrelatedLogsAreSearchable(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	now := time.Now().UTC()
	correlated := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeLogs":[{"logRecords":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","timeUnixNano":"` + fmt.Sprintf("%d", now.Add(-time.Minute).UnixNano()) + `","severityText":"ERROR","body":{"stringValue":"correlated"}}]}]}]}`)
	plain := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeLogs":[{"logRecords":[{"timeUnixNano":"` + fmt.Sprintf("%d", now.Add(-30*time.Second).UnixNano()) + `","severityText":"INFO","body":{"stringValue":"plain"}}]}]}]}`)
	for _, body := range [][]byte{correlated, plain} {
		req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("logs status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	page, err := usecases.NewLogQuery(store).Search(context.Background(), "owner-a", usecases.LogSearchRequest{
		Range: usecases.LogRange{From: now.Add(-time.Hour), To: now.Add(time.Minute)},
	})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	var sawCorrelated, sawPlain bool
	for _, item := range page.Items {
		if item.Body == "correlated" && item.TraceID == "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
			sawCorrelated = true
		}
		if item.Body == "plain" && item.TraceID == "" {
			sawPlain = true
		}
	}
	if !sawCorrelated || !sawPlain {
		t.Fatalf("items=%+v", page.Items)
	}
	if _, err := usecases.NewLogQuery(store).Search(context.Background(), "owner-b", usecases.LogSearchRequest{
		Range: usecases.LogRange{From: now.Add(-time.Hour), To: now.Add(time.Minute)}, TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}); err == nil {
		t.Fatal("foreign owner searched the trace")
	}
}

func TestOTLPHTTPRedactsLogSecretsAndStoresSeverity(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	logBody := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeLogs":[{"logRecords":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","timeUnixNano":"1766750400000000000","severityText":"ERROR","severityNumber":17,"body":{"stringValue":"password=hunter2"},"attributes":[{"key":"password","value":{"stringValue":"hunter2"}},{"key":"note","value":{"stringValue":"token=abc123"}}]}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader(logBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs status=%d body=%s", rec.Code, rec.Body.String())
	}
	signals, err := store.ListSignals(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(signals) != 1 {
		t.Fatalf("signals=%#v err=%v", signals, err)
	}
	got := signals[0]
	if got.SeverityText != "ERROR" || got.SeverityNumber != 17 {
		t.Fatalf("severity=%q/%d", got.SeverityText, got.SeverityNumber)
	}
	if strings.Contains(got.Body, "hunter2") || strings.Contains(fmt.Sprintf("%#v", got.Attributes), "hunter2") || strings.Contains(fmt.Sprintf("%#v", got.Attributes), "abc123") {
		t.Fatalf("secret stored: %#v", got)
	}
	if _, ok := got.Attributes["password"]; ok {
		t.Fatalf("password key stored: %#v", got.Attributes)
	}
}

func TestOTLPHTTPRedactsStructuredLogSecretsAndCredentialHeaders(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	logBody := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeLogs":[{"logRecords":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","timeUnixNano":"1766750400000000000","severityText":"ERROR","severityNumber":17,"body":{"stringValue":"{\"password\":\"hunter2\"} Authorization: Basic dXNlcjpwYXNz Cookie: sid=abc; theme=dark"},"attributes":[{"key":"payload","value":{"stringValue":"{\"token\":\"abc123\"}"}}]}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/logs", bytes.NewReader(logBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("logs status=%d body=%s", rec.Code, rec.Body.String())
	}
	signals, err := store.ListSignals(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(signals) != 1 {
		t.Fatalf("signals=%#v err=%v", signals, err)
	}
	got := signals[0]
	blob := got.Body + fmt.Sprintf("%#v", got.Attributes)
	for _, secret := range []string{"hunter2", "dXNlcjpwYXNz", "sid=abc", "theme=dark", "abc123"} {
		if strings.Contains(blob, secret) {
			t.Fatalf("secret %q stored: %#v", secret, got)
		}
	}
}

func TestOTLPHTTPCorrelatesMetricExemplarToTrace(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	metric := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration","sum":{"dataPoints":[{"asInt":"1","exemplars":[{"traceId":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb","spanId":"cccccccccccccccc"}]}]}}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader(metric))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status=%d body=%s", rec.Code, rec.Body.String())
	}
	signals, err := store.ListSignals(req.Context(), "owner-a", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", 10)
	if err != nil || len(signals) != 1 || signals[0].Body != "http.server.duration" || signals[0].TraceID != "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
		t.Fatalf("correlated metric=%#v err=%v", signals, err)
	}
	if !signals[0].HasMetricValue || signals[0].MetricValue != 1 {
		t.Fatalf("metric value=%#v", signals[0])
	}
}

func TestOTLPHTTPRoundTripsTwoMetricDatapoints(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	metric := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration","gauge":{"dataPoints":[{"asDouble":1.5,"timeUnixNano":"1766750400000000000","attributes":[{"key":"http.route","value":{"stringValue":"/checkout"}},{"key":"trace.id","value":{"stringValue":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}]},{"asDouble":9.25,"timeUnixNano":"1766750401000000000","attributes":[{"key":"http.route","value":{"stringValue":"/health"}},{"key":"trace.id","value":{"stringValue":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},{"key":"password","value":{"stringValue":"hunter2"}}]}]}}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader(metric))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("metrics status=%d body=%s", rec.Code, rec.Body.String())
	}
	signals, err := store.ListSignals(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(signals) != 2 {
		t.Fatalf("signals=%#v err=%v", signals, err)
	}
	got := map[string]float64{}
	for _, signal := range signals {
		if !signal.HasMetricValue || signal.Timestamp.IsZero() {
			t.Fatalf("metric missing value or timestamp: %#v", signal)
		}
		if _, ok := signal.Attributes["password"]; ok {
			t.Fatalf("forbidden or sensitive label stored: %#v", signal.Attributes)
		}
		got[signal.Attributes["http.route"]] = signal.MetricValue
	}
	if got["/checkout"] != 1.5 || got["/health"] != 9.25 {
		t.Fatalf("datapoints=%#v", got)
	}
}

func TestOTLPHTTPRejectsForbiddenDatapointLabelAndCardinalityOverflow(t *testing.T) {
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 10_000, MaxNormalizedBatchBytes: 4 << 20, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 1,
	})
	srv := otlp.NewHTTPServer(ingest)
	forbidden := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration","gauge":{"dataPoints":[{"asInt":"1","timeUnixNano":"1766750400000000000","attributes":[{"key":"user.id","value":{"stringValue":"u1"}},{"key":"trace.id","value":{"stringValue":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}]}]}}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader(forbidden))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("forbidden label status=%d body=%s", rec.Code, rec.Body.String())
	}
	if signals, err := store.ListSignals(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil && len(signals) != 0 {
		t.Fatalf("forbidden label stored: %#v", signals)
	}

	first := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration","gauge":{"dataPoints":[{"asInt":"1","timeUnixNano":"1766750400000000000","attributes":[{"key":"http.route","value":{"stringValue":"/checkout"}},{"key":"trace.id","value":{"stringValue":"bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}}]}]}}]}]}]}`)
	req = httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader(first))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("first series status=%d body=%s", rec.Code, rec.Body.String())
	}
	second := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration","gauge":{"dataPoints":[{"asInt":"2","timeUnixNano":"1766750400000000000","attributes":[{"key":"http.route","value":{"stringValue":"/health"}},{"key":"trace.id","value":{"stringValue":"cccccccccccccccccccccccccccccccc"}}]}]}}]}]}]}`)
	req = httptest.NewRequest(http.MethodPost, "/v1/metrics", bytes.NewReader(second))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cardinality status=%d body=%s", rec.Code, rec.Body.String())
	}
	if signals, err := store.ListSignals(req.Context(), "owner-a", "cccccccccccccccccccccccccccccccc", 10); err == nil && len(signals) != 0 {
		t.Fatalf("cardinality overflow stored: %#v", signals)
	}
}

func TestOTLPHTTPConcurrentLargeRequestsStayAdmittedAndRelease(t *testing.T) {
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	store := &blockingHTTPStore{inner: memory.NewTelemetryRepository(), started: make(chan struct{}), release: make(chan struct{})}
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 10_000, MaxNormalizedBatchBytes: 4 << 20, RateRPS: 50, Burst: 100, InFlight: 1, Queue: 1, Retries: 1, RetryElapsed: time.Second, MaxSeries: 10_000,
	})
	srv := otlp.NewHTTPServer(ingest)
	payload := largeTraceJSON("aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 200)
	done := make(chan int, 1)
	go func() {
		req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+issued.Token)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		done <- rec.Code
	}()
	select {
	case <-store.started:
	case <-time.After(2 * time.Second):
		t.Fatal("first large request did not start")
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(largeTraceJSON("bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", 200)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusOK {
		t.Fatal("second concurrent large request was admitted")
	}
	close(store.release)
	if code := <-done; code != http.StatusOK {
		t.Fatalf("first request status=%d", code)
	}
	req = httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(largeTraceJSON("cccccccccccccccccccccccccccccccc", 2)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("reservation was not released: status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func largeTraceJSON(traceID string, spans int) []byte {
	items := make([]map[string]any, 0, spans)
	for i := 0; i < spans; i++ {
		items = append(items, map[string]any{
			"traceId": traceID, "spanId": fmtSpanID(i), "name": strings.Repeat("n", 64),
			"startTimeUnixNano": "1766750400000000000", "endTimeUnixNano": "1766750400005000000",
		})
	}
	raw, _ := json.Marshal(map[string]any{"resourceSpans": []any{map[string]any{
		"resource":   map[string]any{"attributes": []any{map[string]any{"key": "service.name", "value": map[string]any{"stringValue": "checkout"}}}},
		"scopeSpans": []any{map[string]any{"spans": items}},
	}}})
	return raw
}

func fmtSpanID(i int) string {
	return fmt.Sprintf("%016x", i+1)
}

type blockingHTTPStore struct {
	inner   *memory.TelemetryRepository
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (s *blockingHTTPStore) Write(ctx context.Context, rec ports.Record) error {
	return s.WriteBatch(ctx, []ports.Record{rec})
}
func (s *blockingHTTPStore) WriteBatch(ctx context.Context, recs []ports.Record) error {
	s.once.Do(func() { close(s.started) })
	select {
	case <-s.release:
		return s.inner.WriteBatch(ctx, recs)
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *blockingHTTPStore) GetTrace(ctx context.Context, ownerID, traceID string, spanLimit int) (ports.Trace, error) {
	return s.inner.GetTrace(ctx, ownerID, traceID, spanLimit)
}
func (s *blockingHTTPStore) ListSignals(ctx context.Context, ownerID, traceID string, limit int) ([]ports.Record, error) {
	return s.inner.ListSignals(ctx, ownerID, traceID, limit)
}
func (s *blockingHTTPStore) Expire(ctx context.Context, ownerID string, cutoff time.Time) (int, error) {
	return s.inner.Expire(ctx, ownerID, cutoff)
}

func TestOTLPHTTPRedactsSensitiveAttributesAndOmitsSecretsFromErrors(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	payload := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},{"key":"password","value":{"stringValue":"hunter2"}},{"key":"http.header.authorization","value":{"stringValue":"Bearer secret-token"}}]},"scopeSpans":[{"spans":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","name":"GET /checkout","startTimeUnixNano":"1766750400000000000","endTimeUnixNano":"1766750400005000000"}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
	if _, ok := got.Spans[0].Attributes["password"]; ok {
		t.Fatalf("password stored: %#v", got.Spans[0].Attributes)
	}
	if _, ok := got.Spans[0].Attributes["http.header.authorization"]; ok {
		t.Fatalf("authorization stored: %#v", got.Spans[0].Attributes)
	}

	fail := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(payload))
	fail.Header.Set("Content-Type", "application/json")
	fail.Header.Set("Authorization", "Bearer "+token+"-revoked-or-wrong")
	failRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(failRec, fail)
	body := failRec.Body.String()
	if strings.Contains(body, token) || strings.Contains(body, "hunter2") || strings.Contains(body, "secret-token") || strings.Contains(body, "GET /checkout") {
		t.Fatalf("error leaked secret or payload: %s", body)
	}

	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	logCreds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	logIssued, err := logCreds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	logged := otlp.NewServer("", "", usecases.NewTelemetryIngest(logCreds, store))
	okReq := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(payload))
	okReq.Header.Set("Content-Type", "application/json")
	okReq.Header.Set("Authorization", "Bearer "+logIssued.Token)
	okRec := httptest.NewRecorder()
	logged.HTTPHandler().ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("logged success status=%d", okRec.Code)
	}
	failReq := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(payload))
	failReq.Header.Set("Content-Type", "application/json")
	logged.HTTPHandler().ServeHTTP(httptest.NewRecorder(), failReq)
	loggedText := logs.String()
	if strings.Contains(loggedText, token) || strings.Contains(loggedText, logIssued.Token) || strings.Contains(loggedText, "hunter2") || strings.Contains(loggedText, "secret-token") || strings.Contains(loggedText, "GET /checkout") {
		t.Fatalf("ingest logs leaked secret or payload: %s", loggedText)
	}
}

func TestOTLPHTTPUnauthenticatedInvalidJSONReturnsUnauthorized(t *testing.T) {
	srv, store, _ := newOTLPHTTP(t)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader([]byte(`{not-json`)))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("unauthenticated invalid JSON stored a trace")
	}
}

func TestOTLPHTTPEnforcesConfiguredPayloadAndRecordLimits(t *testing.T) {
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxPayloadBytes: 64, MaxRecords: 10_000, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000,
	})
	srv := otlp.NewHTTPServer(ingest)

	oversize := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(bytes.Repeat([]byte("a"), 65)))
	oversize.Header.Set("Content-Type", "application/json")
	oversize.Header.Set("Authorization", "Bearer "+issued.Token)
	oversizeRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(oversizeRec, oversize)
	if oversizeRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("payload status=%d body=%s", oversizeRec.Code, oversizeRec.Body.String())
	}

	recordIngest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 1, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000,
	})
	recordSrv := otlp.NewHTTPServer(recordIngest)
	payload := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeSpans":[{"spans":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","name":"GET /checkout","startTimeUnixNano":"1","endTimeUnixNano":"2"},{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"cccccccccccccccc","name":"GET /checkout","startTimeUnixNano":"1","endTimeUnixNano":"2"}]}]}]}`)
	tooMany := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(payload))
	tooMany.Header.Set("Content-Type", "application/json")
	tooMany.Header.Set("Authorization", "Bearer "+issued.Token)
	tooManyRec := httptest.NewRecorder()
	recordSrv.Handler().ServeHTTP(tooManyRec, tooMany)
	if tooManyRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("records status=%d body=%s", tooManyRec.Code, tooManyRec.Body.String())
	}
	if _, err := store.GetTrace(tooMany.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("configured record limit stored a trace")
	}
}

func TestOTLPHTTPAcceptsAuthenticatedGzipTrace(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	plain := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeSpans":[{"spans":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","name":"GET /checkout","startTimeUnixNano":"1766750400000000000","endTimeUnixNano":"1766750400005000000"}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(gzipBody(t, plain)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
}

func TestOTLPHTTPRejectsGzipDecompressedOversizeBeforeStorage(t *testing.T) {
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store).WithLimits(usecases.IngestLimits{
		MaxPayloadBytes: 256, MaxRecords: 10_000, RateRPS: 50, Burst: 100, InFlight: 32, Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000,
	})
	srv := otlp.NewHTTPServer(ingest)
	plain := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeSpans":[{"spans":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","name":"GET /checkout","startTimeUnixNano":"1766750400000000000","endTimeUnixNano":"1766750400005000000"}]}]}]}`)
	if len(plain) <= 256 {
		t.Fatalf("fixture decompressed size=%d, want > 256", len(plain))
	}
	compressed := gzipBody(t, plain)
	if len(compressed) > 256 {
		t.Fatalf("fixture compressed size=%d, want <= 256", len(compressed))
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(compressed))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("decompressed oversize gzip stored a trace")
	}
}

func TestOTLPHTTPRejectsUnsupportedContentEncoding(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	plain := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeSpans":[{"spans":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","name":"GET /checkout","startTimeUnixNano":"1766750400000000000","endTimeUnixNano":"1766750400005000000"}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(plain))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "deflate")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("unsupported content encoding stored a trace")
	}
}

func TestOTLPHTTPUnauthenticatedGzipReturnsUnauthorized(t *testing.T) {
	srv, store, _ := newOTLPHTTP(t)
	plain := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeSpans":[{"spans":[{"traceId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","spanId":"bbbbbbbbbbbbbbbb","name":"GET /checkout","startTimeUnixNano":"1766750400000000000","endTimeUnixNano":"1766750400005000000"}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(gzipBody(t, plain)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("unauthenticated gzip ingest stored a trace")
	}
}

func gzipBody(t *testing.T, plain []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOTLPHTTPRejectsOversizedPayloadBeforeStorage(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	body := bytes.Repeat([]byte("a"), (4<<20)+1)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := store.GetTrace(req.Context(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("oversized payload stored a trace")
	}
}

// US1.11 and US1.14: the stored record carries neither literals nor command lines.
func TestOTLPHTTPStoresSanitizedDatabaseSpan(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	body := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},{"key":"process.command_line","value":{"stringValue":"java -Dpassword=hunter2"}}]},"scopeSpans":[{"spans":[{"traceId":"dddddddddddddddddddddddddddddddd","spanId":"bbbbbbbbbbbbbbbb","name":"SELECT * FROM users WHERE token='hunter2'","startTimeUnixNano":"1766750400000000000","attributes":[{"key":"db.system.name","value":{"stringValue":"postgresql"}},{"key":"db.query.text","value":{"stringValue":"SELECT * FROM users WHERE token='hunter2'"}},{"key":"db.query.parameter.0","value":{"stringValue":"hunter2"}},{"key":"db.operation.name","value":{"stringValue":"SELECT"}},{"key":"db.collection.name","value":{"stringValue":"users"}}]}]}]}]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	got, err := store.GetTrace(req.Context(), "owner-a", "dddddddddddddddddddddddddddddddd", 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
	span := got.Spans[0]
	if strings.Contains(fmt.Sprintf("%#v", span), "hunter2") {
		t.Fatalf("secret stored: %#v", span)
	}
	if !span.Sanitized || span.Body != "SELECT users" || span.Attributes["db.query.text"] != "SELECT * FROM users WHERE token=?" {
		t.Fatalf("span=%#v", span)
	}
}

func TestOTLPHTTPMultiServiceTraceKeepsParentLinks(t *testing.T) {
	srv, store, token := newOTLPHTTP(t)
	body := []byte(`{"resourceSpans":[
	{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"apm-java"}}]},"scopeSpans":[{"spans":[
	{"traceId":"cccccccccccccccccccccccccccccccc","spanId":"aaaaaaaaaaaaaaaa","name":"GET /pay","kind":2,"startTimeUnixNano":"1766750400000000000","endTimeUnixNano":"1766750400020000000"}]}]},
	{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"apm-go"}}]},"scopeSpans":[{"spans":[
	{"traceId":"cccccccccccccccccccccccccccccccc","spanId":"bbbbbbbbbbbbbbbb","parentSpanId":"aaaaaaaaaaaaaaaa","name":"GET /ok","kind":2,"startTimeUnixNano":"1766750400005000000","endTimeUnixNano":"1766750400010000000"}]}]}
	]}`)
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	page, err := usecases.NewAPMQuery(store).Trace(req.Context(), "owner-a", "cccccccccccccccccccccccccccccccc", "")
	if err != nil || len(page.Spans) != 2 || page.Spans[1].ParentStatus != "resolved" || page.Spans[1].Service.Name != "apm-go" {
		t.Fatalf("page=%+v err=%v", page, err)
	}
	if _, err := usecases.NewAPMQuery(store).Trace(req.Context(), "owner-b", "cccccccccccccccccccccccccccccccc", ""); err == nil {
		t.Fatal("foreign owner read the trace")
	}
}

func newOTLPHTTP(t *testing.T) (*otlp.HTTPServer, *memory.TelemetryRepository, string) {
	t.Helper()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	return otlp.NewHTTPServer(ingest), store, issued.Token
}
