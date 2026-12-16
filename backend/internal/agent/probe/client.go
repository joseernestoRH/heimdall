// Package probe executes locally approved private HTTP checks.
package probe

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/agent/policy"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

const (
	maxConcurrent = 4
	maxBodyBytes  = 256 << 10
)

// Client is safe for concurrent use. Its configuration is local to the agent.
type Client struct {
	policy *policy.Policy
	slots  chan struct{}
	lookup func(context.Context, string, string) ([]netip.Addr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
}

// Load validates the local policy without resolving or connecting to any host.
func Load(path string) (*Client, error) {
	p, err := policy.Load(path)
	if err != nil {
		return nil, err
	}
	resolver := &net.Resolver{PreferGo: true, StrictErrors: true}
	return &Client{
		policy: p,
		slots:  make(chan struct{}, maxConcurrent),
		lookup: resolver.LookupNetIP,
		dial:   (&net.Dialer{}).DialContext,
	}, nil
}

// Check performs at most one GET. Policy and redirect denials are missing
// observations, not evidence of service failure. No raw error leaves the agent.
func (c *Client) Check(ctx context.Context, alias string, timeout time.Duration) check.Result {
	started := time.Now()
	fail := func(reason check.FailureReason, code *int) check.Result {
		return check.Unhealthy(reason, code, time.Since(started), started)
	}
	dst, ok := c.policy.Lookup(alias)
	if !ok || timeout < time.Second || timeout > time.Minute {
		return fail(check.ReasonPolicyDenied, nil)
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-ctx.Done():
		return fail(classify(ctx, ctx.Err(), check.ReasonTimeout), nil)
	}
	if ctx.Err() != nil {
		return fail(classify(ctx, ctx.Err(), check.ReasonTimeout), nil)
	}

	ip, err := netip.ParseAddr(dst.Host)
	answers := []netip.Addr{ip}
	if err != nil {
		answers, err = c.lookup(ctx, "ip", dst.Host)
		if err != nil {
			return fail(classify(ctx, err, check.ReasonDNS), nil)
		}
	}
	address, ok := dst.Pin(answers)
	if !ok {
		return fail(check.ReasonPolicyDenied, nil)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, dst.URL, nil)
	if err != nil {
		return fail(check.ReasonPolicyDenied, nil)
	}
	req.Header.Set("User-Agent", "HeimdallAgent/1.0")

	// One fresh transport per check. RoundTrip never interprets Location,
	// even for malformed redirects. No proxy, reuse, HTTP/2 or automatic gzip.
	transport := &http.Transport{
		DisableKeepAlives:      true,
		DisableCompression:     true,
		MaxResponseHeaderBytes: 64 << 10,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, ServerName: dst.Host},
		DialContext: func(dialCtx context.Context, _ string, _ string) (net.Conn, error) {
			// Transport may detach its dial context from request cancellation.
			// Use the check's deadline and only the numeric address we pinned.
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := dialCtx.Err(); err != nil {
				return nil, err
			}
			return c.dial(ctx, "tcp", address)
		},
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return fail(classify(ctx, err, check.ReasonConnect), nil)
	}
	defer resp.Body.Close()
	code := resp.StatusCode
	if code >= 300 && code < 400 {
		return fail(check.ReasonRedirectDenied, nil)
	}
	if code < 200 || code > 599 {
		return fail(check.ReasonConnect, nil)
	}
	if resp.ContentLength > maxBodyBytes {
		return fail(check.ReasonResponseTooLarge, &code)
	}
	n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return fail(classify(ctx, err, check.ReasonConnect), &code)
	}
	// With unknown framing we cannot prove EOF at the cap without reading
	// an extra byte. Fail closed rather than exceed the read budget.
	if resp.ContentLength < 0 && n == maxBodyBytes {
		return fail(check.ReasonResponseTooLarge, &code)
	}
	switch {
	case code >= 500:
		return fail(check.ReasonHTTP5xx, &code)
	case code >= 400:
		return fail(check.ReasonHTTP4xx, &code)
	default:
		return check.Healthy(code, time.Since(started), started)
	}
}

func classify(ctx context.Context, err error, fallback check.FailureReason) check.FailureReason {
	var verify *tls.CertificateVerificationError
	var record tls.RecordHeaderError
	var alert tls.AlertError
	switch {
	case errors.Is(ctx.Err(), context.Canceled), errors.Is(err, context.Canceled):
		return check.ReasonCanceled
	case errors.Is(ctx.Err(), context.DeadlineExceeded), errors.Is(err, context.DeadlineExceeded):
		return check.ReasonTimeout
	case errors.As(err, &verify), errors.As(err, &record), errors.As(err, &alert):
		return check.ReasonTLS
	default:
		return fallback
	}
}
