package usecases

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/identity"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func seedPrivateMonitor(t *testing.T, repo *fakeRepo) monitor.Monitor {
	t.Helper()
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mon-priv", OwnerID: "owner-1", Name: "Private",
		Execution: monitor.ExecutionPrivateAgent, AgentID: "agent-1", Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	if err := repo.Create(context.Background(), m); err != nil {
		t.Fatalf("Create: %v", err)
	}
	return m
}

func TestUpdateMonitorPrivateOperatorTimingOnly(t *testing.T) {
	repo := newFakeRepo()
	current := seedPrivateMonitor(t, repo)
	uc := NewUpdateMonitor(repo, fakeClock{now: current.UpdatedAt.Add(time.Minute)})

	interval := 45 * time.Second
	enabled := false
	got, err := uc.Execute(context.Background(), UpdateMonitorInput{
		OwnerID: current.OwnerID, MonitorID: current.ID, ExpectedVersion: 1,
		Interval: &interval, Enabled: &enabled,
		PrivateAccess: PrivateMonitorAccess{Role: identity.RoleOperator},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if got.Enabled || got.Interval != interval || got.AgentID != "agent-1" {
		t.Fatalf("updated=%#v", got)
	}

	name := "Nope"
	_, err = uc.Execute(context.Background(), UpdateMonitorInput{
		OwnerID: current.OwnerID, MonitorID: current.ID, ExpectedVersion: 2,
		Name: &name, PrivateAccess: PrivateMonitorAccess{Role: identity.RoleOperator},
	})
	if !errors.Is(err, ports.ErrForbidden) {
		t.Fatalf("name change err=%v want forbidden", err)
	}
}

func TestUpdateMonitorPrivateAdminRebind(t *testing.T) {
	repo := newFakeRepo()
	current := seedPrivateMonitor(t, repo)
	uc := NewUpdateMonitor(repo, fakeClock{now: current.UpdatedAt.Add(time.Minute)})

	agent := "agent-2"
	alias := "alias_2"
	authorized := false
	got, err := uc.Execute(context.Background(), UpdateMonitorInput{
		OwnerID: current.OwnerID, MonitorID: current.ID, ExpectedVersion: 1,
		AgentID: &agent, Alias: &alias,
		PrivateAccess: PrivateMonitorAccess{
			Role: identity.RoleAdmin,
			AuthorizeAgent: func(ctx context.Context, ownerID, agentID string) error {
				authorized = true
				if agentID != "agent-2" {
					t.Fatalf("agent=%q", agentID)
				}
				return nil
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !authorized || got.AgentID != "agent-2" || got.Alias != "alias_2" || got.Execution != monitor.ExecutionPrivateAgent {
		t.Fatalf("updated=%#v authorized=%v", got, authorized)
	}
}
