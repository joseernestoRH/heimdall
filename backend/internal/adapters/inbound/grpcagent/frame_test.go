package grpcagent

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

func TestValidateAgentFrame(t *testing.T) {
	t.Parallel()
	ok := &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Result{Result: &agentv1.Result{
		Id: "job-1", Fence: "fence-1", StatusCode: 204, Reason: "dns",
	}}}
	cases := []struct {
		name string
		in   *agentv1.AgentFrame
		code codes.Code
	}{
		{name: "nil", code: codes.InvalidArgument},
		{name: "empty", in: &agentv1.AgentFrame{}, code: codes.InvalidArgument},
		{name: "nil heartbeat", in: &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Heartbeat{}}, code: codes.InvalidArgument},
		{name: "capacity", in: &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Heartbeat{Heartbeat: &agentv1.Heartbeat{Capacity: 5}}}, code: codes.InvalidArgument},
		{name: "zero capacity", in: &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Heartbeat{Heartbeat: &agentv1.Heartbeat{}}}},
		{name: "missing id", in: &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Result{Result: &agentv1.Result{Fence: "f"}}}, code: codes.InvalidArgument},
		{name: "bad reason", in: &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Result{Result: &agentv1.Result{Id: "j", Fence: "f", Reason: "agent_offline"}}}, code: codes.InvalidArgument},
		{name: "bad status", in: &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Result{Result: &agentv1.Result{Id: "j", Fence: "f", StatusCode: 99}}}, code: codes.InvalidArgument},
		{name: "ok", in: ok},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateAgentFrame(tc.in)
			if status.Code(err) != tc.code {
				t.Fatalf("code = %s err = %v", status.Code(err), err)
			}
		})
	}
}

func TestOutboundJobCarriesAliasOnly(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	msg, err := outboundJob(agent.Job{
		ID: "job-1", Fence: "fence-1", Alias: "billing_api",
		Timeout: 5 * time.Second, Deadline: now.Add(time.Minute),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	if msg.GetAlias() != "billing_api" || msg.GetId() != "job-1" || msg.GetTimeoutSeconds() != 5 {
		t.Fatalf("job = %+v", msg)
	}
	if strings.Contains(msg.String(), "://") || strings.Contains(msg.String(), "url") {
		t.Fatalf("job text = %s", msg.String())
	}
	fields := msg.ProtoReflect().Descriptor().Fields()
	for i := 0; i < fields.Len(); i++ {
		name := string(fields.Get(i).Name())
		switch name {
		case "id", "fence", "alias", "timeout_seconds", "deadline_unix_ms":
		default:
			t.Fatalf("unexpected job field %s", name)
		}
	}
	if deliverable(agent.Job{ID: "j", Alias: "http://10.0.0.8/x", Timeout: time.Second, Deadline: now.Add(time.Second)}, now) {
		t.Fatal("URL alias must not be deliverable")
	}
	if _, err := outboundJob(agent.Job{ID: "j", Fence: "f", Alias: "http://10.0.0.8/x", Timeout: time.Second, Deadline: now.Add(time.Second)}, now); err == nil {
		t.Fatal("expected URL alias rejection")
	}
}

func TestMaxMessageBytes(t *testing.T) {
	t.Parallel()
	if MaxMessageBytes != 64<<10 {
		t.Fatalf("max = %d", MaxMessageBytes)
	}
}
