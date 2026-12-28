package otlp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/telemetry"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func TestTwoOwnersWithCheckoutStayIsolated(t *testing.T) {
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	a, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java-a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-b", Name: "java-b"})
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewTelemetryRepository()
	srv := otlp.NewHTTPServer(usecases.NewTelemetryIngest(creds, store))
	postTrace(t, srv, a.Token, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "")
	postTrace(t, srv, b.Token, "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", "")
	if _, err := store.GetTrace(context.Background(), "owner-a", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", 10); err == nil {
		t.Fatal("owner-a read owner-b trace")
	}
	if _, err := store.GetTrace(context.Background(), "owner-b", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("owner-b read owner-a trace")
	}
	gotA, err := store.GetTrace(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || gotA.Spans[0].ServiceName != "checkout" {
		t.Fatalf("owner-a=%#v err=%v", gotA, err)
	}

	spoof := traceBody("cccccccccccccccccccccccccccccccc", "owner-b")
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(spoof))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+a.Token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("spoof status=%d", rec.Code)
	}
	if _, err := store.GetTrace(context.Background(), "owner-b", "cccccccccccccccccccccccccccccccc", 10); err == nil {
		t.Fatal("spoofed tenant was stored")
	}

	headerSpoof := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(traceBody("dddddddddddddddddddddddddddddddd", "")))
	headerSpoof.Header.Set("Content-Type", "application/json")
	headerSpoof.Header.Set("Authorization", "Bearer "+a.Token)
	headerSpoof.Header.Set("X-Heimdall-Owner-Id", "owner-b")
	headerRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(headerRec, headerSpoof)
	if headerRec.Code != http.StatusForbidden {
		t.Fatalf("header spoof status=%d", headerRec.Code)
	}
	if _, err := store.GetTrace(context.Background(), "owner-b", "dddddddddddddddddddddddddddddddd", 10); err == nil {
		t.Fatal("header-spoofed tenant was stored")
	}
}

func TestTwoOwnersStayIsolatedOnClickHouse(t *testing.T) {
	store := openClickHouseStore(t)
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	a, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java-a"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-b", Name: "java-b"})
	if err != nil {
		t.Fatal(err)
	}
	srv := otlp.NewHTTPServer(usecases.NewTelemetryIngest(creds, store))
	now := time.Now().UTC()
	traceA := fmt.Sprintf("%032x", now.UnixNano())
	traceB := fmt.Sprintf("%032x", now.UnixNano()+1)
	postTraceAt(t, srv, a.Token, traceA, now)
	postTraceAt(t, srv, b.Token, traceB, now)
	if _, err := store.GetTrace(context.Background(), "owner-a", traceB, 10); err == nil {
		t.Fatal("owner-a read owner-b clickhouse trace")
	}
	if _, err := store.GetTrace(context.Background(), "owner-b", traceA, 10); err == nil {
		t.Fatal("owner-b read owner-a clickhouse trace")
	}
	gotA, err := store.GetTrace(context.Background(), "owner-a", traceA, 10)
	if err != nil || len(gotA.Spans) == 0 || gotA.Spans[0].ServiceName != "checkout" || gotA.Spans[0].OwnerID != "owner-a" {
		t.Fatalf("owner-a=%#v err=%v", gotA, err)
	}
	gotB, err := store.GetTrace(context.Background(), "owner-b", traceB, 10)
	if err != nil || len(gotB.Spans) == 0 || gotB.Spans[0].OwnerID != "owner-b" {
		t.Fatalf("owner-b=%#v err=%v", gotB, err)
	}
}

func openClickHouseStore(t *testing.T) ports.TelemetryStore {
	t.Helper()
	endpoint := os.Getenv("HEIMDALL_CLICKHOUSE_HTTP")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:18123"
	}
	store, err := telemetry.Open(telemetry.Config{
		Endpoint: endpoint, Database: "heimdall", Username: "heimdall", Password: "local-compare",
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

func postTrace(t *testing.T, srv *otlp.HTTPServer, token, traceID, ownerAttr string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(traceBody(traceID, ownerAttr)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func postTraceAt(t *testing.T, srv *otlp.HTTPServer, token, traceID string, ts time.Time) {
	t.Helper()
	body := traceBody(traceID, "")
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatal(err)
	}
	spans := payload["resourceSpans"].([]any)[0].(map[string]any)["scopeSpans"].([]any)[0].(map[string]any)["spans"].([]any)
	span := spans[0].(map[string]any)
	span["startTimeUnixNano"] = fmt.Sprintf("%d", ts.UnixNano())
	span["endTimeUnixNano"] = fmt.Sprintf("%d", ts.Add(5*time.Millisecond).UnixNano())
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func traceBody(traceID, ownerAttr string) []byte {
	attrs := []any{map[string]any{"key": "service.name", "value": map[string]any{"stringValue": "checkout"}}}
	if ownerAttr != "" {
		attrs = append(attrs, map[string]any{"key": "heimdall.owner_id", "value": map[string]any{"stringValue": ownerAttr}})
	}
	raw, _ := json.Marshal(map[string]any{"resourceSpans": []any{map[string]any{
		"resource": map[string]any{"attributes": attrs},
		"scopeSpans": []any{map[string]any{"spans": []any{map[string]any{
			"traceId": traceID, "spanId": "bbbbbbbbbbbbbbbb", "name": "GET /checkout",
			"startTimeUnixNano": "1766750400000000000", "endTimeUnixNano": "1766750400005000000",
		}}}},
	}}})
	return raw
}
