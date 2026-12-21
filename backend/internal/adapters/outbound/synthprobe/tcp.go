package synthprobe

import (
	"context"
	"fmt"
	"net"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// TCPRunner dials TCP after resolving and applying SSRF policy.
type TCPRunner struct {
	Dialer  TCPDialer
	Resolve func(ctx context.Context, host string) ([]net.IPAddr, error)
	Allow   *netpolicy.Allowlist
}

// TCPDialer is the outbound TCP dial used after policy.
type TCPDialer interface {
	DialContext(ctx context.Context, network, address string) (net.Conn, error)
}

// Run connects to host:port within the timeout.
func (t *TCPRunner) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	if spec.TCP == nil {
		return check.Result{}, probe.ErrInvalidSpec
	}
	start := time.Now()
	host, port := spec.TCP.Host, spec.TCP.Port
	timeout := spec.TCP.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	addrs, err := t.resolve(cctx, host)
	if err != nil {
		return check.Unhealthy(check.ReasonDNS, nil, time.Since(start), time.Now()), nil
	}
	if err := netpolicy.ValidateResolvedAddrs(addrs, port, t.Allow); err != nil {
		return check.Unhealthy(check.ReasonPolicyDenied, nil, time.Since(start), time.Now()), nil
	}

	d := t.Dialer
	if d == nil {
		d = &net.Dialer{Timeout: timeout}
	}
	var first error
	for _, addr := range addrs {
		target := net.JoinHostPort(addr.IP.String(), fmt.Sprintf("%d", port))
		conn, dialErr := d.DialContext(cctx, "tcp", target)
		if dialErr != nil {
			first = dialErr
			continue
		}
		_ = conn.Close()
		return check.Healthy(0, time.Since(start), time.Now()), nil
	}
	dur := time.Since(start)
	reason := check.ReasonTCPRefused
	if cctx.Err() != nil {
		reason = check.ReasonTimeout
	} else if ne, ok := first.(net.Error); ok && ne.Timeout() {
		reason = check.ReasonTimeout
	}
	return check.Unhealthy(reason, nil, dur, time.Now()), nil
}

func (t *TCPRunner) resolve(ctx context.Context, host string) ([]net.IPAddr, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IPAddr{{IP: ip}}, nil
	}
	r := t.Resolve
	if r == nil {
		r = net.DefaultResolver.LookupIPAddr
	}
	return r(ctx, host)
}
