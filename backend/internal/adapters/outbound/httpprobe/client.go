package httpprobe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
	platformotel "github.com/joseernestoRH/heimdall/backend/internal/platform/otel"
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
// Fixture allowlists are not part of production Options; use NewForTest from tests.
type Options struct {
	MaxConcurrent int
	MaxRedirects  int
	MaxBodyBytes  int64
	TLSInsecure   bool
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
}

var _ ports.ProbeClient = (*Client)(nil)

type stdResolver struct{}

func (stdResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// New constructs a production probe client with full SSRF protections (no fixture allowlist).
func New(opts Options) (*Client, error) {
	return newClient(opts, nil)
}

func newClient(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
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
		allowlist:    allow,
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
			// Allow exactly maxRedirects hops; reject the next (via holds prior requests).
			if len(via) > c.maxRedirects {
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
	errDNS            = errors.New("dns")
	errConnect        = errors.New("connect")
)

// Check performs one bounded probe.
func (c *Client) Check(ctx context.Context, req ports.ProbeRequest) (result check.Result, err error) {
	started := c.now()
	defer func() {
		outcome := "unhealthy"
		if result.Outcome == check.OutcomeHealthy {
			outcome = "healthy"
		}
		platformotel.ObserveProbeDuration(ctx, result.Duration, outcome)
	}()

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
	if readErr != nil {
		return check.Unhealthy(classifyBodyRead(readErr, ctx), statusPtr(resp.StatusCode), c.now().Sub(started), started), nil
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
	host, portStr, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid port", errConnect)
	}

	var addrs []net.IPAddr
	if ip := net.ParseIP(host); ip != nil {
		addrs = []net.IPAddr{{IP: ip}}
	} else {
		addrs, err = c.resolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errDNS, err)
		}
	}
	if err := netpolicy.ValidateResolvedAddrs(addrs, port, c.allowlist); err != nil {
		return nil, fmt.Errorf("%w: %w", errPolicyDenied, err)
	}

	var first error
	for _, addr := range addrs {
		target := net.JoinHostPort(addr.IP.String(), portStr)
		conn, dialErr := c.dialContext(ctx, network, target)
		if dialErr != nil {
			if first == nil {
				first = dialErr
			}
			continue
		}
		return conn, nil
	}
	if first == nil {
		first = errPolicyDenied
	}
	return nil, fmt.Errorf("%w: %w", errConnect, first)
}

func classifyBodyRead(err error, ctx context.Context) check.FailureReason {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return check.ReasonTimeout
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return check.ReasonCanceled
	}
	return check.ReasonConnect
}

func classifyTransport(err error, ctx context.Context) check.FailureReason {
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		err = urlErr.Err
	}

	// Prefer deadline/cancellation over generic DNS/connect classification.
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return check.ReasonTimeout
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return check.ReasonCanceled
	}

	if errors.Is(err, errRedirectCap) || errors.Is(err, errRedirectDenied) {
		return check.ReasonRedirectDenied
	}
	if errors.Is(err, errPolicyDenied) {
		return check.ReasonPolicyDenied
	}
	var denied *netpolicy.ErrDenied
	if errors.As(err, &denied) {
		return check.ReasonPolicyDenied
	}
	if errors.Is(err, errDNS) {
		return check.ReasonDNS
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return check.ReasonDNS
	}
	if isTLSError(err) {
		return check.ReasonTLS
	}
	if errors.Is(err, errConnect) {
		return check.ReasonConnect
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		return check.ReasonConnect
	}
	return check.ReasonConnect
}

func isTLSError(err error) bool {
	var (
		certInvalid x509.CertificateInvalidError
		unknownAuth x509.UnknownAuthorityError
		hostnameErr x509.HostnameError
		sysRoots    x509.SystemRootsError
		recordHdr   tls.RecordHeaderError
	)
	return errors.As(err, &certInvalid) ||
		errors.As(err, &unknownAuth) ||
		errors.As(err, &hostnameErr) ||
		errors.As(err, &sysRoots) ||
		errors.As(err, &recordHdr)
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
