package http

import (
	"bytes"
	"encoding/json"
	stdhttp "net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
)

func TestTokenBucketAllowsBurstThenRejects(t *testing.T) {
	tb := NewTokenBucket(1, 2)
	now := time.Unix(1_700_000_000, 0)
	if !tb.Allow("owner-a", now) {
		t.Fatal("first token")
	}
	if !tb.Allow("owner-a", now) {
		t.Fatal("second token (burst)")
	}
	if tb.Allow("owner-a", now) {
		t.Fatal("third token should be rejected")
	}
	if !tb.Allow("owner-b", now) {
		t.Fatal("other owner should have its own bucket")
	}
}

func TestRateLimitMiddlewareReturns429(t *testing.T) {
	tb := NewTokenBucket(100, 1)
	var hits atomic.Int32
	h := tb.middleware(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
		hits.Add(1)
		w.WriteHeader(stdhttp.StatusOK)
	}))

	req := httptest.NewRequest(stdhttp.MethodGet, "/api/v1/monitors", nil)
	req = req.WithContext(withOwner(req.Context(), "owner-a"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusOK {
		t.Fatalf("first status=%d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusTooManyRequests {
		t.Fatalf("second status=%d want 429", rec.Code)
	}
	if hits.Load() != 1 {
		t.Fatalf("hits=%d want 1", hits.Load())
	}
}

func TestProtectRateLimitsAfterAuth(t *testing.T) {
	api, _ := newTestMonitorAPI(t)
	srv := NewServer(":0", nil, api, AuthDeps{}, ServerOptions{RateLimitRPS: 0.01, RateLimitBurst: 1})
	body := `{"name":"API","url":"https://example.com/health","intervalSeconds":30,"timeoutSeconds":5}`
	post := func(owner string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if owner != "" {
			req.Header.Set(ownerHeader, owner)
		}
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, req)
		return rec
	}

	for i := 0; i < 5; i++ {
		if rec := post(""); rec.Code != stdhttp.StatusUnauthorized {
			t.Fatalf("unauthenticated status=%d body=%s", rec.Code, rec.Body.String())
		}
	}
	if rec := post("owner-a"); rec.Code != stdhttp.StatusCreated {
		t.Fatalf("first status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec := post("owner-a")
	if rec.Code != stdhttp.StatusTooManyRequests {
		t.Fatalf("second status=%d body=%s", rec.Code, rec.Body.String())
	}
	var errBody errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
		t.Fatal(err)
	}
	if errBody.Error.Code != "rate_limited" {
		t.Fatalf("code=%q", errBody.Error.Code)
	}
	if rec := post("owner-b"); rec.Code != stdhttp.StatusCreated {
		t.Fatalf("other owner status=%d body=%s", rec.Code, rec.Body.String())
	}
}

func TestRateLimitDoesNotReplaceAuthorization(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	iss, aud := "http://idp.test", "heimdall-api"
	verifier := &authn.StaticKeysVerifier{Issuer: iss, Audience: aud, Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("user-a", "owner-a", identity.RoleViewer)
	api, _ := newTestMonitorAPI(t)
	srv := NewServer(":0", nil, api, AuthDeps{
		Mode: AuthModeOIDC, Verifier: verifier, Memberships: members,
	}, ServerOptions{RateLimitRPS: 100, RateLimitBurst: 10})

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": iss, "aud": aud, "sub": "user-a",
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(),
	})
	signed, err := tok.SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(stdhttp.MethodPost, "/api/v1/monitors", bytes.NewBufferString(
		`{"name":"API","url":"https://example.com/health","intervalSeconds":30,"timeoutSeconds":5}`,
	))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+signed)
	req.Header.Set(ownerHeader, "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != stdhttp.StatusForbidden {
		t.Fatalf("viewer write status=%d body=%s", rec.Code, rec.Body.String())
	}
}
