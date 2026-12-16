package http

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"context"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/authn"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	agentuc "github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

func TestAgentsHTTPCreateEnrollAndRevoke(t *testing.T) {
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	store := memory.NewAgentStore(monitors, checks)
	clk := clock.System{}
	api := &AgentsAPI{
		Create:      agentuc.NewCreate(store, idgen.UUID{}, clk),
		Get:         agentuc.NewGet(store),
		List:        agentuc.NewList(store),
		CreateGrant: agentuc.NewCreateGrant(store, store, clk),
		Revoke:      agentuc.NewRevoke(store, store),
		Jobs:        store,
		Monitors:    monitors,
		Clock:       clk,
	}
	srv := NewServer(":0", nil, &MonitorAPI{}, AuthDeps{}, ServerOptions{Agents: api})

	rec := agentRequest(t, srv, http.MethodPost, "/api/v1/agents", "owner-a", `{"name":"edge"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d body %s", rec.Code, rec.Body.Bytes())
	}
	var created agentResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Status != "pending_enrollment" || created.OwnerID != "owner-a" || created.ID == "" || created.Pending != 0 || created.AssignedMonitors != 0 {
		t.Fatalf("created = %+v", created)
	}

	now := time.Now().UTC()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "priv-1", OwnerID: "owner-a", Name: "Private",
		Execution: monitor.ExecutionPrivateAgent, AgentID: created.ID, Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DispatchPrivate(context.Background(), ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: m.NextCheckAt, NextDue: now.Add(m.Interval),
		JobID: "job-1", Deadline: agent.LeaseDeadline(m.NextCheckAt, m.Timeout),
		ExpectedVersion: m.Version,
	}); err != nil {
		t.Fatal(err)
	}

	rec = agentRequest(t, srv, http.MethodGet, "/api/v1/agents/"+created.ID, "owner-a", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get status = %d", rec.Code)
	}
	var got agentResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.AssignedMonitors != 1 || got.Pending != 1 {
		t.Fatalf("counts = %+v", got)
	}
	rec = agentRequest(t, srv, http.MethodGet, "/api/v1/agents/"+created.ID, "owner-b", "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("cross owner = %d", rec.Code)
	}

	rec = agentRequest(t, srv, http.MethodPost, "/api/v1/agents/"+created.ID+"/enrollments", "owner-a", "{}")
	if rec.Code != http.StatusCreated {
		t.Fatalf("enroll status = %d body %s", rec.Code, rec.Body.Bytes())
	}
	var enrollment enrollmentResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &enrollment); err != nil {
		t.Fatal(err)
	}
	if enrollment.Token == "" || enrollment.ExpiresAt == "" {
		t.Fatal("enrollment response missing required fields")
	}

	rec = agentRequest(t, srv, http.MethodPost, "/api/v1/agents/"+created.ID+"/revoke", "owner-a", "{}")
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke status = %d", rec.Code)
	}
	var revoked agentResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &revoked); err != nil {
		t.Fatal(err)
	}
	if revoked.Status != "revoked" {
		t.Fatalf("status = %s", revoked.Status)
	}

	rec = agentRequest(t, srv, http.MethodGet, "/api/v1/agents", "owner-a", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d", rec.Code)
	}
	var page agentListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("list = %+v", page)
	}
}

func TestAgentsHTTPOperatorCannotMutate(t *testing.T) {
	secret := []byte("test-secret-32-bytes-minimum!!!!")
	verifier := &authn.StaticKeysVerifier{Issuer: "http://idp.test", Audience: "heimdall-api", Secret: secret}
	members := memory.NewMembershipStore()
	members.Grant("user-a", "owner-a", identity.RoleOperator)
	store := memory.NewAgentStore(memory.NewMonitorRepository(), memory.NewCheckRepository())
	clk := clock.System{}
	api := &AgentsAPI{
		Create: agentuc.NewCreate(store, idgen.UUID{}, clk),
		List:   agentuc.NewList(store),
		Get:    agentuc.NewGet(store),
	}
	srv := NewServer(":0", nil, &MonitorAPI{}, AuthDeps{
		Mode: AuthModeOIDC, Verifier: verifier, Memberships: members,
	}, ServerOptions{Agents: api})
	token := mintOIDC(t, secret, "http://idp.test", "heimdall-api", "user-a")

	req := httptest.NewRequest(http.MethodPost, "/api/v1/agents", bytes.NewBufferString(`{"name":"nope"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-a")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator create = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/agents", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-Heimdall-Owner-Id", "owner-a")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator list = %d body %s", rec.Code, rec.Body.Bytes())
	}
}

func agentRequest(t *testing.T, srv *Server, method, path, owner, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == "" {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("X-Heimdall-Owner-Id", owner)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	return rec
}
