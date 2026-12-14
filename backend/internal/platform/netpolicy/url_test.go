package netpolicy_test

import (
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func TestValidateMonitorURL_RegistrationMatrix(t *testing.T) {
	cases := []struct {
		id    string
		url   string
		allow bool
	}{
		{"R-01", "https://example.com/health", true},
		{"R-02", "ftp://example.com/", false},
		{"R-03", "https://user:pass@example.com/", false},
		{"R-04", "http://127.0.0.1/", false},
		{"R-05", "http://169.254.169.254/", false},
		{"R-06", "http://10.1.2.3/", false},
		{"R-07", "http://localhost/x", false},
		{"R-08", "https://example.com:22/", false},
		{"R-09", "https://example.com:443/", true},
		{"R-10", "/health", false},
		{"extra-cgnat", "http://100.64.0.1/", false},
		{"extra-ula", "http://[fd00::1]/", false},
		{"extra-metadata-name", "http://metadata.google.internal/", false},
		{"trailing-dot-public", "https://example.com./health", true},
		{"trailing-dot-localhost", "http://localhost./", false},
		{"ipv6-zone", "http://[fe80::1%25eth0]/", false},
		{"malformed-dots", "https://exa..mple.com/", false},
		{"doc-v4", "http://192.0.2.1/", false},
		{"doc-v6", "http://[2001:db8::1]/", false},
		{"unspecified-v6", "http://[::]/", false},
		{"bad-ipv4-literal", "http://127.0.0.256/", false},
	}

	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			err := netpolicy.ValidateMonitorURL(tc.url)
			if tc.allow && err != nil {
				t.Fatalf("ValidateMonitorURL(%q) = %v, want allow", tc.url, err)
			}
			if !tc.allow && err == nil {
				t.Fatalf("ValidateMonitorURL(%q) = nil, want deny", tc.url)
			}
		})
	}
}
