package netpolicy_test

import (
	"net"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func TestBlockedEmbeddedIPv6(t *testing.T) {
	cases := []struct {
		name string
		ip   string
		deny bool
	}{
		{name: "nat64-loopback", ip: "64:ff9b::7f00:1", deny: true},           // 127.0.0.1
		{name: "nat64-metadata", ip: "64:ff9b::a9fe:a9fe", deny: true},        // 169.254.169.254
		{name: "nat64-private", ip: "64:ff9b::a00:1", deny: true},             // 10.0.0.1
		{name: "6to4-private", ip: "2002:0a00:0001::1", deny: true},           // 10.0.0.1
		{name: "ipv4-mapped-loopback", ip: "::ffff:127.0.0.1", deny: true},
		{name: "public-v6", ip: "2001:4860:4860::8888", deny: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ip := net.ParseIP(tc.ip)
			if ip == nil {
				t.Fatalf("parse %q", tc.ip)
			}
			err := netpolicy.ValidateResolvedIP(ip, nil)
			if tc.deny && err == nil {
				t.Fatalf("expected deny for %s", tc.ip)
			}
			if !tc.deny && err != nil {
				t.Fatalf("expected allow for %s: %v", tc.ip, err)
			}
		})
	}
}
