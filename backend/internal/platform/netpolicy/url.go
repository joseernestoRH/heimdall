// Package netpolicy implements registration-time URL safety checks (T002/T004).
// Connection-time DNS, dial, and redirect enforcement belong to T005.
package netpolicy

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"unicode"
)

// ErrDenied is returned when a URL fails registration-time policy.
type ErrDenied struct {
	Field  string
	Reason string
}

func (e *ErrDenied) Error() string {
	return fmt.Sprintf("url policy denied: %s: %s", e.Field, e.Reason)
}

var (
	allowedPorts = map[string]struct{}{
		"80":  {},
		"443": {},
	}

	deniedHostnames = map[string]struct{}{
		"localhost":                {},
		"localhost.localdomain":    {},
		"metadata.google.internal": {},
	}
)

// ValidateMonitorURL applies T002 registration-time rules to a monitor URL.
// It does not perform DNS lookups or open network connections.
func ValidateMonitorURL(raw string) error {
	return validateURL(raw, nil, false)
}

// ValidateProbeURL applies connection-time URL shape rules. When allow is
// non-nil and the host is an allowlisted literal IP, port restrictions are
// relaxed so local test fixtures (e.g. httptest on an ephemeral port) can run.
// Production probes pass a nil allowlist.
func ValidateProbeURL(raw string, allow *Allowlist) error {
	return validateURL(raw, allow, true)
}

func validateURL(raw string, allow *Allowlist, probe bool) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return &ErrDenied{Field: "url", Reason: "must not be empty"}
	}

	parsed, err := url.Parse(trimmed)
	if err != nil {
		return &ErrDenied{Field: "url", Reason: "must be a valid absolute URL"}
	}
	if parsed.Scheme == "" || parsed.Host == "" || !parsed.IsAbs() {
		return &ErrDenied{Field: "url", Reason: "must be an absolute HTTP(S) URL"}
	}

	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return &ErrDenied{Field: "url", Reason: "scheme must be http or https"}
	}
	if parsed.User != nil {
		return &ErrDenied{Field: "url", Reason: "must not contain userinfo"}
	}

	host, err := normalizeHost(parsed.Hostname())
	if err != nil {
		return err
	}
	if _, denied := deniedHostnames[host]; denied {
		// Allow literal handling below only for IP forms; hostnames stay denied.
		if net.ParseIP(host) == nil {
			return &ErrDenied{Field: "url", Reason: "host is not allowed"}
		}
	}

	fixtureIP := false
	if ip := net.ParseIP(host); ip != nil {
		if allow != nil && allow.Contains(ip) {
			fixtureIP = true
		} else if blockedIP(ip) {
			return &ErrDenied{Field: "url", Reason: "literal address is not allowed"}
		}
	} else if looksLikeIPLiteral(host) {
		return &ErrDenied{Field: "url", Reason: "host is not a valid address or hostname"}
	}

	if fixtureIP && probe {
		return nil
	}

	port := parsed.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	if _, ok := allowedPorts[port]; !ok {
		return &ErrDenied{Field: "url", Reason: "port is not allowlisted"}
	}

	return nil
}

func normalizeHost(raw string) (string, error) {
	host := strings.TrimSpace(raw)
	if host == "" {
		return "", &ErrDenied{Field: "url", Reason: "host must not be empty"}
	}
	// Reject IPv6 zone identifiers (e.g. fe80::1%eth0 / %25eth0).
	if strings.Contains(host, "%") {
		return "", &ErrDenied{Field: "url", Reason: "host must not include a zone identifier"}
	}
	for _, r := range host {
		if unicode.IsSpace(r) || r == '/' || r == '?' || r == '#' {
			return "", &ErrDenied{Field: "url", Reason: "host is malformed"}
		}
	}

	host = strings.ToLower(host)
	host = strings.TrimRight(host, ".")
	if host == "" {
		return "", &ErrDenied{Field: "url", Reason: "host must not be empty"}
	}

	if strings.Contains(host, "..") {
		return "", &ErrDenied{Field: "url", Reason: "host is malformed"}
	}
	if strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return "", &ErrDenied{Field: "url", Reason: "host is malformed"}
	}

	return host, nil
}

func looksLikeIPLiteral(host string) bool {
	if strings.Count(host, ":") >= 2 {
		return true
	}
	if strings.IndexByte(host, '.') >= 0 {
		onlyDigitsDots := true
		for _, r := range host {
			if r != '.' && (r < '0' || r > '9') {
				onlyDigitsDots = false
				break
			}
		}
		return onlyDigitsDots
	}
	return false
}

func blockedIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsPrivate() {
		return true
	}

	if v4 := ip.To4(); v4 != nil {
		// CGNAT 100.64.0.0/10
		if v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127 {
			return true
		}
		// 0.0.0.0/8
		if v4[0] == 0 {
			return true
		}
		// Documentation 192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24
		if (v4[0] == 192 && v4[1] == 0 && v4[2] == 2) ||
			(v4[0] == 198 && v4[1] == 51 && v4[2] == 100) ||
			(v4[0] == 203 && v4[1] == 0 && v4[2] == 113) {
			return true
		}
		return false
	}

	// IPv6 documentation 2001:db8::/32
	if len(ip) == net.IPv6len && ip[0] == 0x20 && ip[1] == 0x01 && ip[2] == 0x0d && ip[3] == 0xb8 {
		return true
	}
	// IPv6 “IPv4-mapped” and other unspecified edge cases already covered by IsUnspecified/IsPrivate.
	return false
}
