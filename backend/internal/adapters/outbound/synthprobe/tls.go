package synthprobe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// TLSRunner dials TLS and checks leaf NotAfter against WarnWithin.
type TLSRunner struct {
	DialTLS func(ctx context.Context, network, addr string, cfg *tls.Config) (*tls.Conn, error)
	Resolve func(ctx context.Context, host string) ([]net.IPAddr, error)
	Allow   *netpolicy.Allowlist
	Now     func() time.Time
}

// Run performs a TLS handshake and expiry classification.
func (t *TLSRunner) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	if spec.TLS == nil {
		return check.Result{}, probe.ErrInvalidSpec
	}
	now := time.Now
	if t.Now != nil {
		now = t.Now
	}
	start := now()
	host := spec.TLS.Host
	port := spec.TLS.Port
	if port <= 0 {
		port = 443
	}
	timeout := boundTimeout(ctx, spec.TLS.Timeout, 10*time.Second)
	warn := spec.TLS.WarnWithin
	if warn <= 0 {
		warn = probe.DefaultTLSWarnDays * 24 * time.Hour
	}
	serverName := spec.TLS.ServerName
	if serverName == "" {
		serverName = host
	}

	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	addrs, err := t.resolve(cctx, host)
	if err != nil {
		return check.Unhealthy(check.ReasonDNS, nil, now().Sub(start), now()), nil
	}
	if err := netpolicy.ValidateResolvedAddrs(addrs, port, t.Allow); err != nil {
		return check.Unhealthy(check.ReasonPolicyDenied, nil, now().Sub(start), now()), nil
	}

	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: serverName}
	var conn *tls.Conn
	var dialErr error
	for _, addr := range addrs {
		target := net.JoinHostPort(addr.IP.String(), fmt.Sprintf("%d", port))
		conn, dialErr = t.dial(cctx, "tcp", target, cfg)
		if dialErr == nil {
			break
		}
	}
	dur := now().Sub(start)
	if conn == nil {
		reason := check.ReasonConnect
		if cctx.Err() != nil {
			reason = check.ReasonTimeout
		} else if dialErr != nil {
			reason = tlsHandshakeReason(dialErr, now())
		}
		return check.Unhealthy(reason, nil, dur, now()), nil
	}
	defer conn.Close()

	state := conn.ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return check.Unhealthy(check.ReasonTLS, nil, dur, now()), nil
	}
	leaf := state.PeerCertificates[0]
	if leaf.NotAfter.Before(now()) {
		return check.Unhealthy(check.ReasonTLSExpiry, nil, dur, now()), nil
	}
	if leaf.NotAfter.Before(now().Add(warn)) {
		return check.Unhealthy(check.ReasonTLSExpiry, nil, dur, now()), nil
	}
	return check.Healthy(0, dur, now()), nil
}

// tlsHandshakeReason keeps certificate verification enabled. An expired leaf
// fails the handshake before NotAfter can be inspected, so expiry is taken
// from the verified x509 error rather than by skipping trust checks.
func tlsHandshakeReason(err error, now time.Time) check.FailureReason {
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) && invalid.Reason == x509.Expired && invalid.Cert != nil && invalid.Cert.NotAfter.Before(now) {
		return check.ReasonTLSExpiry
	}
	return check.ReasonTLS
}

func (t *TLSRunner) resolve(ctx context.Context, host string) ([]net.IPAddr, error) {
	if ip := net.ParseIP(host); ip != nil {
		return []net.IPAddr{{IP: ip}}, nil
	}
	r := t.Resolve
	if r == nil {
		r = net.DefaultResolver.LookupIPAddr
	}
	return r(ctx, host)
}

func (t *TLSRunner) dial(ctx context.Context, network, addr string, cfg *tls.Config) (*tls.Conn, error) {
	if t.DialTLS != nil {
		return t.DialTLS(ctx, network, addr, cfg)
	}
	d := &net.Dialer{}
	raw, err := d.DialContext(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	c := tls.Client(raw, cfg)
	if err := c.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	return c, nil
}
