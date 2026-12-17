package synthprobe

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

// HTTPDoer performs one SSRF-aware HTTP request (tests inject fakes).
type HTTPDoer interface {
	Do(ctx context.Context, method, rawURL string, header http.Header, maxBody int64) (status int, hdr http.Header, body []byte, reason check.FailureReason, err error)
}

// AssertRunner checks status/header/JSON path on an HTTP response.
type AssertRunner struct {
	Doer HTTPDoer
}

// Run executes http_assert semantics (transport failures stay transport reasons).
func (a *AssertRunner) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	if spec.Assert == nil {
		return check.Result{}, probe.ErrInvalidSpec
	}
	return a.eval(ctx, spec.Assert, nil)
}

func (a *AssertRunner) eval(ctx context.Context, as *probe.AssertSpec, header http.Header) (check.Result, error) {
	start := time.Now()
	timeout := as.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if a.Doer == nil {
		return check.Result{}, probe.ErrInvalidSpec
	}
	status, hdr, body, transportReason, err := a.Doer.Do(cctx, http.MethodGet, as.URL, header, probe.MaxResponseBody)
	dur := time.Since(start)
	if err != nil {
		return check.Result{}, err
	}
	if transportReason != "" {
		return check.Unhealthy(transportReason, nil, dur, time.Now()), nil
	}
	code := status
	expect := as.ExpectStatus
	if expect == 0 {
		expect = 200
	}
	if status != expect {
		return check.Unhealthy(check.ReasonAssertFailed, &code, dur, time.Now()), nil
	}
	if name := strings.TrimSpace(as.HeaderName); name != "" {
		got := hdr.Get(name)
		if as.HeaderValue != "" && got != as.HeaderValue {
			return check.Unhealthy(check.ReasonAssertFailed, &code, dur, time.Now()), nil
		}
		if as.HeaderValue == "" && got == "" {
			return check.Unhealthy(check.ReasonAssertFailed, &code, dur, time.Now()), nil
		}
	}
	if path := strings.TrimSpace(as.JSONPath); path != "" {
		val, ok := jsonPath(body, path)
		if as.JSONMustExist && !ok {
			return check.Unhealthy(check.ReasonAssertFailed, &code, dur, time.Now()), nil
		}
		if as.JSONEquals != "" && (!ok || val != as.JSONEquals) {
			return check.Unhealthy(check.ReasonAssertFailed, &code, dur, time.Now()), nil
		}
	}
	return check.Healthy(code, dur, time.Now()), nil
}

func jsonPath(body []byte, path string) (string, bool) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return "", false
	}
	cur := root
	for _, part := range strings.Split(path, ".") {
		part = strings.TrimSpace(part)
		if part == "" {
			return "", false
		}
		m, ok := cur.(map[string]any)
		if !ok {
			return "", false
		}
		next, ok := m[part]
		if !ok {
			return "", false
		}
		cur = next
	}
	switch v := cur.(type) {
	case string:
		return v, true
	case float64, bool, nil:
		b, err := json.Marshal(v)
		if err != nil {
			return "", false
		}
		return string(b), true
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return "", false
		}
		return string(b), true
	}
}

// LimitBody reads at most maxBody bytes; excess → response_too_large reason via caller.
func LimitBody(r io.Reader, maxBody int64) ([]byte, bool, error) {
	limited := io.LimitReader(r, maxBody+1)
	b, err := io.ReadAll(limited)
	if err != nil {
		return nil, false, err
	}
	if int64(len(b)) > maxBody {
		return b[:maxBody], true, nil
	}
	return b, false, nil
}
