package http

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func newLogFixture(t *testing.T) (*Server, string, time.Time, *usecases.IngestCredentialService) {
	t.Helper()
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	write := func(owner, service, body, trace, span, severity string, at time.Time) {
		t.Helper()
		if err := store.Write(context.Background(), ports.Record{
			OwnerID: owner, Signal: "log", ServiceName: service, ServiceNamespace: "shop", Environment: "prod",
			TraceID: trace, SpanID: span, Timestamp: at, Body: body, SeverityText: severity,
			Attributes: map[string]string{"note": body},
		}); err != nil {
			t.Fatal(err)
		}
	}
	write("owner-a", "checkout", "failed <script>alert(1)</script>", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "01", "ERROR", now.Add(-time.Minute))
	write("owner-a", "billing", "plain", "", "", "INFO", now.Add(-30*time.Second))
	write("owner-b", "checkout", "foreign", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "01", "ERROR", now.Add(-time.Minute))
	api, _ := newTestMonitorAPI(t)
	apmQuery := usecases.NewAPMQuery(store)
	srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{
		Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
		APM:       apmQuery,
		Logs:      usecases.NewLogQuery(store).WithGate(apmQuery.Gate()),
	})
	return srv, issued.Token, now, creds
}

func logWindow(now time.Time, extra ...string) string {
	q := url.Values{}
	q.Set("from", now.Add(-time.Hour).Format(time.RFC3339Nano))
	q.Set("to", now.Format(time.RFC3339Nano))
	for i := 0; i+1 < len(extra); i += 2 {
		q.Set(extra[i], extra[i+1])
	}
	return "/api/v1/logs?" + q.Encode()
}

func TestLogSearchFiltersAndPages(t *testing.T) {
	srv, _, now, _ := newLogFixture(t)
	rec := getAs(t, srv, "owner-a", logWindow(now, "service", "checkout", "severity", "ERROR", "q", "failed"))
	var got logSearchResponse
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}
	if len(got.Items) != 1 || got.Items[0].Body != "failed <script>alert(1)</script>" || got.Coverage != "unknown" {
		t.Fatalf("got=%s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "foreign") {
		t.Fatalf("foreign log leaked: %s", rec.Body.String())
	}
	page := getAs(t, srv, "owner-a", logWindow(now))
	var all logSearchResponse
	if page.Code != http.StatusOK || json.Unmarshal(page.Body.Bytes(), &all) != nil || len(all.Items) != 2 {
		t.Fatalf("all=%d %s", page.Code, page.Body.String())
	}
}

func TestLogSearchHidesForeignTraceAndRefusesIngestCredential(t *testing.T) {
	srv, token, now, _ := newLogFixture(t)
	foreign := getAs(t, srv, "owner-b", logWindow(now, "traceId", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"))
	missing := getAs(t, srv, "owner-b", logWindow(now, "traceId", "ffffffffffffffffffffffffffffffff"))
	if foreign.Code != http.StatusNotFound || foreign.Body.String() != missing.Body.String() {
		t.Fatalf("foreign=%d %s missing=%s", foreign.Code, foreign.Body.String(), missing.Body.String())
	}
	req := httptest.NewRequest(http.MethodGet, logWindow(now), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("ingest credential status=%d body=%s", rec.Code, rec.Body.String())
	}
	wide := getAs(t, srv, "owner-a", "/api/v1/logs?from="+url.QueryEscape(now.Add(-7*24*time.Hour).Format(time.RFC3339))+"&to="+url.QueryEscape(now.Format(time.RFC3339)))
	if wide.Code != http.StatusBadRequest {
		t.Fatalf("wide window status=%d body=%s", wide.Code, wide.Body.String())
	}
}

func TestLogSearchViewerCanRead(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	iss, aud := "http://idp.test", "heimdall-api"
	verifier := &authn.StaticKeysVerifier{Issuer: iss, Audience: aud, Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("viewer-a", "owner-a", identity.RoleViewer)
	api, _ := newTestMonitorAPI(t)
	store := memory.NewTelemetryRepository()
	now := time.Now().UTC()
	if err := store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "log", ServiceName: "checkout", Timestamp: now.Add(-time.Minute), Body: "viewer-ok", SeverityText: "INFO",
	}); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(":0", nil, api, AuthDeps{Mode: AuthModeOIDC, Verifier: verifier, Memberships: members}, ServerOptions{
		Logs: usecases.NewLogQuery(store),
	})
	req := httptest.NewRequest(http.MethodGet, logWindow(now), nil)
	req.Header.Set("Authorization", "Bearer "+mintOIDC(t, secret, iss, aud, "viewer-a"))
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "viewer-ok") {
		t.Fatalf("viewer status=%d body=%s", rec.Code, rec.Body.String())
	}
}
