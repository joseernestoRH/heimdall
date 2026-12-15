package netpolicy_test

import (
	"net"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func TestValidateResolvedIP_BlockAndAllowlist(t *testing.T) {
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("127.0.0.1"), nil); err == nil {
		t.Fatal("expected loopback deny")
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("8.8.8.8"), nil); err != nil {
		t.Fatalf("public IP: %v", err)
	}

	allow, err := netpolicy.NewAllowlist("127.0.0.1/32")
	if err != nil {
		t.Fatalf("NewAllowlist: %v", err)
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("127.0.0.1"), allow); err != nil {
		t.Fatalf("allowlisted loopback: %v", err)
	}

	addrs := []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}, {IP: net.ParseIP("10.0.0.1")}}
	if err := netpolicy.ValidateResolvedAddrs(addrs, nil); err == nil {
		t.Fatal("expected deny when any address is private")
	}
}
