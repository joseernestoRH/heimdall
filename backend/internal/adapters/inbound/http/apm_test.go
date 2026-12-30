package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

type apmFixture struct {
	srv    *Server
	token  string
	now    time.Time
	ingest *usecases.TelemetryIngest
}

// newAPMFixture ingests OTLP/JSON for owner-a and serves the query API.
func newAPMFixture(t *testing.T) apmFixture {
	t.Helper()
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	api, _ := newTestMonitorAPI(t)
	ingest := usecases.NewTelemetryIngest(creds, store)
	fixture := apmFixture{
		srv: NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
			Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
			APM:       usecases.NewAPMQuery(store),
		}),
		token:  issued.Token,
		now:    time.Now().UTC().Truncate(time.Second),
		ingest: ingest,
	}

	point := func(instance, status string, counts string, count int) string {
		return fmt.Sprintf(`{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},
		{"key":"service.namespace","value":{"stringValue":"shop"}},{"key":"service.instance.id","value":{"stringValue":%q}},
		{"key":"process.command_line","value":{"stringValue":"java -Dpassword=hunter2"}}]},
		"scopeMetrics":[{"metrics":[{"name":"http.server.request.duration","unit":"s","histogram":{"aggregationTemporality":1,"dataPoints":[{
		"startTimeUnixNano":"%d","timeUnixNano":"%d","count":"%d","sum":1.5,"explicitBounds":[0.1,0.2,0.5,1],"bucketCounts":%s,
		"attributes":[{"key":"http.request.method","value":{"stringValue":"GET"}},{"key":"http.route","value":{"stringValue":"/pay"}},
		{"key":"http.response.status_code","value":{"intValue":%q}}]}]}}]}]}`,
			instance, fixture.now.Add(-60*time.Second).UnixNano(), fixture.now.Add(-20*time.Second).UnixNano(), count, counts, status)
	}
	body := `{"resourceMetrics":[` + strings.Join([]string{
		point("a", "200", `["85","43","10","5","0"]`, 143), point("a", "500", `["5","2","0","0","0"]`, 7),
		point("b", "200", `["57","43","28","10","4"]`, 142), point("b", "500", `["3","2","2","0","1"]`, 8),
	}, ",") + `]}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/v1/metrics", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+issued.Token)
	rec := httptest.NewRecorder()
	otlp.NewHTTPServer(ingest).Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("ingest status=%d body=%s", rec.Code, rec.Body.String())
	}
	return fixture
}

func (f apmFixture) target(path string, extra ...string) string {
	q := url.Values{"from": {f.now.Add(-time.Minute).Format(time.RFC3339)}, "to": {f.now.Format(time.RFC3339)}}
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return "/api/v1/apm/" + path + "?" + q.Encode()
}

// US1.1 through the whole path, with OTLP/JSON integer status codes.
func TestAPMRoutesReturnRED(t *testing.T) {
	f := newAPMFixture(t)
	spec := loadOpenAPISpec(t)

	rec := getAs(t, f.srv, "owner-a", f.target("red", "service", "checkout", "namespace", "shop"))
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("red status=%d body=%s", rec.Code, rec.Body.String())
	}
	spec.assertBody(t, "ApmRed", rec.Body.Bytes())
	var red apmREDResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &red); err != nil {
		t.Fatal(err)
	}
	// The fixture exports once every 40 s, so the short last step is merged.
	if red.Summary.Rate.Value == nil || *red.Summary.Rate.Value != 5 || *red.Summary.ErrorRatio.Value != 0.05 ||
		*red.Summary.P50.Value != 0.1 || !red.Summary.P99.AtLeast || len(red.Series) != 1 ||
		red.Series[0].Rate.Value == nil || *red.Series[0].Rate.Value != 5 {
		t.Fatalf("red=%s", rec.Body.String())
	}
	// The same hand-computed estimates as TestAccumulatorREDAcrossTwoInstances.
	for _, q := range []struct {
		name    string
		got     apmValueResponse
		want    float64
		atLeast bool
	}{
		{"p95", red.Summary.P95, 0.5 + 0.5*5.0/15.0, false},
		{"p99", red.Summary.P99, 1, true},
	} {
		if q.got.Status != "ok" || q.got.Value == nil || math.Abs(*q.got.Value-q.want) > 1e-9 || q.got.AtLeast != q.atLeast {
			t.Fatalf("%s=%+v want ok %v atLeast=%v", q.name, q.got, q.want, q.atLeast)
		}
	}

	for target, schema := range map[string]string{
		f.target("services"): "ApmServices",
		f.target("endpoints", "service", "checkout", "namespace", "shop"): "ApmEndpoints",
	} {
		rec = getAs(t, f.srv, "owner-a", target)
		if rec.Code != stdhttp.StatusOK {
			t.Fatalf("%s status=%d body=%s", target, rec.Code, rec.Body.String())
		}
		spec.assertBody(t, schema, rec.Body.Bytes())
		if strings.Contains(rec.Body.String(), "hunter2") {
			t.Fatalf("command line leaked: %s", rec.Body.String())
		}
	}
}

// US1.16
func TestAPMServicesCountUnidentifiedRecords(t *testing.T) {
	f := newAPMFixture(t)
	before := getAs(t, f.srv, "owner-a", f.target("services"))
	var baseline apmServicesResponse
	if err := json.Unmarshal(before.Body.Bytes(), &baseline); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"resourceMetrics":[{"resource":{"attributes":[]},"scopeMetrics":[{"metrics":[{"name":"http.server.request.duration","unit":"s","histogram":{"aggregationTemporality":1,"dataPoints":[{"startTimeUnixNano":"%d","timeUnixNano":"%d","count":"4","sum":1,"explicitBounds":[0.1],"bucketCounts":["4","0"],"attributes":[{"key":"http.response.status_code","value":{"intValue":"200"}}]}]}}]}]}]}`,
		f.now.Add(-40*time.Second).UnixNano(), f.now.Add(-10*time.Second).UnixNano())
	req := httptest.NewRequest(stdhttp.MethodPost, "/v1/metrics", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	ingested := httptest.NewRecorder()
	otlp.NewHTTPServer(f.ingest).Handler().ServeHTTP(ingested, req)
	if ingested.Code != stdhttp.StatusOK {
		t.Fatalf("ingest status=%d body=%s", ingested.Code, ingested.Body.String())
	}
	rec := getAs(t, f.srv, "owner-a", f.target("services"))
	var got apmServicesResponse
	if rec.Code != stdhttp.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("services status=%d body=%s", rec.Code, rec.Body.String())
	}
	if got.UnidentifiedRecords != 1 || len(got.Items) != len(baseline.Items) {
		t.Fatalf("services=%s", rec.Body.String())
	}
	if len(baseline.Items) == 0 || baseline.Items[0].Summary.Rate.Value == nil || got.Items[0].Summary.Rate.Value == nil ||
		*baseline.Items[0].Summary.Rate.Value != *got.Items[0].Summary.Rate.Value {
		t.Fatalf("identified RED changed: before=%s after=%s", before.Body.String(), rec.Body.String())
	}
	other := getAs(t, f.srv, "owner-b", f.target("services"))
	var foreign apmServicesResponse
	if other.Code != stdhttp.StatusOK || json.Unmarshal(other.Body.Bytes(), &foreign) != nil || foreign.UnidentifiedRecords != 0 {
		t.Fatalf("foreign=%d %s", other.Code, other.Body.String())
	}
}

