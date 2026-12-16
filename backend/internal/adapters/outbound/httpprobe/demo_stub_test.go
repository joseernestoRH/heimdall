//go:build !demolab

package httpprobe_test

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/httpprobe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func TestNewDemo_ProductionBuildFailsClosed(t *testing.T) {
	allow, err := netpolicy.NewAllowlist("172.28.0.10:80")
	if err != nil {
		t.Fatal(err)
	}
	_, err = httpprobe.NewDemo(httpprobe.Options{}, allow)
	if err == nil {
		t.Fatal("expected NewDemo to fail in non-demolab builds")
	}
}
