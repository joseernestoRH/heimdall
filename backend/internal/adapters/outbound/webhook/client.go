// Package webhook delivers alert events over HTTP(S) with T002 SSRF controls.
package webhook

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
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

// Resolver looks up host addresses.
type Resolver interface {
	LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
}

type stdResolver struct{}

func (stdResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return net.DefaultResolver.LookupIPAddr(ctx, host)
}

// Options configures the webhook client.
type Options struct {
	Timeout      time.Duration
	MaxRedirects int
	MaxBodyBytes int64
	Resolver     Resolver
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
					return fmt.Errorf("too many redirects")
				}
				if err := netpolicy.ValidateProbeURL(req.URL.String(), allow); err != nil {
					return err
				}
				return nil
			},
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
					host, port, err := net.SplitHostPort(address)
					if err != nil {
						return nil, err
					}
					addrs, err := resolver.LookupIPAddr(ctx, host)
					if err != nil {
						return nil, err
					}
					p, _ := net.LookupPort("tcp", port)
					if err := netpolicy.ValidateResolvedAddrs(addrs, p, allow); err != nil {
						return nil, err
					}
					var d net.Dialer
					return d.DialContext(ctx, network, net.JoinHostPort(addrs[0].IP.String(), port))
				},
			},
		}
	}
	return c, nil
}

// Deliver POSTs the event body. Non-2xx and policy failures return an error.
func (c *Client) Deliver(ctx context.Context, req ports.NotificationRequest) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := netpolicy.ValidateProbeURL(req.URL, c.allowlist); err != nil {
		return fmt.Errorf("webhook url denied: %w", err)
	}
	if _, err := url.Parse(req.URL); err != nil {
		return err
	}
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = c.timeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, req.URL, bytes.NewReader(req.Body))
	if err != nil {
		return err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("User-Agent", userAgent)
	httpReq.Header.Set("Idempotency-Key", req.EventID)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, c.maxBodyBytes))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("webhook status %d", resp.StatusCode)
	}
	return nil
}
