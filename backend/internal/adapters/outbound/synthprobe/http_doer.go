package synthprobe

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// PolicyHTTPDoer is an SSRF-aware HTTP fetch used by assert/multi-step runners.
type PolicyHTTPDoer struct {
	Allow     *netpolicy.Allowlist
	Resolver  func(ctx context.Context, host string) ([]net.IPAddr, error)
	Dial      func(ctx context.Context, network, address string) (net.Conn, error)
	Client    *http.Client
	UserAgent string
}

// Do performs method against rawURL with bounded body and redirect policy.
func (d *PolicyHTTPDoer) Do(ctx context.Context, method, rawURL string, header http.Header, maxBody int64) (int, http.Header, []byte, check.FailureReason, error) {
	if maxBody <= 0 {
		maxBody = int64(probeMaxBody)
	}
	if err := netpolicy.ValidateProbeURL(rawURL, d.Allow); err != nil {
		return 0, nil, nil, check.ReasonPolicyDenied, nil
	}
	client := d.client()
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return 0, nil, nil, check.ReasonInvalidURL, nil
	}
	ua := d.UserAgent
	if ua == "" {
		ua = "HeimdallProbe/1.0"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")
	for k, vals := range header {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, nil, classifyDoerErr(err, ctx), nil
	}
	defer resp.Body.Close()
	body, oversized, readErr := LimitBody(resp.Body, maxBody)
	if readErr != nil {
		if errors.Is(readErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return resp.StatusCode, resp.Header.Clone(), nil, check.ReasonTimeout, nil
		}
		return resp.StatusCode, resp.Header.Clone(), nil, check.ReasonConnect, nil
	}
	if oversized {
		return resp.StatusCode, resp.Header.Clone(), nil, check.ReasonResponseTooLarge, nil
	}
	return resp.StatusCode, resp.Header.Clone(), body, "", nil
}

const probeMaxBody = 256 * 1024

func (d *PolicyHTTPDoer) client() *http.Client {
	if d.Client != nil {
		return d.Client
	}
	allow := d.Allow
	resolver := d.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver.LookupIPAddr
	}
	dial := d.Dial
	if dial == nil {
		var nd net.Dialer
		dial = nd.DialContext
	}
	transport := &http.Transport{
		Proxy:               nil,
		DisableKeepAlives:   true,
		TLSHandshakeTimeout: 10 * time.Second,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, portStr, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			port, err := strconv.Atoi(portStr)
			if err != nil {
				return nil, err
			}
			var addrs []net.IPAddr
			if ip := net.ParseIP(host); ip != nil {
				addrs = []net.IPAddr{{IP: ip}}
			} else {
				addrs, err = resolver(ctx, host)
				if err != nil {
					return nil, err
				}
			}
			if err := netpolicy.ValidateResolvedAddrs(addrs, port, allow); err != nil {
				return nil, err
			}
			var first error
			for _, addr := range addrs {
				target := net.JoinHostPort(addr.IP.String(), portStr)
				c, dialErr := dial(ctx, network, target)
				if dialErr != nil {
					first = dialErr
					continue
				}
				return c, nil
			}
			if first == nil {
				first = fmt.Errorf("policy denied")
			}
			return nil, first
		},
		ForceAttemptHTTP2: false,
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > 3 {
				return errors.New("redirect cap")
			}
			if len(via) > 0 && via[0].Header.Get("Authorization") != "" {
				return errors.New("redirect denied: credential-bearing request")
			}
			if err := netpolicy.ValidateProbeURL(req.URL.String(), allow); err != nil {
				return err
			}
			if len(via) > 0 {
				orig := via[0].URL
				if orig != nil && (strings.ToLower(req.URL.Scheme) != strings.ToLower(orig.Scheme) ||
					!strings.EqualFold(req.URL.Host, orig.Host)) {
					return errors.New("redirect denied: origin change")
				}
			}
			return nil
		},
	}
}

func classifyDoerErr(err error, ctx context.Context) check.FailureReason {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return check.ReasonTimeout
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return check.ReasonCanceled
	}
	var denied *netpolicy.ErrDenied
	if errors.As(err, &denied) {
		return check.ReasonPolicyDenied
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return check.ReasonDNS
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Err != nil {
		msg := urlErr.Err.Error()
		if strings.Contains(msg, "redirect") {
			return check.ReasonRedirectDenied
		}
	}
	return check.ReasonConnect
}
