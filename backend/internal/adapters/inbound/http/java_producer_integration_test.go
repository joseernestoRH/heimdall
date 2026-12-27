package http

import (
	"context"
	"encoding/json"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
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

func TestJavaProducerTraceRetrieval(t *testing.T) {
	if os.Getenv("HEIMDALL_RUN_JAVA_PRODUCER") != "1" {
		t.Skip("set HEIMDALL_RUN_JAVA_PRODUCER=1 to run the local Java producer fixture")
	}
	store := openJavaProducerStore(t)
	api, _ := newTestMonitorAPI(t)
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	ingest := usecases.NewTelemetryIngest(creds, store)
	otlpLn, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	otlpSrv := &stdhttp.Server{Handler: otlp.NewHTTPServer(ingest).Handler(), ReadHeaderTimeout: 5 * time.Second}
	go otlpSrv.Serve(otlpLn)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = otlpSrv.Shutdown(ctx)
	})
	_, port, err := net.SplitHostPort(otlpLn.Addr().String())
	if err != nil {
		t.Fatal(err)
	}

	image := "heimdall-java-producer:local"
	build := exec.Command("docker", "build", "-t", image, "../../../../../infrastructure/local/telemetry/java-producer")
	build.Stdout = os.Stdout
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatalf("build java producer: %v", err)
	}
	run := exec.Command("docker", "run", "--rm",
		"--add-host=host.docker.internal:host-gateway",
		"-e", "OTEL_SERVICE_NAME=checkout",
		"-e", "OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf",
		"-e", "OTEL_EXPORTER_OTLP_ENDPOINT=http://host.docker.internal:"+port,
		"-e", "OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer "+issued.Token,
		"-e", "OTEL_TRACES_EXPORTER=otlp",
		"-e", "OTEL_METRICS_EXPORTER=otlp",
		"-e", "OTEL_LOGS_EXPORTER=otlp",
		"-e", "OTEL_METRIC_EXPORT_INTERVAL=1000",
		"-e", "OTEL_BSP_SCHEDULE_DELAY=200",
		"-e", "OTEL_BLRP_SCHEDULE_DELAY=200",
		image,
	)
	out, err := run.CombinedOutput()
	if err != nil {
		t.Fatalf("java producer: %v\n%s", err, out)
	}
	traceID := parseProducerTraceID(string(out))
	if traceID == "" {
		t.Fatalf("producer did not print a trace id:\n%s", out)
	}

	deadline := time.Now().Add(20 * time.Second)
	var got ports.Trace
	for time.Now().Before(deadline) {
		got, err = store.GetTrace(context.Background(), "owner-a", traceID, 1000)
		if err == nil && len(got.Spans) > 0 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil || len(got.Spans) == 0 {
		t.Fatalf("owner-a trace missing: %#v err=%v", got, err)
	}
	signals, err := store.ListSignals(context.Background(), "owner-a", traceID, 1000)
	if err != nil {
		t.Fatalf("correlated signals err=%v", err)
	}
	var sawMetric, sawLog bool
	for _, signal := range signals {
		if signal.TraceID != traceID {
			t.Fatalf("signal trace mismatch: %#v", signal)
		}
		switch signal.Signal {
		case "metric":
			if signal.Body == "http.server.duration" {
				if !signal.HasMetricValue || signal.MetricValue < 1 || signal.Timestamp.IsZero() {
					t.Fatalf("java metric missing value or timestamp: %#v", signal)
				}
				if signal.Attributes["http.route"] != "/checkout" {
					t.Fatalf("java metric labels=%#v", signal.Attributes)
				}
				sawMetric = true
			}
		case "log":
			if signal.Body == "checkout ok" {
				sawLog = true
			}
		}
	}
	if !sawMetric || !sawLog {
		t.Fatalf("correlated metric=%t log=%t signals=%#v", sawMetric, sawLog, signals)
	}

	srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
		Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
	})
	req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/"+traceID, nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("owner query status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["traceId"] != traceID {
		t.Fatalf("trace body=%s err=%v", rec.Body.String(), err)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/"+traceID, nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("foreign query status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/"+traceID+"/signals", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("owner signals status=%d body=%s", rec.Code, rec.Body.String())
	}
	var queried struct {
		TraceID string           `json:"traceId"`
		Items   []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &queried); err != nil || queried.TraceID != traceID {
		t.Fatalf("owner signals body=%s err=%v", rec.Body.String(), err)
	}
	var sawQueriedMetric, sawQueriedLog bool
	for _, item := range queried.Items {
		if item["traceId"] != traceID {
			t.Fatalf("queried signal trace mismatch: %#v", item)
		}
		switch item["signal"] {
		case "metric":
			if item["body"] != "http.server.duration" {
				continue
			}
			value, ok := item["value"].(float64)
			if !ok || value < 1 {
				t.Fatalf("queried java metric value=%#v", item["value"])
			}
			if ts, _ := item["timestamp"].(string); ts == "" {
				t.Fatalf("queried java metric missing timestamp: %#v", item)
			}
			attrs, _ := item["attributes"].(map[string]any)
			if attrs["http.route"] != "/checkout" {
				t.Fatalf("queried java metric labels=%#v", item["attributes"])
			}
			sawQueriedMetric = true
		case "log":
			if item["body"] == "checkout ok" {
				sawQueriedLog = true
			}
		}
	}
	if !sawQueriedMetric || !sawQueriedLog {
		t.Fatalf("owner query metric=%t log=%t body=%s", sawQueriedMetric, sawQueriedLog, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/"+traceID+"/signals", nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("foreign signals status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func openJavaProducerStore(t *testing.T) ports.TelemetryStore {
	t.Helper()
	endpoint := os.Getenv("HEIMDALL_CLICKHOUSE_HTTP")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:18123"
	}
	store, err := telemetry.Open(telemetry.Config{Endpoint: endpoint, Database: "heimdall", Username: "heimdall", Password: "local-compare"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := store.Ping(ctx); err != nil {
		t.Fatalf("clickhouse required for java producer: %v", err)
	}
	if err := store.EnsureSchema(ctx); err != nil {
		t.Fatal(err)
	}
	return store
}

func parseProducerTraceID(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "TRACE_ID=") {
			return strings.TrimPrefix(line, "TRACE_ID=")
		}
	}
	return ""
}
