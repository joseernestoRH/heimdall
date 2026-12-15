package netpolicy_test

import (
	"net"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func TestDemoAllowlist_ExactOnlyRejectsUnrelatedPrivate(t *testing.T) {
	allow, err := netpolicy.NewAllowlist("172.28.0.10:80", "172.28.0.20:80")
	if err != nil {
		t.Fatal(err)
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("172.28.0.10"), 80, allow); err != nil {
		t.Fatalf("approved fixture: %v", err)
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("172.28.0.10"), 443, allow); err == nil {
		t.Fatal("wrong port must deny")
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("10.0.0.5"), 80, allow); err == nil {
		t.Fatal("unrelated private IP must deny")
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("127.0.0.1"), 80, allow); err == nil {
		t.Fatal("loopback must deny without exact entry")
	}
	// Production path: nil allowlist
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("172.28.0.10"), 80, nil); err == nil {
		t.Fatal("production nil allowlist must deny private fixture IP")
	}
}
