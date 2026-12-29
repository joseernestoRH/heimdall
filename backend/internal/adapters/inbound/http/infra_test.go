package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

type infraHTTP struct {
	srv   *Server
	token string
	now   time.Time
}

func (f infraHTTP) target(path string, extra ...string) string {
	q := url.Values{"from": {f.now.Add(-10 * time.Minute).Format(time.RFC3339)}, "to": {f.now.Format(time.RFC3339)}}
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return "/api/v1/infra/resources" + path + "?" + q.Encode()
}

func newInfraHTTP(t *testing.T) infraHTTP {
	t.Helper()
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "c"})
	if err != nil {
		t.Fatal(err)
	}
	api, _ := newTestMonitorAPI(t)
	f := infraHTTP{token: issued.Token, now: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)}
	f.srv = NewServer(":0", nil, api, AuthDeps{}, ServerOptions{APM: usecases.NewAPMQuery(store),
		Infra: usecases.NewInfraQuery(store).WithClock(func() time.Time { return f.now })})
	ts := func(s int) int64 { return f.now.Add(-time.Duration(s) * time.Second).UnixNano() }
	kv := func(p ...string) string {
		var o []string
		for i := 0; i < len(p); i += 2 {
			o = append(o, fmt.Sprintf(`{"key":%q,"value":{"stringValue":%q}}`, p[i], p[i+1]))
		}
		return "[" + strings.Join(o, ",") + "]"
	}
	gauge := func(n, u, a string, v float64) string {
		return fmt.Sprintf(`{"name":%q,"unit":%q,"gauge":{"dataPoints":[{"timeUnixNano":"%d","asDouble":%g,"attributes":%s}]}}`, n, u, ts(0), v, a)
	}
	ctr := func(n string) string {
		pt := func(st, at int, v float64) string {
			return fmt.Sprintf(`{"startTimeUnixNano":"%d","timeUnixNano":"%d","asDouble":%g}`, ts(st), ts(at), v)
		}
		return fmt.Sprintf(`{"name":%q,"unit":"s","sum":{"aggregationTemporality":2,"isMonotonic":true,"dataPoints":[%s,%s,%s,%s]}}`,
			n, pt(3600, 180, 100), pt(3600, 120, 115), pt(120, 60, 15), pt(120, 0, 30))
	}
	res := func(a string, m ...string) string {
		return fmt.Sprintf(`{"resource":{"attributes":%s},"scopeMetrics":[{"metrics":[%s]}]}`, a, strings.Join(m, ","))
	}
	base := []string{"k8s.cluster.name", "demo", "k8s.namespace.name", "shop"}
	pod := append(append([]string{}, base...), "k8s.pod.name", "web-1", "k8s.pod.uid", "u1", "service.name", "otel")
	body := `{"resourceMetrics":[` + strings.Join([]string{
		res(kv(append(append([]string{}, base...), "k8s.deployment.name", "web")...), gauge("k8s.deployment.desired", "{pod}", "[]", 1)),
		res(kv(append(append([]string{}, pod...), "k8s.deployment.name", "web")...), gauge("k8s.pod.phase", "", "[]", 2)),
		res(kv(append(append([]string{}, pod...), "k8s.container.name", "app")...), ctr("container.cpu.time"),
			gauge("k8s.container.cpu_limit", "{cpu}", "[]", 0.5), gauge("container.memory.working_set", "By", "[]", 256<<20),
			gauge("k8s.container.memory_limit", "By", "[]", 512<<20)),
		res(kv("host.name", "h1"), gauge("system.filesystem.usage", "By", kv("mountpoint", "/", "state", "used"), 10),
			gauge("system.filesystem.usage", "By", kv("mountpoint", "/", "state", "free"), 30), gauge("system.memory.limit", "MiBy", "[]", 1)),
	}, ",") + `]}`
	req := httptest.NewRequest("POST", "/v1/metrics", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+f.token)
	rec := httptest.NewRecorder()
	otlp.NewHTTPServer(usecases.NewTelemetryIngest(creds, store)).Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("ingest %d %s", rec.Code, rec.Body)
	}
	return f
}

func (f infraHTTP) get(t *testing.T, target, schema string, out any) {
	t.Helper()
	rec := getAs(t, f.srv, "owner-a", target)
	if rec.Code != 200 {
		t.Fatalf("%s %d %s", target, rec.Code, rec.Body)
	}
	loadOpenAPISpec(t).assertBody(t, schema, rec.Body.Bytes())
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
		t.Fatal(err)
	}
}

func (f infraHTTP) ids(t *testing.T) map[string]string {
	var l infraList
	f.get(t, f.target(""), "InfraResources", &l)
	ids := map[string]string{}
	for _, i := range l.Items {
		ids[i.Kind] = i.ID
	}
	if len(ids) != 4 {
		t.Fatalf("%+v", l)
	}
	return ids
}

