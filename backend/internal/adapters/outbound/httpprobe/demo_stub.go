//go:build !demolab

package httpprobe

import (
	"fmt"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

// NewDemo is unavailable in production builds. Calling it always fails closed.
func NewDemo(opts Options, allow *netpolicy.Allowlist) (*Client, error) {
	_ = opts
	_ = allow
	return nil, fmt.Errorf("httpprobe: demo fixture allowlist requires a demolab-tagged build")
}
