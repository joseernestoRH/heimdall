package otlp_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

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
	metric := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},{"key":"trace.id","value":{"stringValue":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration"}]}]}]}`)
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
