package agents_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func seedPrivate(t *testing.T, store *memory.AgentStore, monitors *memory.MonitorRepository, ids *seqID, now time.Time, monitorID, alias string) (agent.State, monitor.Monitor, ports.RemoteJob) {
	t.Helper()
	ctx := context.Background()
	clk := fixedClock{t: now}
	st, err := agents.NewCreate(store, ids, clk).Execute(ctx, agents.CreateInput{
		OwnerID: "o1", Name: "edge-" + monitorID, Role: identity.RoleAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	st.Current = "fp"
	st.Expires = now.Add(time.Hour)
	if err := store.Update(ctx, st, st.Revision); err != nil {
		t.Fatal(err)
	}
	st, err = store.Get(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: monitorID, OwnerID: "o1", Name: monitorID,
		Execution: monitor.ExecutionPrivateAgent, AgentID: st.ID, Alias: alias,
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	job, err := agents.NewDispatchPrivate(store, ids, clk).Execute(ctx, m, now)
	if err != nil {
		t.Fatal(err)
	}
	if job.AgentID != st.ID {
		t.Fatalf("job agentId=%q want %q", job.AgentID, st.ID)
	}
	return st, m, job
}

func TestConcurrentCommitVersusExpire(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: fixedClock{t: now.Add(time.Minute)}})
	store := memory.NewAgentStore(monitors, checks)
	ids := &seqID{}
	st, m, job := seedPrivate(t, store, monitors, ids, now, "m-race", "ready")

	principal := agent.Principal{Key: st.Key, Fingerprint: "fp"}
	leased, err := store.LeaseJob(ctx, principal, job.ID, "fence-race", now)
	if err != nil {
		t.Fatal(err)
	}

	accept := agents.NewAcceptResult(store, store, store, fixedClock{t: now.Add(time.Second)})
	expire := agents.NewExpireLeases(store, store, fixedClock{t: leased.Deadline.Add(time.Second)}, time.Hour)

	var wg sync.WaitGroup
	var acceptOK, expireN int
	var acceptErr, expireErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		ok, err := accept.Execute(ctx, agents.AcceptResultInput{
			Principal: principal,
			Report:    agent.Report{ID: leased.ID, Fence: "fence-race", Status: 200, Duration: time.Millisecond},
			Retention: time.Hour,
		})
		acceptErr = err
		if ok {
			acceptOK = 1
		}
	}()
	go func() {
		defer wg.Done()
		expireN, expireErr = expire.Tick(ctx)
	}()
	wg.Wait()

	rows, err := checks.ListByMonitor(ctx, m.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("want exactly one observation, got %d (acceptOK=%d acceptErr=%v expireN=%d expireErr=%v job=%+v)",
			len(rows), acceptOK, acceptErr, expireN, expireErr, leased)
	}
	final, err := store.GetJob(ctx, leased.ID)
	if err != nil {
		t.Fatal(err)
	}
	switch final.Status {
	case ports.RemoteJobCompleted, ports.RemoteJobExpired:
	default:
		t.Fatalf("status=%s", final.Status)
	}
}

