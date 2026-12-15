package httpprobe

import "github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"

// NewForTest constructs a probe client that may use an exact IP:port fixture
// allowlist. Available only to tests in this package (export_test.go).
func NewForTest(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
	return newClient(opts, allow)
}
