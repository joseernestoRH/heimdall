package netpolicy

import (
	"fmt"
	"net"
	"strconv"
)

// Allowlist permits exact IP:port destinations for controlled test fixtures only.
// Production callers must pass a nil allowlist.
type Allowlist struct {
	entries []allowEntry
}

type allowEntry struct {
	ip   net.IP
	port int
}

// NewAllowlist parses exact "IP:port" or "[IPv6]:port" entries (no CIDR ranges).
func NewAllowlist(entries ...string) (*Allowlist, error) {
	a := &Allowlist{}
	for _, raw := range entries {
		if raw == "" {
			continue
		}
		host, portStr, err := net.SplitHostPort(raw)
		if err != nil {
			return nil, fmt.Errorf("invalid allowlist entry %q: want IP:port", raw)
		}
		ip := net.ParseIP(host)
		if ip == nil {
			return nil, fmt.Errorf("invalid allowlist entry %q: host is not an IP", raw)
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return nil, fmt.Errorf("invalid allowlist entry %q: bad port", raw)
		}
		a.entries = append(a.entries, allowEntry{ip: ip, port: port})
	}
	return a, nil
}

// Contains reports whether ip:port is an exact allowlisted fixture destination.
func (a *Allowlist) Contains(ip net.IP, port int) bool {
	if a == nil || ip == nil || port < 1 {
		return false
	}
	for _, e := range a.entries {
		if e.port == port && e.ip.Equal(ip) {
			return true
		}
	}
	return false
}

// ValidateResolvedIP applies connection-time blocklist rules for one address.
// Allowlisted exact IP:port pairs are permitted even if otherwise blocked (tests only).
func ValidateResolvedIP(ip net.IP, port int, allow *Allowlist) error {
	if ip == nil {
		return &ErrDenied{Field: "url", Reason: "resolved address is missing"}
	}
	if allow != nil && allow.Contains(ip, port) {
		return nil
	}
	if blockedIP(ip) {
		return &ErrDenied{Field: "url", Reason: "resolved address is not allowed"}
	}
	return nil
}

// ValidateResolvedAddrs denies the attempt when any address is blocked
// (unless the exact IP:port is allowlisted). Spec: any blocked address → deny before connect.
func ValidateResolvedAddrs(addrs []net.IPAddr, port int, allow *Allowlist) error {
	if len(addrs) == 0 {
		return &ErrDenied{Field: "url", Reason: "no resolved addresses"}
	}
	for _, addr := range addrs {
		if err := ValidateResolvedIP(addr.IP, port, allow); err != nil {
			return err
		}
	}
	return nil
}
