package http

import (
	"bytes"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"testing"
)

func TestMonitorCRUD_HappyPathAndAuth(t *testing.T) {
	srv := newTestServer(t)

	t.Run("missing_owner_header_401", func(t *testing.T) {
		req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors", nil)
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		if rec.Code != stdhttp.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", rec.Code)
		}
	})

	createBody := `{"name":"API","url":"https://example.com/health","intervalSeconds":30,"timeoutSeconds":5}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(createBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("create status = %d body=%s", rec.Code, rec.Body.String())
	}

	var created monitorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if created.ID == "" || created.OwnerID != "owner-a" || created.Version != 1 {
		t.Fatalf("unexpected create response: %#v", created)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors/"+created.ID, nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}

	patchBody := `{"enabled":false}`
	req = httptest.NewRequest(stdhttp.MethodPatch, "/api/v1/monitors/"+created.ID, bytes.NewBufferString(patchBody))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	req.Header.Set("If-Match", "1")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("patch status = %d body=%s", rec.Code, rec.Body.String())
	}
	var patched monitorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &patched); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if patched.Enabled || patched.Version != 2 {
		t.Fatalf("patched = %#v", patched)
	}

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors?limit=10", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var list monitorListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(list.Items) != 1 {
		t.Fatalf("list len = %d, want 1", len(list.Items))
	}

	req = httptest.NewRequest(stdhttp.MethodDelete, "/api/v1/monitors/"+created.ID, nil)
	req.Header.Set(ownerHeader, "owner-a")
	req.Header.Set("If-Match", "2")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNoContent {
		t.Fatalf("delete status = %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestMonitorCreate_RejectsUnsafeURL(t *testing.T) {
	srv := newTestServer(t)
	body := `{"name":"bad","url":"http://127.0.0.1/","intervalSeconds":30,"timeoutSeconds":5}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var errBody errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if errBody.Error.Code != codeValidation {
		t.Fatalf("code = %q", errBody.Error.Code)
	}
}

func TestMonitorGet_CrossOwnerForbidden(t *testing.T) {
	srv := newTestServer(t)
	body := `{"name":"API","url":"https://example.com/a","intervalSeconds":30,"timeoutSeconds":5}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusCreated {
		t.Fatalf("create status = %d", rec.Code)
	}
	var created monitorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	req = httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors/"+created.ID, nil)
	req.Header.Set(ownerHeader, "owner-b")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestMonitorPatch_StaleVersionConflict(t *testing.T) {
	srv := newTestServer(t)
	body := `{"name":"API","url":"https://example.com/b","intervalSeconds":30,"timeoutSeconds":5}`
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var created monitorResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	req = httptest.NewRequest(stdhttp.MethodPatch, "/api/v1/monitors/"+created.ID, bytes.NewBufferString(`{"name":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(ownerHeader, "owner-a")
	req.Header.Set("If-Match", "99")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusConflict {
		t.Fatalf("status = %d, want 409 body=%s", rec.Code, rec.Body.String())
	}
}

func TestMonitorGet_UnknownIDNotFound(t *testing.T) {
	srv := newTestServer(t)
	req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors/missing-id", nil)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}
