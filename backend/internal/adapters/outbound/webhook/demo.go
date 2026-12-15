//go:build demolab

package webhook

import (
	"fmt"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// NewDemo constructs a webhook client with an exact IP:port fixture allowlist.
// Compiled only into demolab-tagged binaries.
func NewDemo(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
	if allow == nil {
		return nil, fmt.Errorf("webhook: demo allowlist is required")
	}
	return newClient(opts, fixtures{allow: allow})
}
