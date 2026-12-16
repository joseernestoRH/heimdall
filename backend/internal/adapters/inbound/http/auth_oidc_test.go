package http

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func mintOIDC(t *testing.T, secret []byte, iss, aud, sub string) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": iss, "aud": aud, "sub": sub,
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(),
	})
	s, err := tok.SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestOIDC_WrongAudienceAndCrossTenant(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	iss, aud := "http://idp.test", "heimdall-api"
	verifier := &authn.StaticKeysVerifier{Issuer: iss, Audience: aud, Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("user-a", "owner-a", identity.RoleOperator)
	members.Grant("user-a", "owner-b", identity.RoleViewer)

	repo := memory.NewMonitorRepository()
	api := &MonitorAPI{
		Create: usecases.NewCreateMonitor(repo, clock.System{}, idgen.UUID{}, 50),
		List:   usecases.NewListMonitors(repo),
		Get:    usecases.NewGetMonitor(repo),
	}
	srv := NewServer(":0", nil, api, AuthDeps{
		Mode: AuthModeOIDC, Verifier: verifier, Memberships: members,
	})

	wrongAud := mintOIDC(t, secret, iss, "other-api", "user-a")
	req := httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	req.Header.Set("Authorization", "Bearer "+wrongAud)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-a")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong audience: status=%d body=%s", rec.Code, rec.Body.String())
	}

	okTok := mintOIDC(t, secret, iss, aud, "user-a")
	req = httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	req.Header.Set("Authorization", "Bearer "+okTok)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-c")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-tenant: status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/monitors", nil)
	req.Header.Set("Authorization", "Bearer "+okTok)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("member read: status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/monitors", nil)
	req.Header.Set("Authorization", "Bearer "+okTok)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-b")
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer write: status=%d", rec.Code)
	}
}

func TestMe_OIDCReturnsMembershipsAndDeniesUnknown(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	iss, aud := "http://idp.test", "heimdall-api"
	verifier := &authn.StaticKeysVerifier{Issuer: iss, Audience: aud, Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("user-a", "owner-b", identity.RoleViewer)
	members.Grant("user-a", "owner-a", identity.RoleAdmin)

	srv := NewServer(":0", nil, &MonitorAPI{}, AuthDeps{
		Mode: AuthModeOIDC, Verifier: verifier, Memberships: members,
	})

	tok := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"iss": iss, "aud": aud, "sub": "user-a", "email": "a@example.com",
		"exp": time.Now().Add(time.Hour).Unix(),
		"iat": time.Now().Add(-time.Minute).Unix(),
	})
	signed, err := tok.SignedString(secret)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+signed)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-z")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("me: status=%d body=%s", rec.Code, rec.Body.String())
	}
	var body struct {
		Subject string `json:"subject"`
		Email   string `json:"email"`
		Owners  []struct {
			OwnerID string `json:"ownerId"`
			Role    string `json:"role"`
		} `json:"owners"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Subject != "user-a" || body.Email != "a@example.com" || len(body.Owners) != 2 {
		t.Fatalf("body=%s", rec.Body.String())
	}
	if body.Owners[0].OwnerID != "owner-a" || body.Owners[0].Role != "admin" {
		t.Fatalf("first owner=%+v", body.Owners[0])
	}
	if body.Owners[1].OwnerID != "owner-b" || body.Owners[1].Role != "viewer" {
		t.Fatalf("second owner=%+v", body.Owners[1])
	}

	unknown := mintOIDC(t, secret, iss, aud, "user-z")
	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+unknown)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unknown subject: status=%d body=%s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/me", nil)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing token: status=%d", rec.Code)
	}
}
