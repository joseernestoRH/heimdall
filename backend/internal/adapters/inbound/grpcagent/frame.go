package grpcagent

import (
	"regexp"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// MaxMessageBytes is the gRPC send and receive cap for every Agents RPC.
const MaxMessageBytes = 64 << 10

const maxIDBytes = 256

var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidateAgentFrame checks one inbound stream message before any port call.
// Reasons are the closed probe set. Server-only missing-observation reasons
// are rejected here.
func ValidateAgentFrame(frame *agentv1.AgentFrame) error {
	if frame == nil || frame.Value == nil {
		return status.Error(codes.InvalidArgument, "empty frame")
	}
	switch v := frame.Value.(type) {
	case *agentv1.AgentFrame_Heartbeat:
		if v.Heartbeat == nil {
			return status.Error(codes.InvalidArgument, "empty frame")
		}
		if _, err := normalizeCapacity(v.Heartbeat.GetCapacity()); err != nil {
			return err
		}
		return nil
	case *agentv1.AgentFrame_Result:
		return validateResult(v.Result)
	default:
		return status.Error(codes.InvalidArgument, "empty frame")
	}
}

func validateResult(res *agentv1.Result) error {
	if res == nil || !idOK(res.GetId()) || !idOK(res.GetFence()) {
		return status.Error(codes.InvalidArgument, "invalid result")
	}
	if !allowedResultReason(res.GetReason()) {
		return status.Error(codes.InvalidArgument, "invalid result reason")
	}
	code := res.GetStatusCode()
	if code != 0 && (code < 100 || code > 599) {
		return status.Error(codes.InvalidArgument, "invalid result status")
	}
	return nil
}

func normalizeCapacity(capacity uint32) (int, error) {
	if capacity > uint32(agent.Workers) {
		return 0, status.Error(codes.InvalidArgument, "capacity exceeds workers")
	}
	return int(capacity), nil
}

func allowedResultReason(reason string) bool {
	switch check.FailureReason(reason) {
	case "",
		check.ReasonDNS,
		check.ReasonPolicyDenied,
		check.ReasonConnect,
		check.ReasonTLS,
		check.ReasonTimeout,
		check.ReasonRedirectDenied,
		check.ReasonResponseTooLarge,
		check.ReasonHTTP4xx,
		check.ReasonHTTP5xx,
		check.ReasonInvalidURL,
		check.ReasonCanceled:
		return true
	default:
		return false
	}
}

func idOK(v string) bool {
	if v == "" || len(v) > maxIDBytes {
		return false
	}
	for _, r := range v {
		if r <= ' ' || r == 0x7f {
			return false
		}
	}
	return true
}

func aliasOK(alias string) bool {
	return aliasPattern.MatchString(alias)
}

// deliverable reports whether a stored job may be leased onto the stream.
// The alias must be an opaque token. URLs are never deliverable.
func deliverable(j agent.Job, now time.Time) bool {
	if j.ID == "" || !aliasOK(j.Alias) {
		return false
	}
	if j.Timeout < time.Second || j.Timeout > time.Minute {
		return false
	}
	return j.Deadline.After(now)
}

// outboundJob builds the stream payload. Only the alias is copied from the
// monitor binding; the message has no URL field and none is added.
// TimeoutSeconds is min(configured timeout, remaining lease time).
func outboundJob(j agent.Job, now time.Time) (*agentv1.Job, error) {
	if j.Fence == "" || !deliverable(j, now) {
		return nil, agent.ErrInvalid
	}
	timeout := j.Timeout
	if remaining := j.Deadline.Sub(now); remaining < timeout {
		timeout = remaining
	}
	secs := uint32(timeout / time.Second)
	if secs < 1 {
		return nil, agent.ErrInvalid
	}
	if secs > 60 {
		secs = 60
	}
	return &agentv1.Job{
		Id:             j.ID,
		Fence:          j.Fence,
		Alias:          j.Alias,
		TimeoutSeconds: secs,
		DeadlineUnixMs: j.Deadline.UnixMilli(),
	}, nil
}
