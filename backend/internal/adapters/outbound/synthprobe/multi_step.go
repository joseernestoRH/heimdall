package synthprobe

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

// SecretResolver returns a header value for an opaque secret ID (never logged).
type SecretResolver interface {
	ResolveHeader(ctx context.Context, ownerID, secretID string) (string, error)
}

// MultiStepRunner runs bounded sequential HTTP steps with extracts.
type MultiStepRunner struct {
	Doer    HTTPDoer
	Secrets SecretResolver
	OwnerID string // set per-execution via WithOwner when wiring
}

// WithOwner returns a shallow copy bound to an owner for secret resolution.
func (m *MultiStepRunner) WithOwner(ownerID string) *MultiStepRunner {
	cp := *m
	cp.OwnerID = ownerID
	return &cp
}

// Run executes steps under a shared MaxTotalDeadline.
func (m *MultiStepRunner) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	if len(spec.Steps) == 0 {
		return check.Result{}, probe.ErrInvalidSpec
	}
	start := time.Now()
	deadline := probe.MaxTotalDeadline
	cctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()

	vars := map[string]string{}
	extractBudget := 0
	var lastStatus int
	for i, step := range spec.Steps {
		if err := cctx.Err(); err != nil {
			return check.Unhealthy(check.ReasonTimeout, nil, time.Since(start), time.Now()), nil
		}
		url := expand(step.URL, vars)
		method := step.Method
		if method == "" {
			method = http.MethodGet
		}
		hdr := http.Header{}
		if sid := strings.TrimSpace(step.SecretHeader); sid != "" {
			if m.Secrets == nil {
				return check.Unhealthy(check.ReasonAssertFailed, nil, time.Since(start), time.Now()), nil
			}
			val, err := m.Secrets.ResolveHeader(cctx, m.OwnerID, sid)
			if err != nil {
				if errors.Is(err, ports.ErrNotFound) {
					return check.Unhealthy(check.ReasonAssertFailed, nil, time.Since(start), time.Now()), nil
				}
				return check.Result{}, err
			}
			hdr.Set("Authorization", val)
		}
		stepTimeout := step.Timeout
		if stepTimeout <= 0 {
			stepTimeout = 10 * time.Second
		}
		sctx, scancel := context.WithTimeout(cctx, stepTimeout)
		status, respHdr, body, transportReason, err := m.Doer.Do(sctx, method, url, hdr, probe.MaxResponseBody)
		scancel()
		if err != nil {
			return check.Result{}, err
		}
		if transportReason != "" {
			return check.Unhealthy(transportReason, nil, time.Since(start), time.Now()), nil
		}
		lastStatus = status
		if step.Assert != nil {
			as := *step.Assert
			as.URL = url
			if expect := as.ExpectStatus; expect != 0 && status != expect {
				code := status
				return check.Unhealthy(check.ReasonStepFailed, &code, time.Since(start), time.Now()), nil
			}
			if name := strings.TrimSpace(as.HeaderName); name != "" {
				got := respHdr.Get(name)
				if as.HeaderValue != "" && got != as.HeaderValue {
					code := status
					return check.Unhealthy(check.ReasonStepFailed, &code, time.Since(start), time.Now()), nil
				}
			}
			if path := strings.TrimSpace(as.JSONPath); path != "" {
				val, ok := jsonPath(body, path)
				if as.JSONMustExist && !ok {
					code := status
					return check.Unhealthy(check.ReasonStepFailed, &code, time.Since(start), time.Now()), nil
				}
				if as.JSONEquals != "" && (!ok || val != as.JSONEquals) {
					code := status
					return check.Unhealthy(check.ReasonStepFailed, &code, time.Since(start), time.Now()), nil
				}
			}
		} else if status < 200 || status > 299 {
			code := status
			return check.Unhealthy(check.ReasonStepFailed, &code, time.Since(start), time.Now()), nil
		}
		for _, ex := range step.Extract {
			val, ok := jsonPath(body, ex.Path)
			if !ok {
				code := status
				return check.Unhealthy(check.ReasonStepFailed, &code, time.Since(start), time.Now()), nil
			}
			if len(val) > probe.MaxExtractValue {
				val = val[:probe.MaxExtractValue]
			}
			extractBudget += len(val)
			if extractBudget > probe.MaxExtractTotal {
				return check.Unhealthy(check.ReasonStepFailed, &status, time.Since(start), time.Now()), nil
			}
			// Extracted values only expand into URLs that still pass ValidateProbeURL.
			vars[ex.Name] = val
		}
		_ = i
	}
	return check.Healthy(lastStatus, time.Since(start), time.Now()), nil
}

func expand(s string, vars map[string]string) string {
	out := s
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{{"+k+"}}", v)
	}
	return out
}
