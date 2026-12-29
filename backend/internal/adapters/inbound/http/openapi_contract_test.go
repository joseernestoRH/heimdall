package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	stdhttp "net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

const openAPIPath = "../../../../../docs/api/openapi.yaml"

// openAPISpec validates real JSON responses against docs/api/openapi.yaml schemas.
// It enforces required fields, types, nullability, enums, date-time format and
// rejects properties that the schema does not declare (catches spec drift).
type openAPISpec struct {
	schemas map[string]any
}

func loadOpenAPISpec(t *testing.T) openAPISpec {
	t.Helper()
	raw, err := os.ReadFile(openAPIPath)
	if err != nil {
		t.Fatalf("read openapi: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse openapi: %v", err)
	}
	components, _ := doc["components"].(map[string]any)
	schemas, _ := components["schemas"].(map[string]any)
	if len(schemas) == 0 {
		t.Fatal("openapi has no component schemas")
	}
	return openAPISpec{schemas: schemas}
}

func (s openAPISpec) assertBody(t *testing.T, schemaName string, body []byte) {
	t.Helper()
	schema, ok := s.schemas[schemaName].(map[string]any)
	if !ok {
		t.Fatalf("schema %q not found in openapi", schemaName)
	}
	var value any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&value); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if errs := s.validate(value, schema, "$"); len(errs) > 0 {
		t.Fatalf("response does not match %s:\n  %s\nbody=%s", schemaName, strings.Join(errs, "\n  "), body)
	}
}

func (s openAPISpec) resolve(schema map[string]any) map[string]any {
	ref, ok := schema["$ref"].(string)
	if !ok {
		return schema
	}
	name := strings.TrimPrefix(ref, "#/components/schemas/")
	resolved, _ := s.schemas[name].(map[string]any)
	return resolved
}

func (s openAPISpec) validate(value any, schema map[string]any, path string) []string {
	schema = s.resolve(schema)
	if schema == nil {
		return []string{path + ": unresolved schema"}
	}
	if value == nil {
		if nullable, _ := schema["nullable"].(bool); nullable {
			return nil
		}
		return []string{path + ": null is not allowed"}
	}
	var errs []string
	if all, ok := schema["allOf"].([]any); ok {
		for _, sub := range all {
			if m, ok := sub.(map[string]any); ok {
				errs = append(errs, s.validate(value, m, path)...)
			}
		}
	}
	if enum, ok := schema["enum"].([]any); ok {
		found := false
		for _, e := range enum {
			if fmt.Sprint(e) == fmt.Sprint(value) {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, fmt.Sprintf("%s: %v not in enum %v", path, value, enum))
		}
	}
	typ, _ := schema["type"].(string)
	switch typ {
	case "string":
		str, ok := value.(string)
		if !ok {
			return append(errs, path+": want string")
		}
		if schema["format"] == "date-time" {
			if _, err := time.Parse(time.RFC3339Nano, str); err != nil {
				errs = append(errs, path+": invalid date-time")
			}
		}
	case "integer", "number":
		num, ok := value.(json.Number)
		if !ok {
			return append(errs, path+": want "+typ)
		}
		f, err := num.Float64()
		if err != nil {
			return append(errs, path+": invalid number")
		}
		if typ == "integer" && f != math.Trunc(f) {
			errs = append(errs, path+": want integer")
		}
		if min, ok := toFloat(schema["minimum"]); ok && f < min {
			errs = append(errs, fmt.Sprintf("%s: %v < minimum %v", path, f, min))
		}
		if max, ok := toFloat(schema["maximum"]); ok && f > max {
			errs = append(errs, fmt.Sprintf("%s: %v > maximum %v", path, f, max))
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			errs = append(errs, path+": want boolean")
		}
	case "array":
		arr, ok := value.([]any)
		if !ok {
			return append(errs, path+": want array")
		}
		items, _ := schema["items"].(map[string]any)
		for i, v := range arr {
			errs = append(errs, s.validate(v, items, fmt.Sprintf("%s[%d]", path, i))...)
		}
	case "object":
		obj, ok := value.(map[string]any)
		if !ok {
			return append(errs, path+": want object")
		}
		props, _ := schema["properties"].(map[string]any)
		required, _ := schema["required"].([]any)
		for _, r := range required {
			if _, present := obj[fmt.Sprint(r)]; !present {
				errs = append(errs, fmt.Sprintf("%s: missing required %q", path, r))
			}
		}
		for key, v := range obj {
			sub, declared := props[key].(map[string]any)
			if !declared {
				// A schema for additional properties declares a string map.
				sub, declared = schema["additionalProperties"].(map[string]any)
			}
			if !declared {
				errs = append(errs, fmt.Sprintf("%s: undeclared property %q", path, key))
				continue
			}
			errs = append(errs, s.validate(v, sub, path+"."+key)...)
		}
	}
	return errs
}

func toFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case float64:
		return n, true
	}
	return 0, false
}

func TestOpenAPIContract_RealResponses(t *testing.T) {
	spec := loadOpenAPISpec(t)
	srv, repo, checks := newTestHistoryServer(t, stubClock{now: historyClockNow})
	seedHistoryMonitor(t, repo, "m1", "owner-a", true)
	seedHistoryMonitor(t, repo, "m-empty", "owner-a", false)
	seedHistoryCheck(t, checks, "m1", 3*time.Minute, check.Healthy(200, 80*time.Millisecond, historyClockNow))
	status503 := 503
	seedHistoryCheck(t, checks, "m1", 2*time.Minute, check.Unhealthy(check.ReasonHTTP5xx, &status503, 40*time.Millisecond, historyClockNow))
	seedHistoryCheck(t, checks, "m1", time.Minute, check.Unhealthy(check.ReasonDNS, nil, 0, historyClockNow))

	cases := []struct {
		name   string
		target string
		status int
		schema string
	}{
		{"get monitor", "/api/v1/monitors/m1", stdhttp.StatusOK, "Monitor"},
		{"get paused monitor", "/api/v1/monitors/m-empty", stdhttp.StatusOK, "Monitor"},
		{"list monitors", "/api/v1/monitors", stdhttp.StatusOK, "MonitorList"},
		{"list checks", "/api/v1/monitors/m1/checks?limit=2", stdhttp.StatusOK, "CheckList"},
		{"list checks empty", "/api/v1/monitors/m-empty/checks", stdhttp.StatusOK, "CheckList"},
		{"summary with data", "/api/v1/monitors/m1/summary?window=1h", stdhttp.StatusOK, "MonitorSummary"},
		{"summary empty paused", "/api/v1/monitors/m-empty/summary?window=7d", stdhttp.StatusOK, "MonitorSummary"},
		{"not found error", "/api/v1/monitors/nope/summary", stdhttp.StatusNotFound, "Error"},
		{"validation error", "/api/v1/monitors/m1/summary?window=2h", stdhttp.StatusBadRequest, "Error"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := getAs(t, srv, "owner-a", tc.target)
			if rec.Code != tc.status {
				t.Fatalf("status=%d want %d body=%s", rec.Code, tc.status, rec.Body.String())
			}
			spec.assertBody(t, tc.schema, rec.Body.Bytes())
		})
	}

	t.Run("summary unknown and truncated", func(t *testing.T) {
		srv, repo := newTestSummaryServer(t, stubClock{now: historyClockNow}, stallingChecks{}, 7*24*time.Hour,
			usecases.HistoryLimits{StatusTimeout: 10 * time.Millisecond, SummaryTimeout: 10 * time.Millisecond})
		seedHistoryMonitor(t, repo, "m1", "owner-a", true)
		rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary")
		if rec.Code != stdhttp.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		spec.assertBody(t, "MonitorSummary", rec.Body.Bytes())
	})

	t.Run("summary retention limited", func(t *testing.T) {
		clk := stubClock{now: historyClockNow}
		checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
		srv, repo := newTestSummaryServer(t, clk, checks, 24*time.Hour, usecases.HistoryLimits{})
		seedHistoryMonitor(t, repo, "m1", "owner-a", true)
		seedHistoryCheck(t, checks, "m1", time.Hour, check.Healthy(200, 1500*time.Microsecond, historyClockNow))
		rec := getAs(t, srv, "owner-a", "/api/v1/monitors/m1/summary?window=7d")
		if rec.Code != stdhttp.StatusOK {
			t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
		}
		spec.assertBody(t, "MonitorSummary", rec.Body.Bytes())
	})

	t.Run("incident reads", func(t *testing.T) {
		srv, monitors, incidents := newTestIncidentServer(t)
		seedHistoryMonitor(t, monitors, "m1", "owner-a", true)
		old := openIncident(t, incidents, "owner-a", "m1", historyClockNow.Add(-3*time.Hour), true)
		resolveIncident(t, incidents, old, historyClockNow.Add(-2*time.Hour))
		openIncident(t, incidents, "owner-a", "m1", historyClockNow.Add(-time.Hour), false)
		orphan := openIncident(t, incidents, "owner-a", "deleted-monitor", historyClockNow.Add(-time.Hour), false)
		for _, tc := range []struct{ target, schema string }{
			{"/api/v1/incidents", "IncidentList"},
			{"/api/v1/incidents?status=resolved&limit=1", "IncidentList"},
			{"/api/v1/incidents/" + url.PathEscape(old.ID), "IncidentDetail"},
			{"/api/v1/incidents/" + url.PathEscape(orphan.ID), "IncidentDetail"},
			{"/api/v1/monitors/m1/incidents?window=7d", "MonitorIncidentList"},
		} {
			rec := getAs(t, srv, "owner-a", tc.target)
			if rec.Code != stdhttp.StatusOK {
				t.Fatalf("%s status=%d body=%s", tc.target, rec.Code, rec.Body.String())
			}
			spec.assertBody(t, tc.schema, rec.Body.Bytes())
		}
		rec := getAs(t, srv, "owner-b", "/api/v1/incidents/"+url.PathEscape(old.ID))
		if rec.Code != stdhttp.StatusNotFound {
			t.Fatalf("cross-owner status=%d", rec.Code)
		}
		spec.assertBody(t, "Error", rec.Body.Bytes())
		schema := spec.schemas["Incident"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		if _, ok := props["locationId"]; !ok {
			t.Fatal("Incident schema must declare locationId")
		}
		list := decode(t, getAs(t, srv, "owner-a", "/api/v1/incidents").Body.Bytes())
		item := list["items"].([]any)[0].(map[string]any)
		if item["locationId"] != "public" {
			t.Fatalf("legacy/public incident locationId=%v", item["locationId"])
		}
	})

	t.Run("overview", func(t *testing.T) {
		srv, monitors, checks, incidents := newTestOverviewServer(t, usecases.OverviewLimits{})
		seedHistoryMonitor(t, monitors, "m1", "owner-a", true)
		seedHistoryMonitor(t, monitors, "m-paused", "owner-a", false)
		seedHistoryMonitor(t, monitors, "m-pending", "owner-a", true)
		seedHistoryCheck(t, checks, "m1", 2*time.Minute, check.Healthy(200, 80*time.Millisecond, historyClockNow))
		seedHistoryCheck(t, checks, "m1", time.Minute, check.Unhealthy(check.ReasonTimeout, nil, 2*time.Second, historyClockNow))
		openIncident(t, incidents, "owner-a", "m1", historyClockNow.Add(-time.Minute), false)
		for _, target := range []string{"/api/v1/overview", "/api/v1/overview?window=7d&limit=1", "/api/v1/overview?window=1h"} {
			rec := getAs(t, srv, "owner-a", target)
			if rec.Code != stdhttp.StatusOK {
				t.Fatalf("%s status=%d body=%s", target, rec.Code, rec.Body.String())
			}
			spec.assertBody(t, "Overview", rec.Body.Bytes())
		}
		empty := getAs(t, srv, "owner-nobody", "/api/v1/overview")
		spec.assertBody(t, "Overview", empty.Body.Bytes())
	})

	t.Run("nested probe timeouts", func(t *testing.T) {
		schema := spec.schemas["ProbeSpec"].(map[string]any)
		props, _ := schema["properties"].(map[string]any)
		for _, name := range []string{"http", "tcp", "dns", "tls"} {
			obj, _ := props[name].(map[string]any)
			fields, _ := obj["properties"].(map[string]any)
			timeout, _ := fields["timeoutSeconds"].(map[string]any)
			if timeout["minimum"] != 1 && timeout["minimum"] != float64(1) {
				t.Fatalf("%s timeoutSeconds minimum=%v", name, timeout["minimum"])
			}
			if timeout["maximum"] != 60 && timeout["maximum"] != float64(60) {
				t.Fatalf("%s timeoutSeconds maximum=%v", name, timeout["maximum"])
			}
		}
	})

	t.Run("ingest credentials", func(t *testing.T) {
		api, _ := newTestMonitorAPI(t)
		srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
			Telemetry: &TelemetryAPI{Credentials: usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), stubClock{now: historyClockNow}, idgen.UUID{})},
		})
		req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/telemetry/credentials", bytes.NewBufferString(`{"name":"java"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Heimdall-Owner-Id", "owner-a")
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusCreated {
			t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
		}
		spec.assertBody(t, "IssuedIngestCredential", rec.Body.Bytes())
		list := getAs(t, srv, "owner-a", "/api/v1/telemetry/credentials")
		if list.Code != stdhttp.StatusOK {
			t.Fatalf("list status=%d body=%s", list.Code, list.Body.String())
		}
		var payload map[string]any
		if err := json.Unmarshal(list.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		items, _ := payload["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("list items=%v", payload)
		}
		raw, _ := json.Marshal(items[0])
		spec.assertBody(t, "IngestCredential", raw)
	})

	t.Run("detects drift", func(t *testing.T) {
		schema := spec.schemas["Check"].(map[string]any)
		errs := spec.validate(map[string]any{"id": "x", "unexpected": true}, schema, "$")
		if len(errs) == 0 {
			t.Fatal("validator accepted a response missing required fields")
		}
	})
}
