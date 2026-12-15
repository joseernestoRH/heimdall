// Package netpolicy implements registration-time URL safety checks (T002/T004).
// Connection-time DNS, dial, and redirect enforcement belong to T005.
package netpolicy

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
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
// non-nil and the host:port is an exact allowlisted fixture, port allowlist
// restrictions are relaxed for that destination only (httptest).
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

	port := parsed.Port()
	if port == "" {
		switch scheme {
		case "http":
			port = "80"
		case "https":
			port = "443"
		}
	}
	portNum, portErr := strconv.Atoi(port)
	if portErr != nil {
		return &ErrDenied{Field: "url", Reason: "port is not allowlisted"}
	}

	fixtureExact := false
	if ip := net.ParseIP(host); ip != nil {
		if allow != nil && allow.Contains(ip, portNum) {
			fixtureExact = true
		} else if blockedIP(ip) {
			return &ErrDenied{Field: "url", Reason: "literal address is not allowed"}
		}
	} else if looksLikeIPLiteral(host) {
		return &ErrDenied{Field: "url", Reason: "host is not a valid address or hostname"}
	}

	if fixtureExact && probe {
		return nil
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
