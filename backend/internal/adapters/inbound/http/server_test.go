package http

import (
	"context"
	"encoding/json"
	"io"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestHealthLiveReturnsOKJSON(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(stdhttp.MethodGet, "/health/live", nil)
	rec := httptest.NewRecorder()

	srv.Handler().ServeHTTP(rec, req)

	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}

	var body statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != "ok" {
		t.Fatalf("status body = %q, want ok", body.Status)
	}
}

func TestHealthReadyAndShutdown(t *testing.T) {
	srv := newTestServer(t)

	req := httptest.NewRequest(stdhttp.MethodGet, "/health/ready", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("ready status = %d, want 200", rec.Code)
	}

	srv.SetReady(false)

	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusServiceUnavailable {
		t.Fatalf("not ready status = %d, want 503", rec.Code)
	}
	var body statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Status != "not_ready" {
		t.Fatalf("status body = %q, want not_ready", body.Status)
	}
}

func TestMigrationBlocksDirectAPIRequests(t *testing.T) {
	api, _ := newTestMonitorAPI(t)
	srv := NewServer(":0", nil, api, AuthDeps{})
	srv.SetReady(false)
	for _, path := range []string{"/api/v1/me", "/api/v1/monitors", "/api/v1/monitors/test", "/api/v1/overview", "/api/v1/incidents"} {
		for _, method := range []string{"GET", "POST", "PATCH", "DELETE"} {
			rec := httptest.NewRecorder()
			srv.Handler().ServeHTTP(rec, httptest.NewRequest(method, path, nil))
			if rec.Code != 503 {
				t.Fatalf("%s %s status=%d", method, path, rec.Code)
			}
		}
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/health/live", nil))
	if rec.Code != 200 {
		t.Fatalf("live=%d", rec.Code)
	}
	srv.SetReady(true)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/api/v1/monitors", nil))
	if rec.Code != 401 {
		t.Fatalf("expected normal authentication after gate; got %d", rec.Code)
	}
}

func TestUnknownPathNotFound(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(stdhttp.MethodGet, "/missing", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestHealthRejectsNonGET(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(stdhttp.MethodPost, "/health/live", nil)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestServerStopsAcceptingNewWorkOnShutdown(t *testing.T) {
	srv := newTestServer(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.Serve(ln)
	}()

	base := "http://" + ln.Addr().String()
	client := &stdhttp.Client{Timeout: 2 * time.Second}

	resp, err := client.Get(base + "/health/live")
	if err != nil {
		t.Fatalf("live before shutdown: %v", err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != stdhttp.StatusOK {
		t.Fatalf("live status = %d, want 200", resp.StatusCode)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}

	if srv.Ready() {
		t.Fatal("server should not be ready after shutdown")
	}

	_, err = client.Get(base + "/health/live")
	if err == nil {
		t.Fatal("expected request failure after shutdown stopped accepting work")
	}

	select {
	case serveErr := <-errCh:
		if serveErr != nil && serveErr != stdhttp.ErrServerClosed {
			t.Fatalf("Serve error = %v", serveErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve did not return after shutdown")
	}
}
