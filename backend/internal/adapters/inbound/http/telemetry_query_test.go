package http

import (
	"bytes"
	"context"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"
	"time"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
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
	_ = store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "metric", ServiceName: "checkout", TraceID: "tr-java", SpanID: "s1", Timestamp: now,
		Body: "http.server.duration", MetricValue: 1.5, HasMetricValue: true,
		Attributes: map[string]string{"http.route": "/checkout"},
	})
	_ = store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "metric", ServiceName: "checkout", TraceID: "tr-java", SpanID: "s1", Timestamp: now,
		Body: "http.server.duration", MetricValue: 9.25, HasMetricValue: true,
		Attributes: map[string]string{"http.route": "/ready"},
	})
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
	if err := json.Unmarshal(rec.Body.Bytes(), &signals); err != nil || len(signals.Items) != 3 {
		t.Fatalf("signals body=%s err=%v", rec.Body.String(), err)
	}
	wantMetrics := map[float64]string{1.5: "/checkout", 9.25: "/ready"}
	sawMetrics := map[float64]bool{}
	for _, item := range signals.Items {
		if item["signal"] != "metric" {
			continue
		}
		if item["traceId"] != "tr-java" || item["spanId"] != "s1" || item["body"] != "http.server.duration" {
			t.Fatalf("metric correlation=%#v", item)
		}
		if item["timestamp"] != now.UTC().Format(time.RFC3339Nano) {
			t.Fatalf("metric timestamp=%#v", item["timestamp"])
		}
		value, ok := item["value"].(float64)
		if !ok {
			t.Fatalf("metric value=%#v", item["value"])
		}
		route, exists := wantMetrics[value]
		if !exists {
			t.Fatalf("unexpected metric value=%#v", item["value"])
		}
		attrs, _ := item["attributes"].(map[string]any)
		if attrs["http.route"] != route {
			t.Fatalf("metric labels=%#v", item["attributes"])
		}
		sawMetrics[value] = true
	}
	if !sawMetrics[1.5] || !sawMetrics[9.25] {
		t.Fatalf("signals missing metric datapoints: %s", rec.Body.String())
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

func TestTelemetryQueryReturnsOTLPMetricDatapointsForOwner(t *testing.T) {
	api, _ := newTestMonitorAPI(t)
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	if issued.Token == "" {
		t.Fatal("owner A ingest credential missing token")
	}
	ingest := usecases.NewTelemetryIngest(creds, store)
	otlpSrv := otlp.NewHTTPServer(ingest)

	const traceID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	metric := []byte(`{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}}]},"scopeMetrics":[{"metrics":[{"name":"http.server.duration","gauge":{"dataPoints":[{"asDouble":1.5,"timeUnixNano":"1766750400000000000","attributes":[{"key":"http.route","value":{"stringValue":"/checkout"}},{"key":"trace.id","value":{"stringValue":"` + traceID + `"}}]},{"asDouble":9.25,"timeUnixNano":"1766750401000000000","attributes":[{"key":"http.route","value":{"stringValue":"/health"}},{"key":"trace.id","value":{"stringValue":"` + traceID + `"}}]}]}}]}]}]}`)
	ingestReq := httptest.NewRequest(stdhttp.MethodPost, "/v1/metrics", bytes.NewReader(metric))
	ingestReq.Header.Set("Content-Type", "application/json")
	ingestReq.Header.Set("Authorization", "Bearer "+issued.Token)
	ingestRec := httptest.NewRecorder()
	otlpSrv.Handler().ServeHTTP(ingestRec, ingestReq)
	if ingestRec.Code != stdhttp.StatusOK {
		t.Fatalf("otlp metrics status=%d body=%s", ingestRec.Code, ingestRec.Body.String())
	}

	srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
		Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
	})
	req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/"+traceID+"/signals", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("owner signals status=%d body=%s", rec.Code, rec.Body.String())
	}
	var signals struct {
		TraceID string           `json:"traceId"`
		Items   []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &signals); err != nil || signals.TraceID != traceID || len(signals.Items) != 2 {
		t.Fatalf("signals body=%s err=%v", rec.Body.String(), err)
	}

	want := map[float64]struct {
		route string
		ts    string
	}{
		1.5:  {route: "/checkout", ts: time.Unix(0, 1766750400000000000).UTC().Format(time.RFC3339Nano)},
		9.25: {route: "/health", ts: time.Unix(0, 1766750401000000000).UTC().Format(time.RFC3339Nano)},
	}
	saw := map[float64]bool{}
	for _, item := range signals.Items {
		if item["signal"] != "metric" {
			continue
		}
		if item["traceId"] != traceID || item["body"] != "http.server.duration" {
			t.Fatalf("metric correlation=%#v", item)
		}
		value, ok := item["value"].(float64)
		if !ok {
			t.Fatalf("metric value=%#v", item["value"])
		}
		expected, exists := want[value]
		if !exists {
			t.Fatalf("unexpected metric value=%#v", item["value"])
		}
		if item["timestamp"] != expected.ts {
			t.Fatalf("metric timestamp=%#v want %s", item["timestamp"], expected.ts)
		}
		attrs, _ := item["attributes"].(map[string]any)
		if attrs["http.route"] != expected.route {
			t.Fatalf("metric labels=%#v", item["attributes"])
		}
		saw[value] = true
	}
	if !saw[1.5] || !saw[9.25] {
		t.Fatalf("signals missing metric datapoints: %s", rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/"+traceID+"/signals", nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("foreign signals status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestTelemetryQueryOIDCRejectsIngestCredentialAndAllowsMember(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	iss, aud := "http://idp.test", "heimdall-api"
	verifier := &authn.StaticKeysVerifier{Issuer: iss, Audience: aud, Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("user-a", "owner-a", identity.RoleOperator)

	api, _ := newTestMonitorAPI(t)
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "tr-oidc", SpanID: "s1", Timestamp: now, Body: "GET /checkout"})
	srv := NewServer(":0", nil, api, AuthDeps{
		Mode: AuthModeOIDC, Verifier: verifier, Memberships: members,
	}, ServerOptions{
		Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
	})

	req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-oidc", nil)
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusUnauthorized {
		t.Fatalf("ingest credential OIDC query status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-oidc/signals", nil)
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusUnauthorized {
		t.Fatalf("ingest credential OIDC signals status=%d body=%s", rec.Code, rec.Body.String())
	}

	member := mintOIDC(t, secret, iss, aud, "user-a")
	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-oidc", nil)
	req.Header.Set("Authorization", "Bearer "+member)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("member OIDC query status=%d body=%s", rec.Code, rec.Body.String())
	}
}
