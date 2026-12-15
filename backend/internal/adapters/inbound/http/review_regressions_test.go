package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"

	stdhttp "net/http"
	"net/http/httptest"
)

func TestHealthOnlyServer_OmitsMonitorRoutes(t *testing.T) {
	srv := NewServer(":0", nil, nil, AuthDeps{})

	req := httptest.NewRequest(stdhttp.MethodGet, "/health/live", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("health status=%d", rec.Code)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("monitors without API status=%d, want 404", rec.Code)
	}
}

func TestCreateMonitor_RejectsDurationOverflow(t *testing.T) {
	srv := newTestServer(t)
	body := fmt.Sprintf(
		`{"name":"API","url":"https://example.com/x","intervalSeconds":%d,"timeoutSeconds":5}`,
		math.MaxInt64,
	)
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}
}

func TestCreateMonitor_RejectsOversizedBody(t *testing.T) {
	srv := newTestServer(t)
	huge := `{"name":"API","url":"https://example.com/y","intervalSeconds":30,"timeoutSeconds":5,"pad":"` +
		strings.Repeat("a", maxMonitorBodyBytes) + `"}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(huge))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusRequestEntityTooLarge {
		t.Fatalf("status=%d body=%s, want 413", rec.Code, rec.Body.String())
	}
	var errBody errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if errBody.Error.Code != codeValidation {
		t.Fatalf("code=%q", errBody.Error.Code)
	}
}

func TestPatchMonitor_RejectsDurationOverflow(t *testing.T) {
	srv := newTestServer(t)
	create := `{"name":"API","url":"https://example.com/z","intervalSeconds":30,"timeoutSeconds":5}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(create))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var created monitorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	body := fmt.Sprintf(`{"intervalSeconds":%d}`, math.MaxInt64)
	req = httptest.NewRequest(stdhttp.MethodPatch, "/api/v1/monitors/"+created.ID, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	req.Header.Set("If-Match", "1")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("status=%d body=%s, want 400", rec.Code, rec.Body.String())
	}
}
