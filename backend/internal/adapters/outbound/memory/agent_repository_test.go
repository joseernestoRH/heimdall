package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

type agentTestClock struct{ t time.Time }

func (c agentTestClock) Now() time.Time { return c.t }

func TestAgentStoreQuotaLeaseAndIdempotentCommit(t *testing.T) {
	ctx := context.Background()
	monitors := NewMonitorRepository()
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	checks := NewCheckRepositoryWithOptions(CheckRepositoryOptions{Clock: agentTestClock{t: now}})
	counted := &putCounter{CheckRepository: checks}
	store := NewAgentStore(monitors, counted)

	for i := 0; i < agent.MaxAgents; i++ {
		st, err := agent.NewState("owner-a", string(rune('a'+i)), "agent", now)
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Create(ctx, st); err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	extra, err := agent.NewState("owner-a", "overflow", "agent", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, extra); !errors.Is(err, ports.ErrQuotaExceeded) {
		t.Fatalf("quota error = %v", err)
	}
	other, err := agent.NewState("owner-b", "b1", "agent", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, other); err != nil {
		t.Fatalf("other owner: %v", err)
	}

	ag, err := agent.NewState("owner-c", "agent-1", "edge", now)
	if err != nil {
		t.Fatal(err)
	}
	ag.Capacity = 1
	ag.Current = "fp-c"
	ag.Expires = now.Add(time.Hour)
	if err := store.Create(ctx, ag); err != nil {
		t.Fatal(err)
	}
	principal := agent.Principal{Key: agent.Key{Owner: "owner-c", ID: "agent-1"}, Fingerprint: "fp-c"}
	m1 := putPrivateMonitor(t, monitors, "m1", "owner-c", "agent-1", now)
	m2 := putPrivateMonitor(t, monitors, "m2", "owner-c", "agent-1", now)
	next := now.Add(m1.Interval)
	if _, err := store.DispatchPrivate(ctx, dispatchIn(m1, "job-1", next)); err != nil {
		t.Fatal(err)
	}
	got, err := monitors.GetByID(ctx, m1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !got.NextCheckAt.Equal(next) || got.Version != m1.Version {
		t.Fatalf("schedule = %s version %d", got.NextCheckAt, got.Version)
	}
	stale := m1
	stale.Version = 99
	if _, err := store.DispatchPrivate(ctx, dispatchIn(stale, "job-stale", next)); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("stale version = %v", err)
	}
	if again, err := monitors.GetByID(ctx, m1.ID); err != nil || !again.NextCheckAt.Equal(next) {
		t.Fatalf("stale dispatch moved schedule: %+v %v", again.NextCheckAt, err)
	}

	if _, err := store.DispatchPrivate(ctx, dispatchIn(m2, "job-2", next)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.LeaseJob(ctx, principal, "job-1", "", now); !errors.Is(err, agent.ErrInvalid) {
		t.Fatalf("empty fence = %v", err)
	}
	leased, err := store.LeaseJob(ctx, principal, "job-1", "fence-1", now)
	if err != nil {
		t.Fatal(err)
	}
	if leased.Fence != "fence-1" || leased.Status != ports.RemoteJobLeased {
		t.Fatalf("leased = %+v", leased)
	}
	if _, err := store.LeaseJob(ctx, principal, "job-1", "fence-2", now); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("second lease = %v", err)
	}
	if _, err := store.LeaseJob(ctx, principal, "job-2", "fence-2", now); !errors.Is(err, agent.ErrBusy) {
		t.Fatalf("capacity = %v", err)
	}
	if _, err := store.LeaseJob(ctx, agent.Principal{Key: agent.Key{Owner: "owner-c", ID: "other"}, Fingerprint: "fp-x"}, "job-2", "fence-x", now); !errors.Is(err, agent.ErrDenied) {
		t.Fatalf("foreign lease = %v", err)
	}

	res, err := leased.Result(agent.Report{ID: leased.ID, Fence: leased.Fence, Status: 204, Duration: time.Millisecond}, now)
	if err != nil {
		t.Fatal(err)
	}
	rec, err := check.NewRecord(leased.MonitorID, leased.ScheduledAt, res, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	in := ports.CommitRemoteResultInput{Principal: principal, Job: leased, Report: agent.Report{ID: leased.ID, Fence: leased.Fence}, Result: res, Record: rec, Now: now}
	if err := store.Commit(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := store.Commit(ctx, in); err != nil {
		t.Fatalf("replay: %v", err)
	}
	if counted.puts != 1 {
		t.Fatalf("puts = %d, want 1", counted.puts)
	}
	rows, err := checks.ListByMonitor(ctx, leased.MonitorID, 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("history = %+v %v", rows, err)
	}
}

func TestAgentStoreQueueBoundAndCursor(t *testing.T) {
	ctx := context.Background()
	monitors := NewMonitorRepository()
	store := NewAgentStore(monitors, NewCheckRepository())
	now := time.Date(2026, 12, 16, 16, 0, 0, 0, time.UTC)
	ag, err := agent.NewState("owner-q", "agent-q", "queue", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, ag); err != nil {
		t.Fatal(err)
	}
	second, err := agent.NewState("owner-q", "agent-r", "queue-2", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, second); err != nil {
		t.Fatal(err)
	}
	due := now
	for i := 0; i < agent.MaxJobs; i++ {
		m := putPrivateMonitor(t, monitors, "mq-"+itoa(i), "owner-q", "agent-q", due)
		next := due.Add(m.Interval)
		if _, err := store.DispatchPrivate(ctx, dispatchIn(m, "jq-"+itoa(i), next)); err != nil {
			t.Fatalf("dispatch %d: %v", i, err)
		}
		due = next
	}
	blocked := putPrivateMonitor(t, monitors, "mq-block", "owner-q", "agent-q", due)
	before, err := monitors.GetByID(ctx, blocked.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DispatchPrivate(ctx, dispatchIn(blocked, "jq-block", due.Add(blocked.Interval))); !errors.Is(err, agent.ErrBusy) {
		t.Fatalf("busy = %v", err)
	}
	after, err := monitors.GetByID(ctx, blocked.ID)
	if err != nil || !after.NextCheckAt.Equal(before.NextCheckAt) {
		t.Fatalf("busy dispatch moved schedule to %s", after.NextCheckAt)
	}

	page, err := store.ListByOwner(ctx, "owner-q", 1, "")
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("page = %+v %v", page, err)
	}
	if _, err := store.ListByOwner(ctx, "owner-q", 1, "not-a-cursor"); !errors.Is(err, ports.ErrInvalidCursor) {
		t.Fatalf("cursor = %v", err)
	}
}

func TestAgentStoreGrantOnceAndSessionReplace(t *testing.T) {
	ctx := context.Background()
	store := NewAgentStore(nil, nil)
	now := time.Date(2026, 12, 16, 17, 0, 0, 0, time.UTC)
	exp := now.Add(agent.GrantTTL)
	g := ports.EnrollmentGrant{OwnerID: "o", AgentID: "a", Hash: "h", ExpiresAt: exp}
	if err := store.PutGrant(ctx, g); err != nil {
		t.Fatal(err)
	}
	if err := store.PutGrant(ctx, g); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate grant = %v", err)
	}
	got, err := store.ConsumeGrant(ctx, "h", now)
	if err != nil || got.AgentID != "a" {
		t.Fatalf("consume = %+v %v", got, err)
	}
	if _, err := store.ConsumeGrant(ctx, "h", now); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("second consume = %v", err)
	}
	late := ports.EnrollmentGrant{OwnerID: "o", AgentID: "a", Hash: "late", ExpiresAt: now}
	if err := store.PutGrant(ctx, late); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConsumeGrant(ctx, "late", now); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("expired = %v", err)
	}

	key := agent.Key{Owner: "o", ID: "a"}
	if err := store.Register(ctx, ports.AgentSession{Key: key, SessionID: "s1", Capacity: 4, LastBeat: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.Register(ctx, ports.AgentSession{Key: key, SessionID: "s2", Capacity: 2, LastBeat: now}); err != nil {
		t.Fatal(err)
	}
	sess, ok := store.GetSession(ctx, key)
	if !ok || sess.SessionID != "s2" {
		t.Fatalf("session = %+v ok=%v", sess, ok)
	}
	if err := store.Unregister(ctx, key, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.GetSession(ctx, key); !ok {
		t.Fatal("mismatched unregister dropped the live session")
	}
	if err := store.Disconnect(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, ok := store.GetSession(ctx, key); ok {
		t.Fatal("disconnect left a session")
	}
}

type putCounter struct {
	*CheckRepository
	puts int
}

func (p *putCounter) Put(ctx context.Context, rec check.Record) error {
	p.puts++
	return p.CheckRepository.Put(ctx, rec)
}

func putPrivateMonitor(t *testing.T, repo *MonitorRepository, id, owner, agentID string, due time.Time) monitor.Monitor {
	t.Helper()
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: id, OwnerID: owner, Name: "Private " + id,
		Execution: monitor.ExecutionPrivateAgent, AgentID: agentID, Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: due, CreatedAt: due, UpdatedAt: due, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	return m
}

func dispatchIn(m monitor.Monitor, jobID string, next time.Time) ports.DispatchPrivateInput {
	return ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: m.NextCheckAt, NextDue: next,
		JobID: jobID, Deadline: agent.LeaseDeadline(m.NextCheckAt, m.Timeout),
		ExpectedVersion: m.Version,
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [4]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
