package dynamodb_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	ddbadapter "github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/dynamodb"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func TestAgentJobIntegration_CommitExpireRaceAndCounters(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	agentsTable, monitorsTable, checksTable := "heimdall-agents-it", "heimdall-monitors-it", "heimdall-checks-it"
	if err := ddbadapter.EnsureAgentsTable(ctx, client, agentsTable); err != nil {
		t.Fatalf("agents table: %v", err)
	}
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, monitorsTable); err != nil {
		t.Fatalf("monitors table: %v", err)
	}
	if err := ddbadapter.EnsureChecksTable(ctx, client, checksTable); err != nil {
		t.Fatalf("checks table: %v", err)
	}
	checks, err := ddbadapter.NewCheckRepository(client, checksTable)
	if err != nil {
		t.Fatal(err)
	}
	monitors, err := ddbadapter.NewMonitorRepository(client, monitorsTable)
	if err != nil {
		t.Fatal(err)
	}
	agents := ddbadapter.NewAgentRepository(client, agentsTable)
	jobs := ddbadapter.NewAgentJobRepository(client, agentsTable, monitorsTable, checksTable, checks)

	now := time.Now().UTC().Truncate(time.Second)
	st, err := agent.NewState("owner-it", "agent-it", "edge", now)
	if err != nil {
		t.Fatal(err)
	}
	st.Current = "fp-it"
	st.Expires = now.Add(2 * time.Hour)
	st.Capacity = agent.Workers
	if err := agents.Create(ctx, st); err != nil {
		t.Fatal(err)
	}
	principal := agent.Principal{Key: st.Key, Fingerprint: st.Current}

	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mon-it", OwnerID: st.Owner, Name: "Private IT",
		Execution: monitor.ExecutionPrivateAgent, AgentID: st.ID, Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}

	deadline := agent.LeaseDeadline(now, m.Timeout)
	job, err := jobs.DispatchPrivate(ctx, ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: now, NextDue: now.Add(m.Interval),
		JobID: "job-it-1", Deadline: deadline, ExpectedVersion: m.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	leased, err := jobs.LeaseJob(ctx, principal, job.ID, "fence-it", now)
	if err != nil {
		t.Fatal(err)
	}

	res, err := leased.Result(agent.Report{ID: leased.ID, Fence: leased.Fence, Status: 200, Duration: time.Millisecond}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := check.NewRecord(leased.MonitorID, leased.ScheduledAt, res, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	unknown := agent.Missing(check.ReasonLeaseExpired, deadline.Add(time.Second))
	unknownRec, err := check.NewRecord(leased.MonitorID, leased.ScheduledAt, unknown, 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	var commitErr, expireErr error
	wg.Add(2)
	go func() {
		defer wg.Done()
		commitErr = jobs.Commit(ctx, ports.CommitRemoteResultInput{
			Principal: principal, Job: leased, Report: agent.Report{ID: leased.ID, Fence: leased.Fence},
			Result: res, Record: rec, Now: now.Add(time.Second),
		})
	}()
	go func() {
		defer wg.Done()
		expireErr = jobs.Expire(ctx, ports.ExpireRemoteJobInput{
			Job: leased, Record: unknownRec, Now: deadline.Add(time.Second),
		})
	}()
	wg.Wait()

	if commitErr != nil && expireErr != nil {
		t.Fatalf("both failed: commit=%v expire=%v", commitErr, expireErr)
	}
	rows, err := checks.ListByMonitor(ctx, m.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("want exactly one observation, got %d", len(rows))
	}
	final, err := jobs.GetJob(ctx, leased.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != ports.RemoteJobCompleted && final.Status != ports.RemoteJobExpired {
		t.Fatalf("status=%s", final.Status)
	}

	// Duplicate report after terminal state: ACK only when check exists.
	if final.Status == ports.RemoteJobCompleted {
		if err := jobs.Commit(ctx, ports.CommitRemoteResultInput{
			Principal: principal, Job: final, Report: agent.Report{ID: leased.ID, Fence: leased.Fence},
			Result: res, Record: rec, Now: now.Add(2 * time.Second),
		}); err != nil {
			t.Fatalf("ACK replay: %v", err)
		}
	}

	open, err := jobs.CountOutstanding(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	if open != 0 {
		t.Fatalf("openCount=%d want 0", open)
	}
}

func TestAgentJobIntegration_RevokeBetweenLeaseAndCommit(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	agentsTable, monitorsTable, checksTable := "heimdall-agents-authz", "heimdall-monitors-authz", "heimdall-checks-authz"
	if err := ddbadapter.EnsureAgentsTable(ctx, client, agentsTable); err != nil {
		t.Fatal(err)
	}
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, monitorsTable); err != nil {
		t.Fatal(err)
	}
	if err := ddbadapter.EnsureChecksTable(ctx, client, checksTable); err != nil {
		t.Fatal(err)
	}
	checks, err := ddbadapter.NewCheckRepository(client, checksTable)
	if err != nil {
		t.Fatal(err)
	}
	monitors, err := ddbadapter.NewMonitorRepository(client, monitorsTable)
	if err != nil {
		t.Fatal(err)
	}
	agents := ddbadapter.NewAgentRepository(client, agentsTable)
	jobs := ddbadapter.NewAgentJobRepository(client, agentsTable, monitorsTable, checksTable, checks)

	now := time.Now().UTC().Truncate(time.Second)
	st, err := agent.NewState("owner-rz", "agent-rz", "edge", now)
	if err != nil {
		t.Fatal(err)
	}
	st.Current = "fp-rz"
	st.Expires = now.Add(time.Hour)
	if err := agents.Create(ctx, st); err != nil {
		t.Fatal(err)
	}
	principal := agent.Principal{Key: st.Key, Fingerprint: st.Current}
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mon-rz", OwnerID: st.Owner, Name: "rz",
		Execution: monitor.ExecutionPrivateAgent, AgentID: st.ID, Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	job, err := jobs.DispatchPrivate(ctx, ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: now, NextDue: now.Add(m.Interval),
		JobID: "job-rz", Deadline: agent.LeaseDeadline(now, m.Timeout), ExpectedVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	leased, err := jobs.LeaseJob(ctx, principal, job.ID, "fence-rz", now)
	if err != nil {
		t.Fatal(err)
	}
	st.Revoked = true
	st.Revision++
	if err := agents.Update(ctx, st, st.Revision-1); err != nil {
		t.Fatal(err)
	}
	res, err := leased.Result(agent.Report{ID: leased.ID, Fence: leased.Fence, Status: 200, Duration: time.Millisecond}, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := check.NewRecord(leased.MonitorID, leased.ScheduledAt, res, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	err = jobs.Commit(ctx, ports.CommitRemoteResultInput{
		Principal: principal, Job: leased, Report: agent.Report{ID: leased.ID, Fence: leased.Fence},
		Result: res, Record: rec, Now: now.Add(time.Second),
	})
	if err == nil || (!errors.Is(err, ports.ErrConflict) && !errors.Is(err, agent.ErrDenied)) {
		t.Fatalf("revoked commit = %v", err)
	}

	// Superseded previous fingerprint must not lease.
	st2, err := agent.NewState("owner-rz", "agent-old", "edge2", now)
	if err != nil {
		t.Fatal(err)
	}
	st2.Current = "new-fp"
	st2.Previous = "old-fp"
	st2.PreviousUntil = now.Add(-time.Minute)
	st2.Expires = now.Add(time.Hour)
	if err := agents.Create(ctx, st2); err != nil {
		t.Fatal(err)
	}
	m2, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mon-old", OwnerID: st2.Owner, Name: "old",
		Execution: monitor.ExecutionPrivateAgent, AgentID: st2.ID, Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m2); err != nil {
		t.Fatal(err)
	}
	job2, err := jobs.DispatchPrivate(ctx, ports.DispatchPrivateInput{
		Monitor: m2, ScheduledAt: now, NextDue: now.Add(m2.Interval),
		JobID: "job-old", Deadline: agent.LeaseDeadline(now, m2.Timeout), ExpectedVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = jobs.LeaseJob(ctx, agent.Principal{Key: st2.Key, Fingerprint: "old-fp"}, job2.ID, "fence-old", now)
	if err == nil || (!errors.Is(err, ports.ErrConflict) && !errors.Is(err, agent.ErrDenied)) {
		t.Fatalf("superseded lease = %v", err)
	}
}

func TestAgentJobIntegration_PendingExpireDoesNotLeakLeasedCount(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatal(err)
	}
	agentsTable, monitorsTable, checksTable := "heimdall-agents-cnt", "heimdall-monitors-cnt", "heimdall-checks-cnt"
	if err := ddbadapter.EnsureAgentsTable(ctx, client, agentsTable); err != nil {
		t.Fatal(err)
	}
	if err := ddbadapter.EnsureMonitorsTable(ctx, client, monitorsTable); err != nil {
		t.Fatal(err)
	}
	if err := ddbadapter.EnsureChecksTable(ctx, client, checksTable); err != nil {
		t.Fatal(err)
	}
	checks, err := ddbadapter.NewCheckRepository(client, checksTable)
	if err != nil {
		t.Fatal(err)
	}
	monitors, err := ddbadapter.NewMonitorRepository(client, monitorsTable)
	if err != nil {
		t.Fatal(err)
	}
	agents := ddbadapter.NewAgentRepository(client, agentsTable)
	jobs := ddbadapter.NewAgentJobRepository(client, agentsTable, monitorsTable, checksTable, checks)

	now := time.Now().UTC().Truncate(time.Second)
	st, err := agent.NewState("owner-c", "agent-c", "edge", now)
	if err != nil {
		t.Fatal(err)
	}
	st.Current = "fp-c"
	st.Expires = now.Add(time.Hour)
	if err := agents.Create(ctx, st); err != nil {
		t.Fatal(err)
	}
	principal := agent.Principal{Key: st.Key, Fingerprint: st.Current}
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mon-c", OwnerID: st.Owner, Name: "c",
		Execution: monitor.ExecutionPrivateAgent, AgentID: st.ID, Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	deadline := now.Add(2 * time.Second)
	job, err := jobs.DispatchPrivate(ctx, ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: now, NextDue: now.Add(m.Interval),
		JobID: "job-pending", Deadline: deadline, ExpectedVersion: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	var leaseErr, expireErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, leaseErr = jobs.LeaseJob(ctx, principal, job.ID, "fence-race", now.Add(time.Second))
	}()
	go func() {
		defer wg.Done()
		unknown := agent.Missing(check.ReasonLeaseExpired, deadline.Add(time.Second))
		rec, err := check.NewRecord(job.MonitorID, job.ScheduledAt, unknown, time.Hour)
		if err != nil {
			expireErr = err
			return
		}
		expireErr = jobs.Expire(ctx, ports.ExpireRemoteJobInput{Job: job, Record: rec, Now: deadline.Add(time.Second)})
	}()
	wg.Wait()

	final, err := jobs.GetJob(ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	open, err := jobs.CountOutstanding(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	if open < 0 {
		t.Fatalf("openCount underflow %d (lease=%v expire=%v status=%s)", open, leaseErr, expireErr, final.Status)
	}
	if final.Status == ports.RemoteJobExpired || final.Status == ports.RemoteJobCompleted {
		if open != 0 {
			t.Fatalf("terminal openCount=%d status=%s", open, final.Status)
		}
	}
}

func TestAgentPresenceIntegration_RecordBeatAndKeepOnUpdate(t *testing.T) {
	ctx := context.Background()
	endpoint, terminate := startDynamoDBLocal(t, ctx)
	defer terminate()

	client, err := ddbadapter.NewClient(ctx, ddbadapter.ClientConfig{
		Region: "us-east-1", Endpoint: endpoint, AccessKeyID: "local", SecretAccessKey: "local",
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	table := "heimdall-agents-presence-it"
	if err := ddbadapter.EnsureAgentsTable(ctx, client, table); err != nil {
		t.Fatalf("agents table: %v", err)
	}
	agents := ddbadapter.NewAgentRepository(client, table)
	now := time.Now().UTC().Truncate(time.Second)
	st, err := agent.NewState("owner-it", "agent-presence", "edge", now)
	if err != nil {
		t.Fatal(err)
	}
	st.Current = "fp-it"
	st.Expires = now.Add(2 * time.Hour)
	if err := agents.Create(ctx, st); err != nil {
		t.Fatal(err)
	}
	got, err := agents.Get(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	if !got.LastBeat.IsZero() || got.Status(now) != "offline" {
		t.Fatalf("pre-beat status=%s lastBeat=%v", got.Status(now), got.LastBeat)
	}
	if err := agents.RecordPresence(ctx, st.Key, 3, now); err != nil {
		t.Fatal(err)
	}
	got, err = agents.Get(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastBeat.IsZero() || got.Capacity != 3 || got.Status(now) != "online" {
		t.Fatalf("after beat status=%s lastBeat=%v cap=%d", got.Status(now), got.LastBeat, got.Capacity)
	}
	got.Name = "edge-renamed"
	if err := agents.Update(ctx, got, got.Revision); err != nil {
		t.Fatal(err)
	}
	got, err = agents.Get(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastBeat.IsZero() || got.Status(now) != "online" || got.Name != "edge-renamed" {
		t.Fatalf("update wiped presence status=%s lastBeat=%v name=%s", got.Status(now), got.LastBeat, got.Name)
	}
	got.Revoked = true
	if err := agents.Update(ctx, got, got.Revision); err != nil {
		t.Fatal(err)
	}
	if err := agents.RecordPresence(ctx, st.Key, 1, now.Add(time.Second)); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("revoked presence err=%v", err)
	}
}
