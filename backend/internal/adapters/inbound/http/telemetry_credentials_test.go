package http

import (
	"bytes"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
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