func TestInfraRoutes(t *testing.T) {
	f := newInfraHTTP(t)
	ids := f.ids(t)
	detail := func(kind string) infraDetail {
		var d infraDetail
		f.get(t, f.target("/"+ids[kind], "step", "60"), "InfraDetail", &d)
		return d
	}
	c := detail("container")
	for k, want := range map[string]struct {
		v float64
		u string
	}{"cpu.usage": {0.25, "cores"}, "cpu.utilization": {0.5, "ratio"}, "memory.usage": {268435456, "bytes"}, "memory.utilization": {0.5, "ratio"}} {
		if m := c.Current[k]; m.Status != "ok" || *m.Value != want.v || m.Unit != want.u {
			t.Fatalf("%s %+v", k, m)
		}
	}
	if c.Parent == nil || c.Parent.ID != ids["pod"] || len(c.Events) != 1 || c.Events[0].Type != "restart" || c.Step != 60 {
		t.Fatalf("%+v", c)
	}
	pts := c.Series[0].Points
	for _, i := range []int{7, 9} {
		if pts[i].Value == nil || *pts[i].Value != 0.25 {
			t.Fatalf("history around restart %+v", pts[i])
		}
	}
	if p := c.Series[0].Points[0]; p.Value != nil || p.Status != "unknown" {
		t.Fatalf("gap %+v", p)
	}
	if m := c.Current["cpu.request"]; m.Value != nil || m.Reason != "request_not_set" {
		t.Fatalf("%+v", m)
	}
	if w := detail("workload"); len(w.Children) != 1 || w.Parent != nil || w.Children[0].Summary["phase"].Label != "running" {
		t.Fatalf("%+v", w)
	}
	if h := detail("host"); len(h.Breakdowns) != 1 || *h.Breakdowns[0].Current["filesystem.utilization"].Value != 0.25 || h.Current["memory.capacity"].Reason != "unsupported_unit" {
		t.Fatalf("%+v", h)
	}
	var later infraDetail
	f.srv.infra.WithClock(func() time.Time { return f.now.Add(6 * time.Minute) })
	f.get(t, f.target("/"+ids["container"], "to", f.now.Add(6*time.Minute).Format(time.RFC3339)), "InfraDetail", &later)
	if m := later.Current["memory.usage"]; m.Status != "stale" || m.Value != nil || *m.LastValue != 256<<20 || *m.ObservedAt != formatTime(f.now) {
		t.Fatalf("stale %+v", m)
	}
	var apm apmServicesResponse
	f.get(t, strings.Replace(f.target(""), "infra/resources", "apm/services", 1), "ApmServices", &apm)
	if len(apm.Items) != 0 || apm.UnidentifiedRecords != 0 {
		t.Fatalf("apm %+v", apm)
	}
}

func TestInfraRoutesIsolateAndReject(t *testing.T) {
	f := newInfraHTTP(t)
	id := f.ids(t)["pod"]
	foreign := getAs(t, f.srv, "owner-b", f.target("/"+id))
	missing := getAs(t, f.srv, "owner-b", f.target("/"+strings.Repeat("0", 64)))
	if foreign.Code != 404 || foreign.Body.String() != missing.Body.String() {
		t.Fatalf("%d %s", foreign.Code, foreign.Body)
	}
	if o := getAs(t, f.srv, "owner-b", f.target("", "owner", "owner-a")); o.Code != 200 || !strings.Contains(o.Body.String(), `"items":[]`) {
		t.Fatal(o.Body.String())
	}
	f.srv.infra.WithLimits(usecases.InfraLimits{Page: 1})
	var page infraList
	f.get(t, f.target(""), "InfraResources", &page)
	if rec := getAs(t, f.srv, "owner-b", f.target("", "cursor", page.NextCursor)); page.NextCursor == "" || rec.Code != 400 {
		t.Fatalf("foreign cursor %d", rec.Code)
	}
	for _, p := range []string{"", "/" + id} {
		req := httptest.NewRequest("GET", f.target(p), nil)
		req.Header.Set("Authorization", "Bearer "+f.token)
		rec := httptest.NewRecorder()
		f.srv.Handler().ServeHTTP(rec, req)
		if rec.Code != 401 {
			t.Fatalf("ingest credential %d", rec.Code)
		}
	}
	for _, target := range []string{"/api/v1/infra/resources", f.target("", "kind", "vm"), f.target("", "cursor", "x"), f.target("/abc"), f.target("/"+id, "step", "0"), f.target("/"+id, "step", "5")} {
		if rec := getAs(t, f.srv, "owner-a", target); rec.Code != 400 {
			t.Fatalf("%s %d", target, rec.Code)
		}
	}
	req := httptest.NewRequest("POST", f.target(""), nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	f.srv.Handler().ServeHTTP(rec, req)
	if rec.Code != 405 {
		t.Fatal(rec.Code)
	}
	for err, code := range map[error]int{usecases.ErrInfraTooBroad: 422, usecases.ErrInfraBusy: 429, errors.New("secret detail"): 503} {
		rec := httptest.NewRecorder()
		writeInfraError(rec, err)
		if rec.Code != code || strings.Contains(rec.Body.String(), "secret detail") {
			t.Fatal(rec.Body.String())
		}
		loadOpenAPISpec(t).assertBody(t, "Error", rec.Body.Bytes())
	}
}
