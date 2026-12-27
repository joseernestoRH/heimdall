package http

import (
	"bytes"
	"context"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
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

func newCredentialServer(t *testing.T) *Server {
	t.Helper()
	api, _ := newTestMonitorAPI(t)
	svc := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	return NewServer(":0", nil, api, AuthDeps{}, ServerOptions{Telemetry: &TelemetryAPI{Credentials: svc}})
}

func TestTelemetryCredentialCreateListRotateRevoke(t *testing.T) {
	srv := newCredentialServer(t)
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/telemetry/credentials", bytes.NewBufferString(`{"name":"java"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	token, _ := created["token"].(string)
	id, _ := created["id"].(string)
	if token == "" || id == "" {
		t.Fatalf("create body=%s", rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/credentials", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("list status=%d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), token) || strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("list leaked token: %s", rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodPost, "/api/v1/telemetry/credentials/"+id+"/rotate", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("rotate status=%d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"token"`) {
		t.Fatalf("rotate must show plaintext once: %s", rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodPost, "/api/v1/telemetry/credentials/"+id+"/revoke", nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("cross-owner revoke status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(stdhttp.MethodPost, "/api/v1/telemetry/credentials/"+id+"/revoke", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNoContent {
		t.Fatalf("revoke status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestTelemetryOIDCViewerCanQueryAndCannotManageCredentials(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	iss, aud := "http://idp.test", "heimdall-api"
	verifier := &authn.StaticKeysVerifier{Issuer: iss, Audience: aud, Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("viewer-a", "owner-a", identity.RoleViewer)
	members.Grant("ops-a", "owner-a", identity.RoleOperator)

	api, _ := newTestMonitorAPI(t)
	store := memory.NewTelemetryRepository()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	now := time.Now().UTC()
	_ = store.Write(context.Background(), ports.Record{OwnerID: "owner-a", Signal: "span", ServiceName: "checkout", TraceID: "tr-viewer", SpanID: "s1", Timestamp: now, Body: "GET /checkout"})
	_ = store.Write(context.Background(), ports.Record{
		OwnerID: "owner-a", Signal: "metric", ServiceName: "checkout", TraceID: "tr-viewer", SpanID: "s1", Timestamp: now,
		Body: "http.server.duration", MetricValue: 2, HasMetricValue: true,
	})
	srv := NewServer(":0", nil, api, AuthDeps{
		Mode: AuthModeOIDC, Verifier: verifier, Memberships: members,
	}, ServerOptions{
		Telemetry: &TelemetryAPI{Credentials: creds, Query: usecases.NewTelemetryQuery(store, 1000)},
	})

	operator := mintOIDC(t, secret, iss, aud, "ops-a")
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/telemetry/credentials", bytes.NewBufferString(`{"name":"java"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+operator)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("operator create status=%d body=%s", rec.Code, rec.Body.String())
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("operator create body=%s", rec.Body.String())
	}

	viewer := mintOIDC(t, secret, iss, aud, "viewer-a")
	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-viewer", nil)
	req.Header.Set("Authorization", "Bearer "+viewer)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("viewer trace status=%d body=%s", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/telemetry/traces/tr-viewer/signals", nil)
	req.Header.Set("Authorization", "Bearer "+viewer)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("viewer signals status=%d body=%s", rec.Code, rec.Body.String())
	}

	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{name: "create", method: stdhttp.MethodPost, path: "/api/v1/telemetry/credentials", body: `{"name":"viewer"}`},
		{name: "list", method: stdhttp.MethodGet, path: "/api/v1/telemetry/credentials"},
		{name: "rotate", method: stdhttp.MethodPost, path: "/api/v1/telemetry/credentials/" + id + "/rotate"},
		{name: "revoke", method: stdhttp.MethodPost, path: "/api/v1/telemetry/credentials/" + id + "/revoke"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var bodyReader *bytes.Buffer
			if tc.body != "" {
				bodyReader = bytes.NewBufferString(tc.body)
			} else {
				bodyReader = bytes.NewBuffer(nil)
			}
			req := httptest.NewRequest(tc.method, tc.path, bodyReader)
			if tc.body != "" {
				req.Header.Set("Content-Type", "application/json")
			}
			req.Header.Set("Authorization", "Bearer "+viewer)
			req.Header.Set(ownerHeader, "owner-a")
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, req)
			if rec.Code != stdhttp.StatusForbidden {
				t.Fatalf("viewer %s status=%d body=%s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}