// US1.10 and authorization.
func TestAPMRoutesDoNotRevealForeignServices(t *testing.T) {
	f := newAPMFixture(t)
	spec := loadOpenAPISpec(t)
	for _, path := range []string{"red", "endpoints"} {
		foreign := getAs(t, f.srv, "owner-b", f.target(path, "service", "checkout", "namespace", "shop"))
		missing := getAs(t, f.srv, "owner-b", f.target(path, "service", "nope", "namespace", "shop"))
		if foreign.Code != stdhttp.StatusNotFound || foreign.Body.String() != missing.Body.String() {
			t.Fatalf("%s foreign=%d %s missing=%s", path, foreign.Code, foreign.Body.String(), missing.Body.String())
		}
		spec.assertBody(t, "Error", foreign.Body.Bytes())
	}
	other := getAs(t, f.srv, "owner-b", f.target("services", "owner", "owner-a", "ownerId", "owner-a"))
	if other.Code != stdhttp.StatusOK || !strings.Contains(other.Body.String(), `"items":[]`) {
		t.Fatalf("owner parameter must be ignored: %d %s", other.Code, other.Body.String())
	}

	req := httptest.NewRequest(stdhttp.MethodGet, f.target("services"), nil)
	req.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusUnauthorized {
		t.Fatalf("ingest credential status=%d", rec.Code)
	}
	for _, target := range []string{
		"/api/v1/apm/trace-search?from=" + url.QueryEscape(f.now.Add(-time.Hour).Format(time.RFC3339)) + "&to=" + url.QueryEscape(f.now.Format(time.RFC3339)),
		"/api/v1/apm/traces/ffffffffffffffffffffffffffffffff",
		"/api/v1/apm/service-map?from=" + url.QueryEscape(f.now.Add(-time.Hour).Format(time.RFC3339)) + "&to=" + url.QueryEscape(f.now.Format(time.RFC3339)),
	} {
		req = httptest.NewRequest(stdhttp.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer "+f.token)
		rec = httptest.NewRecorder()
		f.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusUnauthorized {
			t.Fatalf("ingest credential %s status=%d", target, rec.Code)
		}
	}
}

func TestAPMRoutesRejectBadRequests(t *testing.T) {
	f := newAPMFixture(t)
	for name, target := range map[string]string{
		"no window":    "/api/v1/apm/services",
		"bad time":     "/api/v1/apm/services?from=yesterday&to=now",
		"no service":   f.target("red"),
		"bad step":     f.target("red", "service", "checkout", "step", "ten"),
		"huge step":    f.target("red", "service", "checkout", "step", "99999999999999"),
		"bad cursor":   f.target("services", "cursor", "%%%"),
		"long service": f.target("endpoints", "service", strings.Repeat("a", 256)),
	} {
		rec := getAs(t, f.srv, "owner-a", target)
		if rec.Code != stdhttp.StatusBadRequest {
			t.Fatalf("%s status=%d body=%s", name, rec.Code, rec.Body.String())
		}
	}
	req := httptest.NewRequest(stdhttp.MethodPost, f.target("services"), nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusMethodNotAllowed {
		t.Fatalf("post status=%d", rec.Code)
	}
}

func TestAPMErrorMapping(t *testing.T) {
	spec := loadOpenAPISpec(t)
	for _, tc := range []struct {
		err    error
		status int
	}{
		{usecases.ErrAPMTooBroad, stdhttp.StatusUnprocessableEntity},
		{usecases.ErrAPMBusy, stdhttp.StatusTooManyRequests},
		{context.DeadlineExceeded, stdhttp.StatusServiceUnavailable},
		{fmt.Errorf("clickhouse status 500: secret detail"), stdhttp.StatusServiceUnavailable},
	} {
		rec := httptest.NewRecorder()
		writeAPMError(rec, tc.err)
		if rec.Code != tc.status || strings.Contains(rec.Body.String(), "secret detail") {
			t.Fatalf("%v status=%d body=%s", tc.err, rec.Code, rec.Body.String())
		}
		spec.assertBody(t, "Error", rec.Body.Bytes())
	}
}

// US2.2: from a sample to its spans, without attributes, owner scoped.
func TestAPMRoutesReturnSampleTraces(t *testing.T) {
	f := newAPMFixture(t)
	spec := loadOpenAPISpec(t)
	start := f.now.Add(-30 * time.Second).UnixNano()
	const route = `{"key":"http.route","value":{"stringValue":"/pay"}},{"key":"http.request.method","value":{"stringValue":"GET"}}`
	const database = `{"key":"db.query.text","value":{"stringValue":"SELECT 'hunter2'"}},{"key":"db.system.name","value":{"stringValue":"postgresql"}}`
	span := func(id, parent, name, kind, attributes string, length int64) string {
		return fmt.Sprintf(`{"traceId":"0af7651916cd43dd8448eb211c80319c","spanId":%q,"parentSpanId":%q,"name":%q,"kind":%q,
		"startTimeUnixNano":"%d","endTimeUnixNano":"%d","attributes":[%s]}`, id, parent, name, kind, start, start+length, attributes)
	}
	body := `{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},
	{"key":"service.namespace","value":{"stringValue":"shop"}}]},"scopeSpans":[{"spans":[` +
		span("aaaaaaaaaaaaaaaa", "", "GET /pay", "SPAN_KIND_SERVER", route, int64(time.Second)) + "," +
		span("bbbbbbbbbbbbbbbb", "aaaaaaaaaaaaaaaa", "SELECT 'hunter2'", "SPAN_KIND_CLIENT", database, int64(time.Millisecond)) + `]}]}]}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/v1/traces", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	otlp.NewHTTPServer(f.ingest).Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("ingest status=%d body=%s", rec.Code, rec.Body.String())
	}

	rec = getAs(t, f.srv, "owner-a", f.target("traces", "service", "checkout", "namespace", "shop", "route", "/pay"))
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("samples status=%d body=%s", rec.Code, rec.Body.String())
	}
	spec.assertBody(t, "ApmSamples", rec.Body.Bytes())
	var samples apmSamplesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &samples); err != nil {
		t.Fatal(err)
	}
	if len(samples.Items) != 1 || samples.Items[0].Name != "GET /pay" || *samples.Items[0].Duration.Value != 1 {
		t.Fatalf("samples=%s", rec.Body.String())
	}

	rec = getAs(t, f.srv, "owner-a", "/api/v1/apm/traces/"+samples.Items[0].TraceID)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("trace status=%d body=%s", rec.Code, rec.Body.String())
	}
	spec.assertBody(t, "ApmTrace", rec.Body.Bytes())
	for _, forbidden := range []string{"hunter2", "attributes", "db.query"} {
		if strings.Contains(rec.Body.String(), forbidden) {
			t.Fatalf("trace exposes %q: %s", forbidden, rec.Body.String())
		}
	}
	var trace apmTraceResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &trace); err != nil {
		t.Fatal(err)
	}
	if len(trace.Spans) != 2 || trace.Spans[1].ParentSpanID != trace.Spans[0].SpanID || trace.Spans[1].Name != "postgresql" {
		t.Fatalf("trace=%s", rec.Body.String())
	}

	foreign := getAs(t, f.srv, "owner-b", "/api/v1/apm/traces/"+trace.TraceID)
	missing := getAs(t, f.srv, "owner-b", "/api/v1/apm/traces/ffffffffffffffffffffffffffffffff")
	if foreign.Code != stdhttp.StatusNotFound || foreign.Body.String() != missing.Body.String() {
		t.Fatalf("foreign=%d %s missing=%s", foreign.Code, foreign.Body.String(), missing.Body.String())
	}
	spec.assertBody(t, "Error", foreign.Body.Bytes())

	from := f.now.Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	to := f.now.Add(time.Minute).UTC().Format(time.RFC3339Nano)
	rec = getAs(t, f.srv, "owner-a", "/api/v1/apm/trace-search?from="+url.QueryEscape(from)+"&to="+url.QueryEscape(to))
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("search status=%d body=%s", rec.Code, rec.Body.String())
	}
	spec.assertBody(t, "ApmTraceSearch", rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), samples.Items[0].TraceID) || strings.Contains(rec.Body.String(), "hunter2") {
		t.Fatalf("search=%s", rec.Body.String())
	}
	foreignSearch := getAs(t, f.srv, "owner-b", "/api/v1/apm/trace-search?from="+url.QueryEscape(from)+"&to="+url.QueryEscape(to))
	if foreignSearch.Code != stdhttp.StatusOK || strings.Contains(foreignSearch.Body.String(), samples.Items[0].TraceID) {
		t.Fatalf("foreign search=%d %s", foreignSearch.Code, foreignSearch.Body.String())
	}

	rec = getAs(t, f.srv, "owner-a", "/api/v1/apm/service-map?from="+url.QueryEscape(from)+"&to="+url.QueryEscape(to))
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("map status=%d body=%s", rec.Code, rec.Body.String())
	}
	spec.assertBody(t, "ApmServiceMap", rec.Body.Bytes())
	if !strings.Contains(rec.Body.String(), `"name":"checkout"`) || strings.Contains(rec.Body.String(), "payments") {
		t.Fatalf("map=%s", rec.Body.String())
	}
	foreignMap := getAs(t, f.srv, "owner-b", "/api/v1/apm/service-map?from="+url.QueryEscape(from)+"&to="+url.QueryEscape(to))
	if foreignMap.Code != stdhttp.StatusOK || strings.Contains(foreignMap.Body.String(), `"name":"checkout"`) {
		t.Fatalf("foreign map=%d %s", foreignMap.Code, foreignMap.Body.String())
	}
}

func TestAPMServiceRequestSeparatesNoMethodFromAnyMethod(t *testing.T) {
	for raw, want := range map[string]bool{"route=%2Fa": false, "route=%2Fa&method=": true, "route=%2Fa&method=GET": false} {
		values, err := url.ParseQuery(raw)
		if err != nil {
			t.Fatal(err)
		}
		req, err := serviceRequest(values, usecases.APMRange{})
		if err != nil || req.NoMethod != want {
			t.Fatalf("%s noMethod=%t err=%v", raw, req.NoMethod, err)
		}
	}
}

func TestSpanNamesAreBoundedInResponses(t *testing.T) {
	name := apm.Span{Name: strings.Repeat("é", 4000), Sanitized: true}.DisplayName()
	if len(name) > apm.MaxIdentityBytes+len("…") || !utf8.ValidString(name) {
		t.Fatalf("len=%d", len(name))
	}
}

// US3 through the whole path: OTLP ingest, sanitizing and the three views.
func TestAPMRoutesReturnRuntimeExceptionsAndDatabase(t *testing.T) {
	f := newAPMFixture(t)
	spec := loadOpenAPISpec(t)
	start := f.now.Add(-30 * time.Second).UnixNano()
	resource := `"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout"}},
		{"key":"service.namespace","value":{"stringValue":"shop"}}]}`
	ingest := func(path, body string) {
		t.Helper()
		req := httptest.NewRequest(stdhttp.MethodPost, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+f.token)
		rec := httptest.NewRecorder()
		otlp.NewHTTPServer(f.ingest).Handler().ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusOK {
			t.Fatalf("ingest status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	ingest("/v1/traces", fmt.Sprintf(`{"resourceSpans":[{%s,"scopeSpans":[{"spans":[{"traceId":"0af7651916cd43dd8448eb211c80319c",
		"spanId":"aaaaaaaaaaaaaaaa","name":"SELECT orders","kind":"SPAN_KIND_CLIENT","status":{"code":2},
		"startTimeUnixNano":"%d","endTimeUnixNano":"%d",
		"attributes":[{"key":"db.system.name","value":{"stringValue":"postgresql"}},
		{"key":"db.query.text","value":{"stringValue":"SELECT * FROM orders WHERE name = 'hunter2'"}}],
		"events":[{"name":"exception","attributes":[{"key":"exception.type","value":{"stringValue":"java.sql.SQLException"}},
		{"key":"exception.message","value":{"stringValue":"no row 'hunter2'"}},
		{"key":"exception.stacktrace","value":{"stringValue":"java.sql.SQLException: hunter2\n\tat a.B.c(B.java:1)\n"}}]}]}]}]}]}`,
		resource, start, start+int64(2*time.Second)))
	ingest("/v1/metrics", fmt.Sprintf(`{"resourceMetrics":[{%s,"scopeMetrics":[{"metrics":[{"name":"jvm.memory.used","unit":"By",
		"gauge":{"dataPoints":[{"timeUnixNano":"%d","asInt":"1024",
		"attributes":[{"key":"jvm.memory.type","value":{"stringValue":"heap"}}]}]}}]}]}]}`, resource, start))

	get := func(view, schema string) string {
		t.Helper()
		rec := getAs(t, f.srv, "owner-a", f.target(view, "service", "checkout", "namespace", "shop"))
		if rec.Code != stdhttp.StatusOK {
			t.Fatalf("%s status=%d body=%s", view, rec.Code, rec.Body.String())
		}
		spec.assertBody(t, schema, rec.Body.Bytes())
		if strings.Contains(rec.Body.String(), "hunter2") {
			t.Fatalf("%s exposes a literal: %s", view, rec.Body.String())
		}
		foreign := getAs(t, f.srv, "owner-b", f.target(view, "service", "checkout", "namespace", "shop"))
		if foreign.Code != stdhttp.StatusNotFound {
			t.Fatalf("%s foreign=%d", view, foreign.Code)
		}
		return rec.Body.String()
	}

	var runtime apmRuntimeResponse
	if err := json.Unmarshal([]byte(get("runtime", "ApmRuntime")), &runtime); err != nil {
		t.Fatal(err)
	}
	if len(runtime.Series) != 1 || runtime.Series[0].Unit != "By" || runtime.Series[0].Labels["jvm.memory.type"] != "heap" ||
		len(runtime.Series[0].Points) != 1 || runtime.Series[0].Points[0].Value != 1024 {
		t.Fatalf("runtime=%+v", runtime)
	}
	var exceptions apmExceptionsResponse
	if err := json.Unmarshal([]byte(get("exceptions", "ApmExceptions")), &exceptions); err != nil {
		t.Fatal(err)
	}
	if len(exceptions.Items) != 1 || exceptions.Items[0].Message != "no row ?" || exceptions.Items[0].TraceID == "" ||
		exceptions.Items[0].StackTrace != "java.sql.SQLException\n\tat a.B.c(B.java:1)\n" {
		t.Fatalf("exceptions=%+v", exceptions)
	}
	var database apmDatabaseResponse
	if err := json.Unmarshal([]byte(get("database", "ApmDatabase")), &database); err != nil {
		t.Fatal(err)
	}
	if len(database.Items) != 1 || database.Items[0].Statement != "SELECT * FROM orders WHERE name = ?" ||
		database.Items[0].MaxDuration.Value == nil || *database.Items[0].MaxDuration.Value != 2 {
		t.Fatalf("database=%+v", database)
	}
	// The T013 queries return no exception data.
	for _, target := range []string{"/api/v1/telemetry/traces/0af7651916cd43dd8448eb211c80319c",
		"/api/v1/telemetry/traces/0af7651916cd43dd8448eb211c80319c/signals"} {
		rec := getAs(t, f.srv, "owner-a", target)
		if body := rec.Body.String(); rec.Code != stdhttp.StatusOK || strings.Contains(body, "exception") || strings.Contains(body, "a.B.c") {
			t.Fatalf("%s=%d %s", target, rec.Code, body)
		}
	}
}

// US1.9: a viewer can search and open a trace; an ingest credential cannot.
func TestAPMOIDCViewerCanSearchAndOpenTrace(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	iss, aud := "http://idp.test", "heimdall-api"
	verifier := &authn.StaticKeysVerifier{Issuer: iss, Audience: aud, Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("viewer-a", "owner-a", identity.RoleViewer)

	api, _ := newTestMonitorAPI(t)
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "java"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "tr-viewer", SpanID: "s1",
		Timestamp: now.Add(-time.Minute), Body: "GET /checkout", Sanitized: true,
		Span: &ports.SpanData{Kind: apm.KindServer, Status: apm.SpanOK, End: now.Add(-time.Minute).Add(time.Second)},
	}); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(":0", nil, api, AuthDeps{
		Mode: AuthModeOIDC, Verifier: verifier, Memberships: members,
	}, ServerOptions{
		Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
		APM:       usecases.NewAPMQuery(store),
	})

	from := url.QueryEscape(now.Add(-time.Hour).Format(time.RFC3339))
	to := url.QueryEscape(now.Add(time.Minute).Format(time.RFC3339))
	search := "/api/v1/apm/trace-search?from=" + from + "&to=" + to
	detail := "/api/v1/apm/traces/tr-viewer"
	mapped := "/api/v1/apm/service-map?from=" + from + "&to=" + to

	for _, target := range []string{search, detail, mapped} {
		req := httptest.NewRequest(stdhttp.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer "+issued.Token)
		req.Header.Set(ownerHeader, "owner-a")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusUnauthorized {
			t.Fatalf("ingest credential %s status=%d body=%s", target, rec.Code, rec.Body.String())
		}
	}

	viewer := mintOIDC(t, secret, iss, aud, "viewer-a")
	get := func(target string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(stdhttp.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer "+viewer)
		req.Header.Set(ownerHeader, "owner-a")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}
	if rec := get(search); rec.Code != stdhttp.StatusOK || !strings.Contains(rec.Body.String(), "tr-viewer") {
		t.Fatalf("viewer search status=%d body=%s", rec.Code, rec.Body.String())
	}
	if rec := get(detail); rec.Code != stdhttp.StatusOK || !strings.Contains(rec.Body.String(), `"spanId":"s1"`) {
		t.Fatalf("viewer detail status=%d body=%s", rec.Code, rec.Body.String())
	}
}
