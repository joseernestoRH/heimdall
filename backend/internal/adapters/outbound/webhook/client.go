// Package webhook delivers alert events over HTTP(S) with T002 SSRF controls.
package webhook

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

const (
	defaultTimeout        = 10 * time.Second
	defaultMaxBodyBytes   = 64 * 1024
	maxRedirectsCap       = 5
	tlsHandshakeTimeout   = 10 * time.Second
	maxResponseHeaderSize = 64 * 1024
	userAgent             = "HeimdallWebhook/1.0"
)

// Sanitized failure classes. Deliver never returns raw transport errors because
// they embed the destination URL (and any token in its path or query).
const (
	ClassPolicyDenied   = "policy_denied"
	ClassRedirectDenied = "redirect_denied"
	ClassTimeout        = "timeout"
	ClassDNS            = "dns"
	ClassTLS            = "tls"
	ClassConnect        = "connect"
	ClassHTTPStatus     = "http_status"
	ClassResponseRead   = "response_read"
	ClassRequestInvalid = "request_invalid"
	ClassTransport      = "transport"
)

// Options configures the production webhook client. There are no transport,
// resolver, TLS or allowlist overrides here: fixtures live in export_test.go.
type Options struct {
	Timeout      time.Duration
	MaxBodyBytes int64
	// MaxRedirects is 0 (redirects rejected) unless explicitly enabled; each
	// hop is re-validated against the SSRF policy. Capped at 5.
	MaxRedirects int
}

type resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type dialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// fixtures are test-only overrides, settable only from export_test.go.
type fixtures struct {
	allow    *netpolicy.Allowlist
	resolver resolver
	dial     dialFunc
	rootCAs  *x509.CertPool
}

// Client is the NotificationPort adapter.
type Client struct {
	timeout      time.Duration
	maxBodyBytes int64
	allowlist    *netpolicy.Allowlist
	resolver     resolver
	dial         dialFunc
	transport    *http.Transport
	httpClient   *http.Client
}

var _ ports.NotificationPort = (*Client)(nil)

// Internal markers so classification does not depend on error strings.
type (
	resolveError  struct{ err error }
	redirectError struct{ err error }
)

func (e *resolveError) Error() string  { return "resolve failed" }
func (e *resolveError) Unwrap() error  { return e.err }
func (e *redirectError) Error() string { return "redirect denied" }
func (e *redirectError) Unwrap() error { return e.err }

// New constructs a production webhook client: DNS pinned to policy-validated
// addresses, no proxy, TLS >= 1.2 with certificate verification, redirects
// rejected unless MaxRedirects > 0.
func New(opts Options) (*Client, error) {
	return newClient(opts, fixtures{})
}

func newClient(opts Options, fx fixtures) (*Client, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	maxBody := opts.MaxBodyBytes
	if maxBody <= 0 {
		maxBody = defaultMaxBodyBytes
	}
	maxRedirects := min(max(opts.MaxRedirects, 0), maxRedirectsCap)
	res := fx.resolver
	if res == nil {
		res = net.DefaultResolver
	}
	dial := fx.dial
	if dial == nil {
		var d net.Dialer
		dial = d.DialContext
	}
	c := &Client{
		timeout:      timeout,
		maxBodyBytes: maxBody,
		allowlist:    fx.allow,
		resolver:     res,
		dial:         dial,
	}
	c.transport = &http.Transport{
		Proxy:               nil,
		DialContext:         c.policyDialContext,
		DisableKeepAlives:   true,
		ForceAttemptHTTP2:   false,
		TLSHandshakeTimeout: tlsHandshakeTimeout,
		TLSClientConfig: &tls.Config{
			MinVersion:         tls.VersionTLS12,
			InsecureSkipVerify: false,
			RootCAs:            fx.rootCAs, // nil = system roots
		},
		ResponseHeaderTimeout:  timeout,
		MaxResponseHeaderBytes: maxResponseHeaderSize,
	}
	c.httpClient = &http.Client{
		Timeout:   timeout,
		Transport: c.transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return &redirectError{}
			}
			if err := netpolicy.ValidateProbeURL(req.URL.String(), c.allowlist); err != nil {
				return &redirectError{err: err}
			}
			return nil
		},
	}
	return c, nil
}

// policyDialContext resolves, validates every address, then dials the first
// validated IP so the connection cannot be rebound by a second DNS lookup.
func (c *Client) policyDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	addrs, err := c.resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, &resolveError{err: err}
	}
	if len(addrs) == 0 {
		return nil, &resolveError{}
	}
	p, err := net.LookupPort("tcp", port)
	if err != nil {
		return nil, &netpolicy.ErrDenied{Field: "url", Reason: "invalid port"}
	}
	if err := netpolicy.ValidateResolvedAddrs(addrs, p, c.allowlist); err != nil {
		return nil, err
	}
	return c.dial(ctx, network, net.JoinHostPort(addrs[0].IP.String(), port))
}

// Deliver POSTs the event body. Every failure is returned as a sanitized
// *ports.NotificationError, except cancellation of the caller's context,
// which returns ctx.Err().
func (c *Client) Deliver(ctx context.Context, req ports.NotificationRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := netpolicy.ValidateProbeURL(req.URL, c.allowlist); err != nil {
		return &ports.NotificationError{Class: ClassPolicyDenied}
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = c.timeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(reqCtx, http.MethodPost, req.URL, bytes.NewReader(req.Body))
	if err != nil {
		return &ports.NotificationError{Class: ClassRequestInvalid}
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", userAgent)
	httpReq.Header.Set("Idempotency-Key", req.EventID)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return &ports.NotificationError{Class: classify(err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &ports.NotificationError{Class: ClassHTTPStatus, StatusCode: resp.StatusCode}
	}
	// A 2xx whose body cannot be read is treated as failed (at-least-once:
	// the consumer dedupes the retry on Idempotency-Key).
	if _, err := io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxBodyBytes)); err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return &ports.NotificationError{Class: ClassTimeout}
		}
		return &ports.NotificationError{Class: ClassResponseRead}
	}
	return nil
}

func classify(err error) string {
	var (
		redirect *redirectError
		resolve  *resolveError
		denied   *netpolicy.ErrDenied
		dnsErr   *net.DNSError
		certErr  *tls.CertificateVerificationError
		recErr   tls.RecordHeaderError
		alertErr tls.AlertError
		unknown  x509.UnknownAuthorityError
		hostErr  x509.HostnameError
		invalid  x509.CertificateInvalidError
		opErr    *net.OpError
		netErr   net.Error
	)
	switch {
	case errors.As(err, &redirect):
		return ClassRedirectDenied
	case errors.As(err, &denied):
		return ClassPolicyDenied
	case errors.Is(err, context.DeadlineExceeded),
		errors.As(err, &netErr) && netErr.Timeout():
		return ClassTimeout
	case errors.As(err, &resolve), errors.As(err, &dnsErr):
		return ClassDNS
	case errors.As(err, &certErr), errors.As(err, &recErr), errors.As(err, &alertErr),
		errors.As(err, &unknown), errors.As(err, &hostErr), errors.As(err, &invalid),
		errors.As(err, &opErr) && opErr.Op == "remote error": // TLS alert from the peer
		return ClassTLS
	case errors.As(err, &opErr) && opErr.Op == "dial":
		return ClassConnect
	default:
		return ClassTransport
	}
}
