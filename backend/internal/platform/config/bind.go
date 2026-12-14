package config

import (
	"fmt"
	"net"
	"strings"
)

// ValidateDevOwnerAuthBinding ensures the HTTP listen address is loopback-only
// when the development owner stub is enabled.
func (c Config) ValidateDevOwnerAuthBinding() error {
	if !c.DevOwnerAuth {
		return nil
	}

	host, _, err := splitListenAddr(c.HTTPAddr)
	if err != nil {
		return fmt.Errorf("%s=%q is invalid with %s=true: %w", envHTTPAddr, c.HTTPAddr, envDevOwnerAuth, err)
	}
	if !isLoopbackHost(host) {
		return fmt.Errorf("%s=true requires a loopback %s (e.g. 127.0.0.1:8080 or [::1]:8080); got %q",
			envDevOwnerAuth, envHTTPAddr, c.HTTPAddr)
	}
	return nil
}

func splitListenAddr(addr string) (host, port string, err error) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "", "", fmt.Errorf("address must not be empty")
	}
	// net.SplitHostPort requires host:port; bare ":8080" is valid listen syntax.
	host, port, err = net.SplitHostPort(addr)
	if err != nil {
		return "", "", err
	}
	return host, port, nil
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" {
		// ":8080" binds all interfaces.
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
