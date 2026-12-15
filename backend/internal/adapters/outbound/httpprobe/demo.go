//go:build demolab

package httpprobe

import "github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"

// NewDemo constructs a probe client with an exact IP:port fixture allowlist.
// Compiled only into demolab-tagged binaries (Compose demo profile). Production
// images build without this tag and cannot activate fixture exceptions.
func NewDemo(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
	if allow == nil {
		return nil, errDemoAllowlistRequired
	}
	return newClient(opts, allow)
}
