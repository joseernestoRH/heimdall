package httpprobe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

const (
	defaultMaxConcurrent = 32
	defaultMaxRedirects  = 3
	defaultMaxBodyBytes  = 256 * 1024
	userAgent            = "HeimdallProbe/1.0"
)

// Resolver looks up host addresses. Tests inject fakes; production uses net.DefaultResolver.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

// DialFunc dials a validated network address.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// Options configures the hardened HTTP probe client.
type Options struct {
	MaxConcurrent int
	MaxRedirects  int
	MaxBodyBytes  int64
	TLSInsecure   bool
	Allowlist     *netpolicy.Allowlist
	Resolver      Resolver
	DialContext   DialFunc
	Now           func() time.Time
}

// Client is the outbound ProbeClient adapter.
type Client struct {
	maxRedirects int
	maxBodyBytes int64
	allowlist    *netpolicy.Allowlist
	resolver     Resolver
	dialContext  DialFunc
	now          func() time.Time
	sem          chan struct{}
	httpClient   *http.Client

	mu          sync.Mutex
	dialedAddrs []string // test observation
}

var _ ports.ProbeClient = (*Client)(nil)

type stdResolver struct{}

func (stdResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// New constructs a production probe client. Allowlist must be nil.
func New(opts Options) (*Client, error) {
	if opts.Allowlist != nil {
		return nil, fmt.Errorf("httpprobe: Allowlist is test-only; use NewForTest")
	}
	return newClient(opts)
}

// NewForTest constructs a probe client that may use a destination allowlist
// for local fixtures. Do not call from production wiring.
func NewForTest(opts Options) (*Client, error) {
	return newClient(opts)
}

func newClient(opts Options) (*Client, error) {
	if opts.TLSInsecure {
		// Caller must enforce hosted-profile rejection before enabling this.
	}
	maxConc := opts.MaxConcurrent
	if maxConc <= 0 {
		maxConc = defaultMaxConcurrent
	}
	maxRedirects := opts.MaxRedirects
	if maxRedirects <= 0 {
		maxRedirects = defaultMaxRedirects
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = defaultMaxBodyBytes
	}
	resolver := opts.Resolver
	if resolver == nil {
		resolver = stdResolver{}
	}
	dial := opts.DialContext
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	c := &Client{
		maxRedirects: maxRedirects,
		maxBodyBytes: maxBody,
		allowlist:    opts.Allowlist,
		resolver:     resolver,
		dialContext:  dial,
		now:          now,
		sem:          make(chan struct{}, maxConc),
	}

	transport := &http.Transport{
		Proxy:               nil,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: opts.TLSInsecure, //nolint:gosec // gated by config/hosted policy
		},
		DialContext: c.policyDialContext,
		// Force HTTP/1.1 for simpler redirect/dial control in tests.
		ForceAttemptHTTP2: false,
	}

	c.httpClient = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= c.maxRedirects {
				return errRedirectCap
			}
			if err := netpolicy.ValidateProbeURL(req.URL.String(), c.allowlist); err != nil {
				return errRedirectDenied
			}
			return nil
		},
	}
	return c, nil
}

var (
	errRedirectCap    = errors.New("redirect cap exceeded")
	errRedirectDenied = errors.New("redirect denied by policy")
	errPolicyDenied   = errors.New("destination denied by policy")
)

// DialedAddresses returns addresses dialed since construction (tests).
func (c *Client) DialedAddresses() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, len(c.dialedAddrs))
	copy(out, c.dialedAddrs)
	return out
}

