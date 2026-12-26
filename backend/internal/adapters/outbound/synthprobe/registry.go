package synthprobe

import (
	"context"
	"fmt"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

func boundTimeout(ctx context.Context, specTimeout, fallback time.Duration) time.Duration {
	timeout := specTimeout
	if timeout <= 0 {
		timeout = fallback
	}
	if deadline, ok := ctx.Deadline(); ok {
		remain := time.Until(deadline)
		if remain > 0 && (timeout <= 0 || timeout > remain) {
			timeout = remain
		}
	}
	if timeout <= 0 {
		return fallback
	}
	return timeout
}

// Registry dispatches typed public synthetic probes.
type Registry struct {
	HTTP   ports.ProbeClient
	TCP    Runner
	DNS    Runner
	TLS    Runner
	Assert Runner
	Steps  Runner
}

// Runner executes one probe family.
type Runner interface {
	Run(ctx context.Context, spec probe.Spec) (check.Result, error)
}

var _ ports.ProbeRegistry = (*Registry)(nil)

// Run validates the spec then delegates.
func (r *Registry) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	if err := ctx.Err(); err != nil {
		return check.Result{}, err
	}
	if err := spec.Validate(); err != nil {
		return check.Result{}, err
	}
	if deadline, ok := ctx.Deadline(); ok {
		spec = spec.CapForExecution(time.Until(deadline))
	} else {
		spec = spec.CapForExecution(probe.MaxTotalDeadline)
	}
	return r.run(ctx, spec)
}

// RunForOwner executes a probe with owner-scoped secret resolution.
func (r *Registry) RunForOwner(ctx context.Context, ownerID string, spec probe.Spec) (check.Result, error) {
	return r.Run(WithOwner(ctx, ownerID), spec)
}

func (r *Registry) run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	switch spec.Type {
	case probe.TypeHTTP, "":
		if r.HTTP == nil || spec.HTTP == nil {
			return check.Result{}, fmt.Errorf("http probe not configured")
		}
		return r.HTTP.Check(ctx, ports.ProbeRequest{URL: spec.HTTP.URL, Timeout: spec.HTTP.Timeout})
	case probe.TypeTCP:
		return r.require(r.TCP).Run(ctx, spec)
	case probe.TypeDNS:
		return r.require(r.DNS).Run(ctx, spec)
	case probe.TypeTLSExpiry:
		return r.require(r.TLS).Run(ctx, spec)
	case probe.TypeHTTPAssert:
		return r.require(r.Assert).Run(ctx, spec)
	case probe.TypeMultiStep:
		return r.require(r.Steps).Run(ctx, spec)
	default:
		return check.Result{}, probe.ErrInvalidType
	}
}

func (r *Registry) require(runner Runner) Runner {
	if runner == nil {
		return rejectingRunner{}
	}
	return runner
}

type rejectingRunner struct{}

func (rejectingRunner) Run(context.Context, probe.Spec) (check.Result, error) {
	return check.Result{}, fmt.Errorf("probe runner not configured")
}
