//go:build !demolab

package webhook

import (
	"fmt"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// NewDemo is unavailable in production builds.
func NewDemo(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
	_ = opts
	_ = allow
	return nil, fmt.Errorf("webhook: demo fixture allowlist requires a demolab-tagged build")
}
