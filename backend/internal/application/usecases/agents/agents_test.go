package agents

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

type fakeClock struct{ now time.Time }

func (c fakeClock) Now() time.Time { return c.now }

type seqIDs struct{ n int }

func (s *seqIDs) NewID() (string, error) {
	s.n++
	return "id-" + string(rune('0'+s.n)), nil
}

type staticIssuer struct{ der []byte }

func (s staticIssuer) Issue(context.Context, string, string, []byte, time.Time) ([]byte, error) {
	return s.der, nil
}

func TestCreateListGetAndAuthorize(t *testing.T) {
	ctx := context.Background()
	store := memory.NewAgentStore(nil, nil)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	uc := NewCreate(store, &seqIDs{}, fakeClock{now})
	if _, err := uc.Execute(ctx, CreateInput{OwnerID: "o1", Name: "edge", Role: identity.RoleOperator}); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("operator = %v", err)
	}
	if _, err := uc.Execute(ctx, CreateInput{OwnerID: "o1", Name: " ", Role: identity.RoleAdmin}); !errors.Is(err, agent.ErrInvalid) {
		t.Fatalf("blank name = %v", err)
	}
	created, err := uc.Execute(ctx, CreateInput{OwnerID: "o1", Name: "edge", Role: identity.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	if created.Status(now) != "pending_enrollment" || created.Owner != "o1" {
		t.Fatalf("created = %+v", created)
	}
	page, err := NewList(store).Execute(ctx, ListInput{OwnerID: "o1", Limit: 10})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("list = %+v %v", page, err)
	}
	if _, err := NewGet(store).Execute(ctx, GetInput{OwnerID: "other", AgentID: created.ID}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross owner = %v", err)
	}
	if err := AuthorizeBinding(ctx, store, "o1", created.ID); err != nil {
		t.Fatal(err)
	}
	if err := AuthorizeBinding(ctx, store, "o1", "missing"); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("missing = %v", err)
	}
	if _, err := NewRevoke(store, store).Execute(ctx, RevokeInput{OwnerID: "o1", AgentID: created.ID, Role: identity.RoleViewer}); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("viewer revoke = %v", err)
	}
	revoked, err := NewRevoke(store, store).Execute(ctx, RevokeInput{OwnerID: "o1", AgentID: created.ID, Role: identity.RoleAdmin})
	if err != nil || !revoked.Revoked {
		t.Fatalf("revoke = %+v %v", revoked, err)
	}
	if err := AuthorizeBinding(ctx, store, "o1", created.ID); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("revoked binding = %v", err)
	}
}

