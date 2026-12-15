package webhook

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"net"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// Fixtures are test-only overrides. They exist only in test builds, so a
// production binary cannot construct a client with an allowlist, custom
// resolver, dialer or trust store.
type Fixtures struct {
	Allow    *netpolicy.Allowlist
	Resolver interface {
		LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
	}
	Dial    func(ctx context.Context, network, address string) (net.Conn, error)
	RootCAs *x509.CertPool
}

// NewForTest constructs a client with fixture overrides.
func NewForTest(opts Options, fx Fixtures) (*Client, error) {
	return newClient(opts, fixtures{allow: fx.Allow, resolver: fx.Resolver, dial: fx.Dial, rootCAs: fx.RootCAs})
}

// TLSConfigForTest exposes the transport TLS settings for assertions.
func TLSConfigForTest(c *Client) *tls.Config { return c.transport.TLSClientConfig }

// ProxyConfiguredForTest reports whether the transport would use a proxy.
func ProxyConfiguredForTest(c *Client) bool { return c.transport.Proxy != nil }
