package synthprobe

import (
	"context"
	"errors"
	"net/http"
	"net/url"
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
}

type ownerCtxKey struct{}

// WithOwner binds owner identity for secret resolution on this request.
func WithOwner(ctx context.Context, ownerID string) context.Context {
	return context.WithValue(ctx, ownerCtxKey{}, strings.TrimSpace(ownerID))
}

func ownerFrom(ctx context.Context) string {
	v, _ := ctx.Value(ownerCtxKey{}).(string)
	return v
}

// Run executes steps under a shared MaxTotalDeadline.
// Destinations are static. Extracted values stay typed variables and are never
// interpolated into URLs. Secret headers bind to one authorized HTTPS origin.
func (m *MultiStepRunner) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	if len(spec.Steps) == 0 {
		return check.Result{}, probe.ErrInvalidSpec
	}
	if err := spec.Validate(); err != nil {
		return check.Result{}, err
	}
	start := time.Now()
	total := probe.MaxTotalDeadline
	if deadline, ok := ctx.Deadline(); ok {
		if remain := time.Until(deadline); remain > 0 && remain < total {
			total = remain
		}
	}
	cctx, cancel := context.WithTimeout(ctx, total)
	defer cancel()

	ownerID := ownerFrom(cctx)
	var secretOrigin string
	vars := map[string]string{}
	extractBudget := 0
	var lastStatus int
	for _, step := range spec.Steps {
		if err := cctx.Err(); err != nil {
			return check.Unhealthy(check.ReasonTimeout, nil, time.Since(start), time.Now()), nil
		}
		rawURL := strings.TrimSpace(step.URL)
		if strings.Contains(rawURL, "{{") || strings.Contains(rawURL, "}}") {
			return check.Unhealthy(check.ReasonPolicyDenied, nil, time.Since(start), time.Now()), nil
		}
		method := step.Method
		if method == "" {
			method = http.MethodGet
		}
		hdr := http.Header{}
		if sid := strings.TrimSpace(step.SecretHeader); sid != "" {
			origin, err := httpsOrigin(rawURL)
			if err != nil {
				return check.Unhealthy(check.ReasonPolicyDenied, nil, time.Since(start), time.Now()), nil
			}
			if secretOrigin == "" {
				secretOrigin = origin
			} else if origin != secretOrigin {
				return check.Unhealthy(check.ReasonPolicyDenied, nil, time.Since(start), time.Now()), nil
			}
			if m.Secrets == nil || ownerID == "" {
				return check.Unhealthy(check.ReasonAssertFailed, nil, time.Since(start), time.Now()), nil
			}
			val, err := m.Secrets.ResolveHeader(cctx, ownerID, sid)
			if err != nil {
				if errors.Is(err, ports.ErrNotFound) {
					return check.Unhealthy(check.ReasonAssertFailed, nil, time.Since(start), time.Now()), nil
				}
				return check.Result{}, err
			}
			hdr.Set("Authorization", val)
		}
		stepTimeout := boundTimeout(cctx, step.Timeout, 10*time.Second)
		if remain := time.Until(deadlineOf(cctx)); remain > 0 && stepTimeout > remain {
			stepTimeout = remain
		}
		sctx, scancel := context.WithTimeout(cctx, stepTimeout)
		status, respHdr, body, transportReason, err := m.Doer.Do(sctx, method, rawURL, hdr, probe.MaxResponseBody)
		scancel()
		if err != nil {
			return check.Result{}, err
		}
		if transportReason != "" {
			return check.Unhealthy(transportReason, nil, time.Since(start), time.Now()), nil
		}
		lastStatus = status
		if failed := assertStep(step.Assert, status, respHdr, body, vars); failed {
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
			vars[ex.Name] = val
		}
	}
	return check.Healthy(lastStatus, time.Since(start), time.Now()), nil
}

func assertStep(as *probe.AssertSpec, status int, respHdr http.Header, body []byte, vars map[string]string) bool {
	if as == nil {
		return status < 200 || status > 299
	}
	if as.ExpectStatus != 0 && status != as.ExpectStatus {
		return true
	}
	if name := strings.TrimSpace(as.HeaderName); name != "" {
		got := respHdr.Get(name)
		want := resolveVar(as.HeaderValue, vars)
		if want != "" && got != want {
			return true
		}
	}
	path := strings.TrimSpace(as.JSONPath)
	if path == "" {
		return false
	}
	val, ok := jsonPath(body, path)
	if as.JSONMustExist && !ok {
		return true
	}
	want := resolveVar(as.JSONEquals, vars)
	if as.JSONEquals != "" && (!ok || val != want) {
		return true
	}
	return false
}

func resolveVar(want string, vars map[string]string) string {
	if v, ok := vars[want]; ok && want != "" {
		return v
	}
	return want
}

func deadlineOf(ctx context.Context) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return time.Now().Add(probe.MaxTotalDeadline)
}

func httpsOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", probe.ErrInvalidSpec
	}
	return strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host), nil
}
