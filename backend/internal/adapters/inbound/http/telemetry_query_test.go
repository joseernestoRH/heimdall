package http

import (
	"context"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func TestTelemetryQueryRejectsIngestCredentialAndForeignOwner(t *testing.T) {
	api, _ := newTestMonitorAPI(t)
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "tr-1", SpanID: "s1", Timestamp: now, Body: "GET /checkout"})
	srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
		Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
	})

	req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-1", nil)
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusUnauthorized {
		t.Fatalf("ingest credential query status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-1", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("owner query status=%d body=%s", rec.Code, rec.Body.String())
	}
	var trace map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &trace); err != nil || trace["traceId"] != "tr-1" {
		t.Fatalf("trace body=%s err=%v", rec.Body.String(), err)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-1", nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("foreign query status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-1/signals", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("signals status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestTelemetryQueryReturnsOwnerTraceAndCorrelatedSignals(t *testing.T) {
	api, _ := newTestMonitorAPI(t)
	store := memory.NewTelemetryRepository()
	now := time.Now().UTC()
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "tr-java", SpanID: "s1", Timestamp: now, Body: "GET /checkout"})
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "metric", ServiceName: "checkout", TraceID: "tr-java", SpanID: "s1", Timestamp: now, Body: "http.server.duration"})
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", TraceID: "tr-java", SpanID: "s1", Timestamp: now, Body: "ok"})
	srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
		Telemetry: &TelemetryAPI{Query: usecases.NewTelemetryQuery(store, 1000)},
	})

	req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-java", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("trace status=%d body=%s", rec.Code, rec.Body.String())
	}
	var trace struct {
		TraceID string           `json:"traceId"`
		Spans   []map[string]any `json:"spans"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &trace); err != nil || trace.TraceID != "tr-java" || len(trace.Spans) != 1 {
		t.Fatalf("trace body=%s err=%v", rec.Body.String(), err)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-java/signals", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("signals status=%d body=%s", rec.Code, rec.Body.String())
	}
	var signals struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &signals); err != nil || len(signals.Items) != 2 {
		t.Fatalf("signals body=%s err=%v", rec.Body.String(), err)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-java", nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("foreign status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-java/signals", nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("foreign signals status=%d body=%s", rec.Code, rec.Body.String())
	}
}
