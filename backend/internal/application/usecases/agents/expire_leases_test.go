package agents_test

import (
	"context"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func TestExpireLeases_WritesUnknownAndBlocksLateCommit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	leaseAt := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	expireAt := leaseAt.Add(time.Minute)
	monitors := memory.NewMonitorRepository()
	expireClock := fixedClock{t: time.Date(2026, 3, 1, 12, 0, 20, 0, time.UTC)}
	checks := memory.NewCheckRepositoryWithOptions(memory.CheckRepositoryOptions{Clock: expireClock})
	store := memory.NewAgentStore(monitors, checks)

	scheduled := leaseAt.Add(-20 * time.Second)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "m1", OwnerID: "o1", Name: "private",
		Execution: monitor.ExecutionPrivateAgent, AgentID: "a1", Alias: "health",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: scheduled,
		CreatedAt:   leaseAt.Add(-time.Minute), UpdatedAt: leaseAt.Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	st, err := agent.NewState("o1", "a1", "agent-a", leaseAt)
	if err != nil {
		t.Fatal(err)
	}
	st.Current = "fp"
	st.Expires = expireAt.Add(time.Hour)
	if err := store.Create(ctx, st); err != nil {
		t.Fatal(err)
	}

	deadline := agent.LeaseDeadline(scheduled, m.Timeout)
	job, err := store.DispatchPrivate(ctx, ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: scheduled, NextDue: leaseAt.Add(10 * time.Second),
		JobID: "job-1", Deadline: deadline, ExpectedVersion: m.Version,
	})
	if err != nil {
		t.Fatal(err)
	}
	leased, err := store.LeaseJob(ctx, agent.Principal{Key: agent.Key{Owner: "o1", ID: "a1"}, Fingerprint: "fp"}, job.ID, "fence-1", scheduled)
	if err != nil {
		t.Fatal(err)
	}

	uc := agents.NewExpireLeases(store, store, fixedClock{t: deadline.Add(time.Second)}, 24*time.Hour)
	n, err := uc.Tick(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expired=%d want 1", n)
	}
	page, err := checks.ListByMonitor(ctx, m.ID, 10)
	if err != nil || len(page) != 1 {
		t.Fatalf("checks=%v err=%v", page, err)
	}
	if page[0].Outcome != check.OutcomeUnknown || page[0].FailureReason != check.ReasonLeaseExpired {
		t.Fatalf("record=%+v", page[0])
	}
	again, err := store.GetJob(ctx, leased.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != ports.RemoteJobExpired {
		t.Fatalf("status=%s", again.Status)
	}

	_, err = agents.NewAcceptResult(store, store, store, fixedClock{t: deadline.Add(time.Second)}).Execute(ctx, agents.AcceptResultInput{
		Principal: agent.Principal{Key: agent.Key{Owner: "o1", ID: "a1"}, Fingerprint: "fp"},
		Report:    agent.Report{ID: leased.ID, Fence: "fence-1", Status: 200},
		Retention: 24 * time.Hour,
	})
	if err == nil {
		t.Fatal("late commit after expiry must be denied")
	}
}
