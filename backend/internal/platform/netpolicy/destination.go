package netpolicy

import (
	"fmt"
	"net"
)

// Allowlist permits specific destinations for controlled test fixtures only.
// Production constructors must leave Allowlist nil/empty.
type Allowlist struct {
	cidrs []*net.IPNet
	ips   []net.IP
}

// NewAllowlist parses CIDR or plain IP strings into an allowlist.
func NewAllowlist(entries ...string) (*Allowlist, error) {
	a := &Allowlist{}
	for _, raw := range entries {
		if raw == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(raw); err == nil {
			a.cidrs = append(a.cidrs, network)
			continue
		}
		ip := net.ParseIP(raw)
		if ip == nil {
			return nil, fmt.Errorf("invalid allowlist entry %q", raw)
		}
		a.ips = append(a.ips, ip)
	}
	return a, nil
}

// Contains reports whether ip is explicitly allowlisted.
func (a *Allowlist) Contains(ip net.IP) bool {
	if a == nil || ip == nil {
		return false
	}
	for _, allowed := range a.ips {
		if allowed.Equal(ip) {
			return true
		}
	}
	for _, network := range a.cidrs {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

// ValidateResolvedIP applies connection-time blocklist rules.
// Allowlisted IPs are permitted even if they would otherwise be blocked (tests only).
func ValidateResolvedIP(ip net.IP, allow *Allowlist) error {
	if ip == nil {
		return &ErrDenied{Field: "url", Reason: "resolved address is missing"}
	}
	if allow != nil && allow.Contains(ip) {
		return nil
	}
	if blockedIP(ip) {
		return &ErrDenied{Field: "url", Reason: "resolved address is not allowed"}
	}
	return nil
}

// ValidateResolvedAddrs denies the attempt when any address is blocked
// (unless allowlisted). Spec: any blocked address → deny before connect.
func ValidateResolvedAddrs(addrs []net.IPAddr, allow *Allowlist) error {
	if len(addrs) == 0 {
		return &ErrDenied{Field: "url", Reason: "no resolved addresses"}
	}
	for _, addr := range addrs {
		if err := ValidateResolvedIP(addr.IP, allow); err != nil {
			return err
		}
	}
	return nil
}
