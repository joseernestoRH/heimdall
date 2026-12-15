package netpolicy_test

import (
	"net"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func TestValidateResolvedIP_BlockAndExactAllowlist(t *testing.T) {
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("127.0.0.1"), 8080, nil); err == nil {
		t.Fatal("expected loopback deny")
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("8.8.8.8"), 443, nil); err != nil {
		t.Fatalf("public IP: %v", err)
	}

	allow, err := netpolicy.NewAllowlist("127.0.0.1:8080")
	if err != nil {
		t.Fatalf("NewAllowlist: %v", err)
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("127.0.0.1"), 8080, allow); err != nil {
		t.Fatalf("exact allowlisted loopback:port: %v", err)
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("127.0.0.1"), 8081, allow); err == nil {
		t.Fatal("expected deny for wrong port")
	}
	if err := netpolicy.ValidateResolvedIP(net.ParseIP("127.0.0.2"), 8080, allow); err == nil {
		t.Fatal("expected deny for wrong IP")
	}

	if _, err := netpolicy.NewAllowlist("127.0.0.1/8"); err == nil {
		t.Fatal("expected CIDR entries to be rejected")
	}

	addrs := []net.IPAddr{{IP: net.ParseIP("8.8.8.8")}, {IP: net.ParseIP("10.0.0.1")}}
	if err := netpolicy.ValidateResolvedAddrs(addrs, 443, nil); err == nil {
		t.Fatal("expected deny when any address is private")
	}
}