func TestEnrollRenewAndRevokeSession(t *testing.T) {
	ctx := context.Background()
	store := memory.NewAgentStore(nil, nil)
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clk := fakeClock{now}
	created, err := NewCreate(store, &seqIDs{}, clk).Execute(ctx, CreateInput{OwnerID: "o1", Name: "edge", Role: identity.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewCreateGrant(store, store, clk).Execute(ctx, CreateGrantInput{OwnerID: "o1", AgentID: created.ID, Role: identity.RoleOperator}); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("operator grant = %v", err)
	}
	grant, err := NewCreateGrant(store, store, clk).Execute(ctx, CreateGrantInput{OwnerID: "o1", AgentID: created.ID, Role: identity.RoleAdmin})
	if err != nil || grant.Token == "" || !grant.ExpiresAt.Equal(now.Add(agent.GrantTTL)) {
		t.Fatal(err)
	}
	leaf1 := mustCert(t, now.Add(agent.LeafTTL), 1)
	leaf2 := mustCert(t, now.Add(agent.LeafTTL), 2)
	enroll := NewEnroll(store, store, staticIssuer{der: leaf1}, clk)
	if _, err := enroll.Execute(ctx, EnrollInput{Grant: grant.Token, CSRDER: []byte{1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := enroll.Execute(ctx, EnrollInput{Grant: grant.Token, CSRDER: []byte{1}}); !errors.Is(err, agent.ErrDenied) {
		t.Fatalf("replay grant = %v", err)
	}
	st, err := store.Get(ctx, created.Key)
	if err != nil || st.Current == "" || st.GrantHash != "" {
		t.Fatalf("enrolled = %+v %v", st, err)
	}
	renewed, err := NewRenew(store, staticIssuer{der: leaf2}, clk).Execute(ctx, RenewInput{
		Principal: agent.Principal{Key: st.Key, Fingerprint: st.Current},
		CSRDER:    []byte{1},
	})
	if err != nil || len(renewed) == 0 {
		t.Fatalf("renew = %v", err)
	}
	after, err := store.Get(ctx, created.Key)
	if err != nil || after.Previous == "" || after.Current == after.Previous {
		t.Fatalf("rotation = %+v %v", after, err)
	}
	if _, err := NewRenew(store, nil, clk).Execute(ctx, RenewInput{Principal: agent.Principal{Key: st.Key, Fingerprint: after.Current}, CSRDER: []byte{1}}); !errors.Is(err, agent.ErrUnavailable) {
		t.Fatalf("no issuer = %v", err)
	}
	if err := store.Register(ctx, ports.AgentSession{Key: after.Key, SessionID: "live", Capacity: 1, LastBeat: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRevoke(store, store).Execute(ctx, RevokeInput{OwnerID: "o1", AgentID: created.ID, Role: identity.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.GetSession(ctx, after.Key); ok {
		t.Fatal("revoked agent kept a live session")
	}
}

func TestDispatchAcceptAndExpire(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clk := fakeClock{now}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: clk})
	store := memory.NewAgentStore(monitors, checks)
	created, err := NewCreate(store, &seqIDs{}, clk).Execute(ctx, CreateInput{OwnerID: "o1", Name: "edge", Role: identity.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	leaf := mustCert(t, now.Add(time.Hour), 3)
	cert, err := x509.ParseCertificate(leaf)
	if err != nil {
		t.Fatal(err)
	}
	created.Current = agent.FingerprintSHA256(cert.Raw)
	created.Expires = cert.NotAfter
	if err := store.Update(ctx, created, created.Revision); err != nil {
		t.Fatal(err)
	}
	created, err = store.Get(ctx, created.Key)
	if err != nil {
		t.Fatal(err)
	}
	m := mustPrivate(t, created.Owner, created.ID, now)
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	dispatch := NewDispatchPrivate(store, &seqIDs{}, clk)
	job, err := dispatch.Execute(ctx, m, m.NextCheckAt)
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != ports.RemoteJobPending || job.MonitorID != m.ID {
		t.Fatalf("job = %+v", job)
	}
	leased, err := store.LeaseJob(ctx, created.Key, job.ID, "fence-1", now)
	if err != nil {
		t.Fatal(err)
	}
	principal := agent.Principal{Key: created.Key, Fingerprint: created.Current}
	accept := NewAcceptResult(store, store, store, clk)
	ok, err := accept.Execute(ctx, AcceptResultInput{
		Principal: principal,
		Report:    agent.Report{ID: leased.ID, Fence: leased.Fence, Status: 200, Duration: time.Millisecond},
		Retention: time.Hour,
	})
	if err != nil || !ok {
		t.Fatalf("accept = %v %v", ok, err)
	}
	later := fakeClock{now.Add(30 * time.Minute)}
	ok, err = NewAcceptResult(store, store, store, later).Execute(ctx, AcceptResultInput{
		Principal: principal,
		Report:    agent.Report{ID: leased.ID, Fence: leased.Fence, Status: 200, Duration: time.Millisecond},
	})
	if err != nil || !ok {
		t.Fatalf("replay after deadline = %v %v", ok, err)
	}
	rows, err := checks.ListByMonitor(ctx, m.ID, 10)
	if err != nil || len(rows) != 1 || rows[0].Outcome != check.OutcomeHealthy {
		t.Fatalf("history = %+v %v", rows, err)
	}

	m2 := mustPrivate(t, created.Owner, created.ID, now)
	m2.ID = "m2"
	if err := monitors.Create(ctx, m2); err != nil {
		t.Fatal(err)
	}
	job2, err := dispatch.Execute(ctx, m2, m2.NextCheckAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.LeaseJob(ctx, created.Key, job2.ID, "fence-2", now); err != nil {
		t.Fatal(err)
	}
	n, err := NewExpireLeases(store, checks, fakeClock{now.Add(time.Minute)}, time.Hour).Tick(ctx)
	if err != nil || n != 1 {
		t.Fatalf("expire = %d %v", n, err)
	}
	expiredRows, err := checks.ListByMonitor(ctx, m2.ID, 10)
	if err != nil || len(expiredRows) != 1 || expiredRows[0].FailureReason != check.ReasonLeaseExpired {
		t.Fatalf("expired history = %+v %v", expiredRows, err)
	}
	n, err = NewExpireLeases(store, checks, fakeClock{now.Add(time.Minute)}, time.Hour).Tick(ctx)
	if err != nil || n != 0 {
		t.Fatalf("second expire = %d %v", n, err)
	}
	if _, err := accept.Execute(ctx, AcceptResultInput{
		Principal: principal,
		Report:    agent.Report{ID: job2.ID, Fence: "fence-2", Status: 200, Duration: time.Millisecond},
	}); !errors.Is(err, agent.ErrDenied) {
		t.Fatalf("late result = %v", err)
	}
	if again, err := checks.ListByMonitor(ctx, m2.ID, 10); err != nil || len(again) != 1 {
		t.Fatalf("late result duplicated history: %+v %v", again, err)
	}
}

func mustCert(t *testing.T, notAfter time.Time, serial int64) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		NotBefore:    notAfter.Add(-time.Hour),
		NotAfter:     notAfter,
	}, &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		NotBefore:    notAfter.Add(-time.Hour),
		NotAfter:     notAfter,
	}, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func mustPrivate(t *testing.T, owner, agentID string, due time.Time) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m1", OwnerID: owner, Name: "Private",
		Execution: monitor.ExecutionPrivateAgent, AgentID: agentID, Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: due, CreatedAt: due, UpdatedAt: due, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}