// Check performs one bounded probe.
func (c *Client) Check(ctx context.Context, req ports.ProbeRequest) (check.Result, error) {
	started := c.now()

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	// Bound the whole attempt, including semaphore wait under contention.
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	select {
	case c.sem <- struct{}{}:
		defer func() { <-c.sem }()
	case <-ctx.Done():
		return check.Unhealthy(classifyCtx(ctx), nil, c.now().Sub(started), started), nil
	}

	if err := netpolicy.ValidateProbeURL(req.URL, c.allowlist); err != nil {
		return check.Unhealthy(check.ReasonInvalidURL, nil, c.now().Sub(started), started), nil
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return check.Unhealthy(check.ReasonInvalidURL, nil, c.now().Sub(started), started), nil
	}
	httpReq.Header.Set("User-Agent", userAgent)
	httpReq.Header.Set("Accept", "*/*")

	resp, err := c.httpClient.Do(httpReq)
	duration := c.now().Sub(started)
	if err != nil {
		return check.Unhealthy(classifyTransport(err, ctx), nil, duration, started), nil
	}
	defer resp.Body.Close()

	limited := io.LimitReader(resp.Body, c.maxBodyBytes+1)
	n, readErr := io.Copy(io.Discard, limited)
	if readErr != nil && !errors.Is(readErr, context.Canceled) && !errors.Is(readErr, context.DeadlineExceeded) {
		if ctx.Err() != nil {
			return check.Unhealthy(classifyCtx(ctx), statusPtr(resp.StatusCode), c.now().Sub(started), started), nil
		}
	}
	if n > c.maxBodyBytes {
		return check.Unhealthy(check.ReasonResponseTooLarge, statusPtr(resp.StatusCode), c.now().Sub(started), started), nil
	}

	duration = c.now().Sub(started)
	code := resp.StatusCode
	switch {
	case code >= 200 && code <= 299:
		return check.Healthy(code, duration, started), nil
	case code >= 400 && code <= 499:
		return check.Unhealthy(check.ReasonHTTP4xx, &code, duration, started), nil
	case code >= 500 && code <= 599:
		return check.Unhealthy(check.ReasonHTTP5xx, &code, duration, started), nil
	default:
		// 1xx/3xx should not surface after redirect handling; treat as unhealthy.
		return check.Unhealthy(check.ReasonConnect, &code, duration, started), nil
	}
}

func (c *Client) policyDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}

	var addrs []net.IPAddr
	if ip := net.ParseIP(host); ip != nil {
		addrs = []net.IPAddr{{IP: ip}}
	} else {
		addrs, err = c.resolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", errDNS, err)
		}
	}
	if err := netpolicy.ValidateResolvedAddrs(addrs, c.allowlist); err != nil {
		return nil, fmt.Errorf("%w: %v", errPolicyDenied, err)
	}

	var first error
	for _, addr := range addrs {
		target := net.JoinHostPort(addr.IP.String(), port)
		conn, dialErr := c.dialContext(ctx, network, target)
		if dialErr != nil {
			if first == nil {
				first = dialErr
			}
			continue
		}
		c.mu.Lock()
		c.dialedAddrs = append(c.dialedAddrs, target)
		c.mu.Unlock()
		return conn, nil
	}
	if first == nil {
		first = errPolicyDenied
	}
	return nil, fmt.Errorf("%w: %v", errConnect, first)
}

var (
	errDNS     = errors.New("dns")
	errConnect = errors.New("connect")
)

func classifyTransport(err error, ctx context.Context) check.FailureReason {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		err = urlErr.Err
	}
	if errors.Is(err, errRedirectCap) || errors.Is(err, errRedirectDenied) {
		return check.ReasonRedirectDenied
	}
	if errors.Is(err, errPolicyDenied) {
		return check.ReasonPolicyDenied
	}
	if errors.Is(err, errDNS) {
		return check.ReasonDNS
	}
	var denied *netpolicy.ErrDenied
	if errors.As(err, &denied) {
		return check.ReasonPolicyDenied
	}
	msg := err.Error()
	if strings.Contains(msg, "dns") || strings.Contains(msg, "no such host") {
		return check.ReasonDNS
	}
	if errors.Is(err, errConnect) || strings.Contains(msg, "connect") {
		// Prefer more specific reasons below.
	}
	var tlsErr *tls.RecordHeaderError
	if errors.As(err, &tlsErr) || strings.Contains(msg, "tls:") || strings.Contains(msg, "certificate") {
		return check.ReasonTLS
	}
	if ctx.Err() != nil {
		return classifyCtx(ctx)
	}
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "Timeout") || strings.Contains(msg, "timeout") {
		return check.ReasonTimeout
	}
	if errors.Is(err, context.Canceled) {
		return check.ReasonCanceled
	}
	if strings.Contains(msg, "redirect") {
		return check.ReasonRedirectDenied
	}
	if strings.Contains(msg, "policy") || strings.Contains(msg, "not allowed") {
		return check.ReasonPolicyDenied
	}
	return check.ReasonConnect
}

func classifyCtx(ctx context.Context) check.FailureReason {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return check.ReasonTimeout
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		return check.ReasonCanceled
	}
	return check.ReasonTimeout
}

func statusPtr(code int) *int {
	c := code
	return &c
}
