package policy

import (
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writePolicy(t *testing.T, entries any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "policy.json")
	data, err := json.Marshal(entries)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadAcceptsExactPrivateDestinations(t *testing.T) {
	path := writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10"},
	}, {
		"alias": "https-svc",
		"url":   "https://billing.internal/ready",
		"ips":   []string{"10.0.0.9", "fd12:3456:789a::1"},
	}, {
		"alias": "literal",
		"url":   "http://[fd12:3456:789a::2]:8080/",
		"ips":   []string{"fd12:3456:789a::2"},
	}})
	p, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	dst, ok := p.Lookup("health-a")
	if !ok || dst.URL != "http://fixture:8080/health" || dst.Host != "fixture" {
		t.Fatalf("lookup health-a = %+v ok=%v", dst, ok)
	}
	if _, ok := p.Lookup("HEALTH-A"); ok {
		t.Fatal("aliases must be exact")
	}
	addr, ok := dst.Pin([]netip.Addr{netip.MustParseAddr("172.29.90.10")})
	if !ok || addr != "172.29.90.10:8080" {
		t.Fatalf("pin = %q ok=%v", addr, ok)
	}
}

func TestLoadRejectsUnsafeEntries(t *testing.T) {
	cases := map[string]any{
		"loopback":  []map[string]any{{"alias": "x", "url": "http://fixture/", "ips": []string{"127.0.0.1"}}},
		"metadata":  []map[string]any{{"alias": "x", "url": "http://fixture/", "ips": []string{"169.254.169.254"}}},
		"public":    []map[string]any{{"alias": "x", "url": "http://fixture/", "ips": []string{"8.8.8.8"}}},
		"cgnat":     []map[string]any{{"alias": "x", "url": "http://fixture/", "ips": []string{"100.64.0.1"}}},
		"aws-meta":  []map[string]any{{"alias": "x", "url": "http://fixture/", "ips": []string{"fd00:ec2::254"}}},
		"mapped":    []map[string]any{{"alias": "x", "url": "http://fixture/", "ips": []string{"::ffff:10.0.0.1"}}},
		"query":     []map[string]any{{"alias": "x", "url": "http://fixture/health?x=1", "ips": []string{"10.0.0.1"}}},
		"userinfo":  []map[string]any{{"alias": "x", "url": "http://a:b@fixture/", "ips": []string{"10.0.0.1"}}},
		"localhost": []map[string]any{{"alias": "x", "url": "http://localhost/", "ips": []string{"10.0.0.1"}}},
		"port":      []map[string]any{{"alias": "x", "url": "http://fixture:22/", "ips": []string{"10.0.0.1"}}},
		"alias":     []map[string]any{{"alias": "bad alias", "url": "http://fixture/", "ips": []string{"10.0.0.1"}}},
		"dup": []map[string]any{
			{"alias": "a", "url": "http://fixture/", "ips": []string{"10.0.0.1"}},
			{"alias": "a", "url": "http://other/", "ips": []string{"10.0.0.2"}},
		},
		"literal-mismatch": []map[string]any{{"alias": "x", "url": "http://10.0.0.1/", "ips": []string{"10.0.0.2"}}},
		"empty-ips":        []map[string]any{{"alias": "x", "url": "http://fixture/", "ips": []string{}}},
		"dot":              []map[string]any{{"alias": "x", "url": "http://fixture/./x", "ips": []string{"10.0.0.1"}}},
		"numeric-host":     []map[string]any{{"alias": "x", "url": "http://0x7f000001/", "ips": []string{"10.0.0.1"}}},
	}
	for name, entries := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writePolicy(t, entries))
			if err == nil {
				t.Fatal("expected rejection")
			}
			if strings.Contains(err.Error(), "10.0.0") || strings.Contains(err.Error(), "fixture") {
				t.Fatalf("error leaked details: %v", err)
			}
		})
	}
}

func TestLoadRejectsExtraOrDuplicateJSONKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(path, []byte(`[{"alias":"a","url":"http://fixture/","ips":["10.0.0.1"],"extra":1}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("extra key accepted")
	}
	if err := os.WriteFile(path, []byte(`[{"alias":"a","alias":"b","url":"http://fixture/","ips":["10.0.0.1"]}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("duplicate key accepted")
	}
}

func TestLoadRejectsMoreThan100Aliases(t *testing.T) {
	entries := make([]map[string]any, 0, 101)
	for i := 0; i < 101; i++ {
		entries = append(entries, map[string]any{
			"alias": "a" + strings.Repeat("x", 0) + itoa(i),
			"url":   "http://fixture/",
			"ips":   []string{"10.0.0.1"},
		})
	}
	if _, err := Load(writePolicy(t, entries)); err == nil {
		t.Fatal("expected max alias rejection")
	}
}

func TestPinRejectsMixedOrUnexpectedAnswers(t *testing.T) {
	p, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10", "172.29.90.11"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	dst, _ := p.Lookup("health-a")
	if _, ok := dst.Pin(nil); ok {
		t.Fatal("empty answers accepted")
	}
	if _, ok := dst.Pin([]netip.Addr{netip.MustParseAddr("172.29.90.10"), netip.MustParseAddr("8.8.8.8")}); ok {
		t.Fatal("mixed DNS accepted")
	}
	addr, ok := dst.Pin([]netip.Addr{netip.MustParseAddr("::ffff:172.29.90.10")})
	if !ok || addr != "172.29.90.10:8080" {
		t.Fatalf("mapped pin = %q ok=%v", addr, ok)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
