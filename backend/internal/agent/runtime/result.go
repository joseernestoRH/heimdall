package runtime

import (
	"errors"
	"math"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// AllowedReason reports whether reason is in the closed set the control plane accepts.
func AllowedReason(reason string) bool {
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

// ToResult maps a local probe observation onto the wire result.
// The payload carries a closed reason, status and duration. It has no URL or error text.
func ToResult(id, fence string, res check.Result) (*agentv1.Result, error) {
	if id == "" || fence == "" {
		return nil, errors.New("missing job identity")
	}
	reason := string(res.FailureReason)
	if res.Outcome == check.OutcomeHealthy {
		reason = ""
	}
	if !AllowedReason(reason) {
		return nil, errors.New("unsupported result reason")
	}
	out := &agentv1.Result{Id: id, Fence: fence, Reason: reason}
	if res.StatusCode != nil {
		code := *res.StatusCode
		if code < 0 || code > 599 {
			return nil, errors.New("unsupported result status")
		}
		out.StatusCode = uint32(code)
	}
	if res.Duration < 0 {
		return nil, errors.New("negative result duration")
	}
	ms := res.Duration / time.Millisecond
	if ms > math.MaxUint32 {
		ms = math.MaxUint32
	}
	out.DurationMs = uint32(ms)
	return out, nil
}

func resultFrame(res *agentv1.Result) *agentv1.AgentFrame {
	cloned := proto.Clone(res).(*agentv1.Result)
	return &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Result{Result: cloned}}
}

func heartbeatFrame(capacity uint32) *agentv1.AgentFrame {
	if capacity > MaxWorkers {
		capacity = MaxWorkers
	}
	return &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Heartbeat{Heartbeat: &agentv1.Heartbeat{Capacity: capacity}}}
}

func forcedResult(job *agentv1.Job, reason check.FailureReason) *agentv1.Result {
	id, fence := "", ""
	if job != nil {
		id, fence = job.GetId(), job.GetFence()
	}
	return &agentv1.Result{Id: id, Fence: fence, Reason: string(reason)}
}