func TestCommitSucceedsAfterMonitorRebindSnapshot(t *testing.T) {
	// Snapshot semantics (ADR-0012 / T011 carryover): after lease, rebinding the
	// live monitor must not block commit of the in-flight job.
	ctx := context.Background()
	now := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: fixedClock{t: now.Add(time.Minute)}})
	store := memory.NewAgentStore(monitors, checks)
	ids := &seqID{}
	st, m, job := seedPrivate(t, store, monitors, ids, now, "m-snap", "ready")
	p := agent.Principal{Key: st.Key, Fingerprint: "fp"}
	leased, err := store.LeaseJob(ctx, p, job.ID, "fence-snap", now)
	if err != nil {
		t.Fatal(err)
	}

	a2, err := agents.NewCreate(store, ids, fixedClock{t: now}).Execute(ctx, agents.CreateInput{
		OwnerID: "o1", Name: "other-edge", Role: identity.RoleAdmin,
	})
	if err != nil {
		t.Fatal(err)
	}
	a2.Current = "fp2"
	a2.Expires = now.Add(time.Hour)
	if err := store.Update(ctx, a2, a2.Revision); err != nil {
		t.Fatal(err)
	}
	rebound := m
	rebound.AgentID = a2.ID
	rebound.Alias = "other"
	rebound.Version = m.Version
	if err := monitors.Update(ctx, rebound); err != nil {
		t.Fatal(err)
	}
	live, err := monitors.GetByID(ctx, m.ID)
	if err != nil || live.AgentID != a2.ID || live.Version != m.Version+1 {
		t.Fatalf("rebind failed: %+v %v", live, err)
	}

	ok, err := agents.NewAcceptResult(store, store, store, fixedClock{t: now.Add(time.Second)}).Execute(ctx, agents.AcceptResultInput{
		Principal: p,
		Report:    agent.Report{ID: leased.ID, Fence: "fence-snap", Status: 200, Duration: time.Millisecond},
		Retention: time.Hour,
	})
	if err != nil || !ok {
		t.Fatalf("snapshot commit after rebind: ok=%v err=%v", ok, err)
	}
	final, err := store.GetJob(ctx, leased.ID)
	if err != nil || final.Status != ports.RemoteJobCompleted || final.AgentID != st.ID {
		t.Fatalf("job=%+v err=%v", final, err)
	}
	rows, err := checks.ListByMonitor(ctx, m.ID, 10)
	if err != nil || len(rows) != 1 || rows[0].Outcome != check.OutcomeHealthy {
		t.Fatalf("history=%+v err=%v", rows, err)
	}
}

