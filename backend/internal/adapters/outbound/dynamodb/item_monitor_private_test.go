package dynamodb

import (
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
)

func TestMonitorItemPrivateRoundTrip(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "priv-1", OwnerID: "owner-a", Name: "Private",
		Execution: monitor.ExecutionPrivateAgent, AgentID: "agent-1", Alias: "ready",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: now, CreatedAt: now, UpdatedAt: now, Version: 1,
	})
	if err != nil {
		t.Fatalf("NewMonitor: %v", err)
	}
	item := toItem(m)
	if item.URL != "" || item.Execution != monitor.ExecutionPrivateAgent || item.AgentID != "agent-1" || item.Alias != "ready" {
		t.Fatalf("item=%#v", item)
	}
	got, err := fromItem(item)
	if err != nil {
		t.Fatalf("fromItem: %v", err)
	}
	if got.Execution != monitor.ExecutionPrivateAgent || got.URL != "" || got.AgentID != "agent-1" || got.Alias != "ready" {
		t.Fatalf("got=%#v", got)
	}
}

func TestMonitorItemLegacyPublicWithoutExecution(t *testing.T) {
	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	item := monitorItem{
		MonitorID: "legacy-1", OwnerID: "owner-a", Name: "API",
		URL: "https://example.com/health", IntervalSeconds: 30, TimeoutSeconds: 5,
		Enabled: true, Version: 1,
		CreatedAt: now.Format(timeLayout), UpdatedAt: now.Format(timeLayout),
		OwnerCreatedSK: ownerCreatedSortKey(now.Format(timeLayout), "legacy-1"),
	}
	got, err := fromItem(item)
	if err != nil {
		t.Fatalf("fromItem: %v", err)
	}
	if got.ExecutionMode() != monitor.ExecutionPublicHTTP || got.URL != "https://example.com/health" {
		t.Fatalf("got=%#v", got)
	}
}
