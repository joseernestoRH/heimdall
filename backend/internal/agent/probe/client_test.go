package probe

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
)

type countingDialer struct {
	n    atomic.Int64
	next func(context.Context, string, string) (net.Conn, error)
}

func (d *countingDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.n.Add(1)
	return d.next(ctx, network, address)
}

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

func TestCheckHealthyPinnedPrivateDestination(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" || r.Header.Get("User-Agent") != "HeimdallAgent/1.0" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, "ok")
	})}}
	go srv.Start()
	defer srv.Close()

	// Policy pins a private IP; the counting dialer redirects only to this local fixture.
	c, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	var dialer countingDialer
	dialer.next = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != net.JoinHostPort("172.29.90.10", "8080") {
			t.Fatalf("unexpected dial target %q", address)
		}
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("172.29.90.10")}, nil
	}
	c.dial = dialer.DialContext

	res := c.Check(context.Background(), "health-a", 5*time.Second)
	if res.Outcome != check.OutcomeHealthy || res.StatusCode == nil || *res.StatusCode != 200 {
		t.Fatalf("result = %+v", res)
	}
	if dialer.n.Load() != 1 {
		t.Fatalf("dial count = %d", dialer.n.Load())
	}
}

func TestCheckDeniesBeforeDial(t *testing.T) {
	c, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	var dialer countingDialer
	dialer.next = func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("dial must not run")
		return nil, nil
	}
	c.dial = dialer.DialContext
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{
			netip.MustParseAddr("172.29.90.10"),
			netip.MustParseAddr("8.8.8.8"),
		}, nil
	}

	cases := []struct {
		name   string
		alias  string
		lookup []netip.Addr
		reason check.FailureReason
	}{
		{name: "unknown-alias", alias: "missing", reason: check.ReasonPolicyDenied},
		{name: "mixed-dns", alias: "health-a", lookup: []netip.Addr{netip.MustParseAddr("172.29.90.10"), netip.MustParseAddr("8.8.8.8")}, reason: check.ReasonPolicyDenied},
		{name: "unexpected-ip", alias: "health-a", lookup: []netip.Addr{netip.MustParseAddr("10.0.0.9")}, reason: check.ReasonPolicyDenied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.lookup != nil {
				c.lookup = func(context.Context, string, string) ([]netip.Addr, error) { return tc.lookup, nil }
			} else {
				c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
					t.Fatal("lookup must not run for unknown alias")
					return nil, nil
				}
			}
			res := c.Check(context.Background(), tc.alias, 5*time.Second)
			if res.Outcome != check.OutcomeUnhealthy || res.FailureReason != tc.reason {
				t.Fatalf("result = %+v", res)
			}
			if dialer.n.Load() != 0 {
				t.Fatalf("dial count = %d", dialer.n.Load())
			}
		})
	}
}

func TestCheckRejectsRedirectWithoutSecondRequest(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var hits atomic.Int64
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Location", "http://fixture:8080/elsewhere")
		w.WriteHeader(http.StatusFound)
	})}}
	go srv.Start()
	defer srv.Close()

	c, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	var dialer countingDialer
	dialer.next = func(ctx context.Context, network, address string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("172.29.90.10")}, nil
	}
	c.dial = dialer.DialContext

	res := c.Check(context.Background(), "health-a", 5*time.Second)
	if res.FailureReason != check.ReasonRedirectDenied || dialer.n.Load() != 1 || hits.Load() != 1 {
		t.Fatalf("result=%+v dials=%d hits=%d", res, dialer.n.Load(), hits.Load())
	}
}

func TestCheckClassifiesHTTPAndBodyLimits(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var mode atomic.Value
	mode.Store("4xx")
	srv := &httptest.Server{Listener: ln, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load().(string) {
		case "4xx":
			w.WriteHeader(http.StatusNotFound)
		case "5xx":
			w.WriteHeader(http.StatusBadGateway)
		case "big":
			w.Header().Set("Content-Length", "262145")
			w.WriteHeader(http.StatusOK)
			io.CopyN(w, strings.NewReader(strings.Repeat("a", 262145)), 262145)
		}
	})}}
	go srv.Start()
	defer srv.Close()

	c, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	var dialer countingDialer
	dialer.next = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("172.29.90.10")}, nil
	}
	c.dial = dialer.DialContext

	res := c.Check(context.Background(), "health-a", 5*time.Second)
	if res.FailureReason != check.ReasonHTTP4xx {
		t.Fatalf("4xx = %+v", res)
	}
	mode.Store("5xx")
	res = c.Check(context.Background(), "health-a", 5*time.Second)
	if res.FailureReason != check.ReasonHTTP5xx {
		t.Fatalf("5xx = %+v", res)
	}
	mode.Store("big")
	res = c.Check(context.Background(), "health-a", 5*time.Second)
	if res.FailureReason != check.ReasonResponseTooLarge {
		t.Fatalf("too large = %+v", res)
	}
}

func TestCheckTLSFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cert, err := selfSigned("wrong.example")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})}
	go srv.ServeTLS(ln, "", "")
	defer srv.Close()

	c, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "https://fixture/health",
		"ips":   []string{"172.29.90.10"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	var dialer countingDialer
	dialer.next = func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, ln.Addr().String())
	}
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("172.29.90.10")}, nil
	}
	c.dial = dialer.DialContext

	res := c.Check(context.Background(), "health-a", 5*time.Second)
	if res.FailureReason != check.ReasonTLS || dialer.n.Load() != 1 {
		t.Fatalf("tls result=%+v dials=%d", res, dialer.n.Load())
	}
}

func TestCheckTimeoutAndDNS(t *testing.T) {
	c, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	var dialer countingDialer
	dialer.next = func(ctx context.Context, _, _ string) (net.Conn, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	c.dial = dialer.DialContext
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("172.29.90.10")}, nil
	}
	res := c.Check(context.Background(), "health-a", time.Second)
	if res.FailureReason != check.ReasonTimeout {
		t.Fatalf("timeout = %+v", res)
	}

	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return nil, &net.DNSError{Err: "no such host", Name: "fixture", IsNotFound: true}
	}
	res = c.Check(context.Background(), "health-a", 5*time.Second)
	if res.FailureReason != check.ReasonDNS {
		t.Fatalf("dns = %+v", res)
	}
}

func TestCheckRejectsInvalidTimeoutWithoutDial(t *testing.T) {
	c, err := Load(writePolicy(t, []map[string]any{{
		"alias": "health-a",
		"url":   "http://fixture:8080/health",
		"ips":   []string{"172.29.90.10"},
	}}))
	if err != nil {
		t.Fatal(err)
	}
	var dialer countingDialer
	dialer.next = func(context.Context, string, string) (net.Conn, error) {
		t.Fatal("dial")
		return nil, nil
	}
	c.dial = dialer.DialContext
	res := c.Check(context.Background(), "health-a", 500*time.Millisecond)
	if res.FailureReason != check.ReasonPolicyDenied || dialer.n.Load() != 0 {
		t.Fatalf("result=%+v dials=%d", res, dialer.n.Load())
	}
}

func selfSigned(dns string) (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: dns},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{dns},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return tls.Certificate{}, err
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return tls.X509KeyPair(certPEM, keyPEM)
}
