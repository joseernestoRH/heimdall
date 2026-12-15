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
	defaultTimeout      = 10 * time.Second
	defaultMaxRedirects = 3
	defaultMaxBodyBytes = 64 * 1024
	userAgent           = "HeimdallWebhook/1.0"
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
	ClassRequestInvalid = "request_invalid"
	ClassTransport      = "transport"
)

// Resolver looks up host addresses.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type stdResolver struct{}

func (stdResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// DialFunc dials an already policy-validated IP:port.
type DialFunc func(ctx context.Context, network, address string) (net.Conn, error)

// Options configures the webhook client.
type Options struct {
	Timeout      time.Duration
	MaxRedirects int
	MaxBodyBytes int64
	Resolver     Resolver
	DialContext  DialFunc     // optional; dials after resolution and policy checks (tests)
	HTTPClient   *http.Client // optional; when set, dial/policy hooks are skipped (tests only)
}

// Client is the NotificationPort adapter.
type Client struct {
	timeout      time.Duration
	maxRedirects int
	maxBodyBytes int64
	resolver     Resolver
	httpClient   *http.Client
	allowlist    *netpolicy.Allowlist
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

// New constructs a production webhook client with full SSRF protections.
func New(opts Options) (*Client, error) {
	return newClient(opts, nil)
}

// NewForTest allows a fixture allowlist (tests only).
func NewForTest(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
	return newClient(opts, allow)
}

func newClient(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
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
	c := &Client{
		timeout:      timeout,
		maxRedirects: maxRedirects,
		maxBodyBytes: maxBody,
		resolver:     resolver,
		allowlist:    allow,
		httpClient:   opts.HTTPClient,
	}
	if c.httpClient == nil {
		c.httpClient = &http.Client{
			Timeout: timeout,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= maxRedirects {
					return &redirectError{}
				}
				if err := netpolicy.ValidateProbeURL(req.URL.String(), allow); err != nil {
					return &redirectError{err: err}
				}
				return nil
			},
			Transport: &http.Transport{
				Proxy: nil,
				DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					host, port, err := net.SplitHostPort(address)
					if err != nil {
						return nil, err
					}
					addrs, err := resolver.LookupIPAddr(ctx, host)
					if err != nil {
						return nil, &resolveError{err: err}
					}
					p, _ := net.LookupPort("tcp", port)
					if err := netpolicy.ValidateResolvedAddrs(addrs, p, allow); err != nil {
						return nil, err
					}
					return dial(ctx, network, net.JoinHostPort(addrs[0].IP.String(), port))
				},
			},
		}
	}
	return c, nil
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
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxBodyBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &ports.NotificationError{Class: ClassHTTPStatus, StatusCode: resp.StatusCode}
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
	case errors.As(err, &certErr), errors.As(err, &recErr),
		errors.As(err, &unknown), errors.As(err, &hostErr), errors.As(err, &invalid):
		return ClassTLS
	case errors.As(err, &opErr) && opErr.Op == "dial":
		return ClassConnect
	default:
		return ClassTransport
	}
}