func TestSameOwnerTwoAgentsIsolationAndRevoke(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := memory.NewAgentStore(nil, nil)
	clk := fixedClock{t: now}
	ids := &seqID{}
	a1, err := agents.NewCreate(store, ids, clk).Execute(ctx, agents.CreateInput{OwnerID: "o1", Name: "a1", Role: identity.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	a2, err := agents.NewCreate(store, ids, clk).Execute(ctx, agents.CreateInput{OwnerID: "o1", Name: "a2", Role: identity.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	if a1.ID == a2.ID {
		t.Fatal("agents must have distinct ids")
	}
	if err := agents.AuthorizeBinding(ctx, store, "o1", a1.ID); err != nil {
		t.Fatal(err)
	}
	if err := agents.AuthorizeBinding(ctx, store, "other", a1.ID); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("cross-owner: %v", err)
	}
	if _, err := agents.NewRevoke(store, store).Execute(ctx, agents.RevokeInput{OwnerID: "o1", AgentID: a1.ID, Role: identity.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if err := agents.AuthorizeBinding(ctx, store, "o1", a1.ID); !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("revoked still bindable: %v", err)
	}
	if err := agents.AuthorizeBinding(ctx, store, "o1", a2.ID); err != nil {
		t.Fatalf("sibling agent should remain bindable: %v", err)
	}
}

func TestCommitDeniedAfterRevokeAndExpiredCert(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 1, 12, 0, 0, 0, time.UTC)
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: fixedClock{t: now.Add(time.Minute)}})
	store := memory.NewAgentStore(monitors, checks)
	ids := &seqID{}
	st, _, job := seedPrivate(t, store, monitors, ids, now, "m-authz", "ready")
	p := agent.Principal{Key: st.Key, Fingerprint: "fp"}
	leased, err := store.LeaseJob(ctx, p, job.ID, "fence-authz", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := agents.NewRevoke(store, store).Execute(ctx, agents.RevokeInput{OwnerID: "o1", AgentID: st.ID, Role: identity.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	accept := agents.NewAcceptResult(store, store, store, fixedClock{t: now.Add(time.Second)})
	if _, err := accept.Execute(ctx, agents.AcceptResultInput{
		Principal: p,
		Report:    agent.Report{ID: leased.ID, Fence: "fence-authz", Status: 200, Duration: time.Millisecond},
		Retention: time.Hour,
	}); !errors.Is(err, agent.ErrDenied) {
		t.Fatalf("revoked commit = %v", err)
	}

	st2, _, job2 := seedPrivate(t, store, monitors, ids, now, "m-expired", "ready")
	p2 := agent.Principal{Key: st2.Key, Fingerprint: "fp"}
	leased2, err := store.LeaseJob(ctx, p2, job2.ID, "fence-exp", now)
	if err != nil {
		t.Fatal(err)
	}
	st2.Expires = now.Add(-time.Minute)
	st2.Previous, st2.PreviousUntil = "", time.Time{}
	if err := store.Update(ctx, st2, st2.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := accept.Execute(ctx, agents.AcceptResultInput{
		Principal: p2,
		Report:    agent.Report{ID: leased2.ID, Fence: "fence-exp", Status: 200, Duration: time.Millisecond},
		Retention: time.Hour,
	}); !errors.Is(err, agent.ErrDenied) {
		t.Fatalf("expired cert commit = %v", err)
	}

	st3, _, job3 := seedPrivate(t, store, monitors, ids, now, "m-superseded", "ready")
	pOld := agent.Principal{Key: st3.Key, Fingerprint: "old-fp"}
	st3.Current = "new-fp"
	st3.Previous = "old-fp"
	st3.PreviousUntil = now.Add(-time.Second)
	st3.Expires = now.Add(time.Hour)
	if err := store.Update(ctx, st3, st3.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LeaseJob(ctx, pOld, job3.ID, "fence-old", now); !errors.Is(err, agent.ErrDenied) {
		t.Fatalf("superseded cert lease = %v", err)
	}
}

func TestAckReplayAfterCommit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: fixedClock{t: now.Add(time.Minute)}})
	store := memory.NewAgentStore(monitors, checks)
	ids := &seqID{}
	st, m, job := seedPrivate(t, store, monitors, ids, now, "m-ack", "ready")
	p := agent.Principal{Key: st.Key, Fingerprint: "fp"}
	leased, err := store.LeaseJob(ctx, p, job.ID, "fence-ack", now)
	if err != nil {
		t.Fatal(err)
	}
	accept := agents.NewAcceptResult(store, store, store, fixedClock{t: now})
	in := agents.AcceptResultInput{
		Principal: p,
		Report:    agent.Report{ID: leased.ID, Fence: "fence-ack", Status: 200, Duration: time.Millisecond},
		Retention: time.Hour,
	}
	ok, err := accept.Execute(ctx, in)
	if err != nil || !ok {
		t.Fatalf("first commit: %v %v (job=%+v)", ok, err, leased)
	}
	ok, err = accept.Execute(ctx, in)
	if err != nil || !ok {
		t.Fatalf("ACK replay: %v %v", ok, err)
	}
	rows, err := checks.ListByMonitor(ctx, m.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Outcome != check.OutcomeHealthy {
		t.Fatalf("history=%+v", rows)
	}
}

func TestPendingJobExpiresWithoutStarvingQuota(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: fixedClock{t: now.Add(time.Hour)}})
	store := memory.NewAgentStore(monitors, checks)
	ids := &seqID{}
	st, m, job := seedPrivate(t, store, monitors, ids, now, "m-pend", "ready")
	// Never lease — expire while still pending.
	n, err := agents.NewExpireLeases(store, store, fixedClock{t: job.Deadline.Add(time.Second)}, time.Hour).Tick(ctx)
	if err != nil || n != 1 {
		t.Fatalf("expire pending = %d %v", n, err)
	}
	out, err := store.CountOutstanding(ctx, st.Key)
	if err != nil || out != 0 {
		t.Fatalf("outstanding after expire = %d %v", out, err)
	}
	rows, err := checks.ListByMonitor(ctx, m.ID, 10)
	if err != nil || len(rows) != 1 || rows[0].FailureReason != check.ReasonLeaseExpired {
		t.Fatalf("pending expiry observation=%+v err=%v", rows, err)
	}
	// Quota freed: another outstanding slot can be taken via a second monitor.
	st2, m2, job2 := seedPrivate(t, store, monitors, ids, now.Add(time.Minute), "m-pend-2", "ready2")
	if st2.ID == "" || job2.ID == "" {
		t.Fatal("expected second dispatch after quota freed")
	}
	_ = m2
}
