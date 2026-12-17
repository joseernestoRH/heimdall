package synthprobe

import (
	"context"
	"net"
	"strings"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
)

// DNSRunner performs typed A/AAAA lookups (not application health).
type DNSRunner struct {
	Resolver interface {
		LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
	}
}

// Run resolves the name and optionally matches Expect.
func (d *DNSRunner) Run(ctx context.Context, spec probe.Spec) (check.Result, error) {
	if spec.DNS == nil {
		return check.Result{}, probe.ErrInvalidSpec
	}
	start := time.Now()
	timeout := spec.DNS.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	r := d.Resolver
	if r == nil {
		r = net.DefaultResolver
	}
	addrs, err := r.LookupIPAddr(cctx, spec.DNS.Name)
	dur := time.Since(start)
	if err != nil {
		reason := check.ReasonDNS
		if dnsErr, ok := err.(*net.DNSError); ok && dnsErr.IsNotFound {
			reason = check.ReasonNXDOMAIN
		} else if cctx.Err() != nil {
			reason = check.ReasonTimeout
		}
		return check.Unhealthy(reason, nil, dur, time.Now()), nil
	}
	q := strings.ToUpper(spec.DNS.QType)
	if q == "" {
		q = "A"
	}
	var matched []net.IP
	for _, a := range addrs {
		ip := a.IP
		if ip == nil {
			continue
		}
		if q == "A" && ip.To4() == nil {
			continue
		}
		if q == "AAAA" && ip.To4() != nil {
			continue
		}
		matched = append(matched, ip)
	}
	if len(matched) == 0 {
		return check.Unhealthy(check.ReasonNXDOMAIN, nil, dur, time.Now()), nil
	}
	if expect := strings.TrimSpace(spec.DNS.Expect); expect != "" {
		want := net.ParseIP(expect)
		if want == nil {
			return check.Unhealthy(check.ReasonAssertFailed, nil, dur, time.Now()), nil
		}
		found := false
		for _, ip := range matched {
			if ip.Equal(want) {
				found = true
				break
			}
		}
		if !found {
			return check.Unhealthy(check.ReasonAssertFailed, nil, dur, time.Now()), nil
		}
	}
	return check.Healthy(0, dur, time.Now()), nil
}
