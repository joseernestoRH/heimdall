package webhook_test

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/webhook"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func allowlistForURL(t *testing.T, raw string) *netpolicy.Allowlist {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	a, err := netpolicy.NewAllowlist(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func fixtureClient(t *testing.T, opts webhook.Options, fx webhook.Fixtures) *webhook.Client {
	t.Helper()
	if opts.Timeout == 0 {
		opts.Timeout = 2 * time.Second
	}
	c, err := webhook.NewForTest(opts, fx)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func deliver(c *webhook.Client, target string) error {
	return c.Deliver(context.Background(), ports.NotificationRequest{URL: target, EventID: "e", Body: []byte("{}")})
}

func TestDeliver_SuccessAndIdempotencyKey(t *testing.T) {
	var gotKey, gotUA string
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Idempotency-Key")
		gotUA = r.Header.Get("User-Agent")
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL)})
	err := c.Deliver(context.Background(), ports.NotificationRequest{
		URL: srv.URL, EventID: "evt-1", Body: []byte(`{"eventId":"evt-1"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "evt-1" || gotUA == "" || string(body) != `{"eventId":"evt-1"}` {
		t.Fatalf("key=%q ua=%q body=%s", gotKey, gotUA, body)
	}
}

func TestNew_ProductionTransportIsHardened(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://proxy.invalid:3128")
	t.Setenv("HTTP_PROXY", "http://proxy.invalid:3128")
	c, err := webhook.New(webhook.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := webhook.TLSConfigForTest(c)
	if cfg.MinVersion != tls.VersionTLS12 {
		t.Fatalf("MinVersion=%x want TLS 1.2", cfg.MinVersion)
	}
	if cfg.InsecureSkipVerify {
		t.Fatal("certificate verification must be enabled")
	}
	if cfg.RootCAs != nil {
		t.Fatal("production client must use system roots")
	}
	if webhook.ProxyConfiguredForTest(c) {
		t.Fatal("proxy must not be used (env proxies could escape SSRF policy)")
	}
}

func TestOptions_HaveNoTransportOverrides(t *testing.T) {
	var got []string
	typ := reflect.TypeOf(webhook.Options{})
	for i := 0; i < typ.NumField(); i++ {
		got = append(got, typ.Field(i).Name)
	}
	sort.Strings(got)
	want := []string{"MaxBodyBytes", "MaxRedirects", "Timeout"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("production Options fields=%v want %v (fixtures belong in export_test.go)", got, want)
	}
}

func TestDeliver_RejectsPrivateURL(t *testing.T) {
	c, err := webhook.New(webhook.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := deliver(c, "http://127.0.0.1/hook"); err == nil {
		t.Fatal("want SSRF denial")
	}
}

func TestDeliver_RedirectsRejectedByDefault(t *testing.T) {
	var followed atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("/hook", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/elsewhere", func(w http.ResponseWriter, _ *http.Request) {
		followed.Store(true)
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL)})
	assertClass(t, deliver(c, srv.URL+"/hook"), webhook.ClassRedirectDenied)
	if followed.Load() {
		t.Fatal("redirect target must not be requested")
	}
}

func TestDeliver_EnabledRedirectStillPolicyChecked(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer srv.Close()
	c := fixtureClient(t, webhook.Options{MaxRedirects: 1}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL)})
	assertClass(t, deliver(c, srv.URL), webhook.ClassRedirectDenied)
}

func TestDeliver_ResponseReadFailureIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			t.Error("hijack unsupported")
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\npartial")
		_ = buf.Flush()
		_ = conn.Close()
	}))
	defer srv.Close()
	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL)})
	assertClass(t, deliver(c, srv.URL), webhook.ClassResponseRead)
}

func TestDeliver_EmptyDNSResultRejected(t *testing.T) {
	dialed := false
	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{
		Resolver: staticResolver{},
		Dial: func(context.Context, string, string) (net.Conn, error) {
			dialed = true
			return nil, errors.New("unreachable")
		},
	})
	assertClass(t, deliver(c, "https://hooks.example.test/x"), webhook.ClassDNS)
	if dialed {
		t.Fatal("must not dial without resolved addresses")
	}
}

func TestDeliver_UntrustedCertificateRejected(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL)})
	assertClass(t, deliver(c, srv.URL), webhook.ClassTLS)
}

func TestDeliver_TrustedTLSSucceeds(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL), RootCAs: poolFor(srv)})
	if err := deliver(c, srv.URL); err != nil {
		t.Fatal(err)
	}
}

func TestDeliver_TLSBelow12Rejected(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11}
	srv.StartTLS()
	defer srv.Close()
	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL), RootCAs: poolFor(srv)})
	assertClass(t, deliver(c, srv.URL), webhook.ClassTLS)
}

func TestDeliver_Non2xxIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL)})
	assertClass(t, deliver(c, srv.URL), webhook.ClassHTTPStatus)
}

const (
	secretPath  = "SECRETPATHTOKEN123"
	secretQuery = "SECRETQUERYTOKEN456"
	tokenURL    = "https://hooks.example.test/services/" + secretPath + "?token=" + secretQuery
)

func assertClass(t *testing.T, err error, wantClass string) {
	t.Helper()
	if err == nil {
		t.Fatal("want error")
	}
	var ne *ports.NotificationError
	if !errors.As(err, &ne) {
		t.Fatalf("err %T (%v) is not a NotificationError", err, err)
	}
	if ne.Class != wantClass {
		t.Fatalf("class=%q want %q", ne.Class, wantClass)
	}
	for _, s := range []string{secretPath, secretQuery, "hooks.example.test", "203.0.113.10", "127.0.0.1"} {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("error leaks %q: %q", s, err.Error())
		}
	}
}

func tokenClient(t *testing.T, r interface {
	LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
}, dial func(context.Context, string, string) (net.Conn, error)) *webhook.Client {
	t.Helper()
	allow, err := netpolicy.NewAllowlist("203.0.113.10:443")
	if err != nil {
		t.Fatal(err)
	}
	return fixtureClient(t, webhook.Options{Timeout: time.Second}, webhook.Fixtures{Allow: allow, Resolver: r, Dial: dial})
}

func TestDeliver_ConnectFailureDoesNotLeakTokenURL(t *testing.T) {
	dialed := false
	c := tokenClient(t,
		staticResolver{addrs: []net.IPAddr{{IP: net.ParseIP("203.0.113.10")}}},
		func(_ context.Context, network, _ string) (net.Conn, error) {
			dialed = true
			return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("connection refused")}
		})
	err := deliver(c, tokenURL)
	if !dialed {
		t.Fatal("dial hook not reached")
	}
	assertClass(t, err, webhook.ClassConnect)
}

func TestDeliver_DNSFailureDoesNotLeakTokenURL(t *testing.T) {
	c := tokenClient(t, failingResolver{}, nil)
	assertClass(t, deliver(c, tokenURL), webhook.ClassDNS)
}

func TestDeliver_PolicyDeniedIsClassified(t *testing.T) {
	c, err := webhook.New(webhook.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	assertClass(t, deliver(c, "http://127.0.0.1/hook/"+secretPath), webhook.ClassPolicyDenied)
}

func TestDeliver_HTTPStatusIsClassified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c := fixtureClient(t, webhook.Options{}, webhook.Fixtures{Allow: allowlistForURL(t, srv.URL)})
	err := deliver(c, srv.URL+"/"+secretPath)
	assertClass(t, err, webhook.ClassHTTPStatus)
	if err.Error() != "http_status 503" {
		t.Fatalf("err=%q", err.Error())
	}
}

func TestDeliver_ParentCancelReturnsContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := tokenClient(t,
		staticResolver{addrs: []net.IPAddr{{IP: net.ParseIP("203.0.113.10")}}},
		func(context.Context, string, string) (net.Conn, error) {
			cancel()
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: context.Canceled}
		})
	err := c.Deliver(ctx, ports.NotificationRequest{URL: tokenURL, EventID: "e", Body: []byte("{}")})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err=%v want context.Canceled", err)
	}
}

func poolFor(srv *httptest.Server) *x509.CertPool {
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return pool
}

type staticResolver struct{ addrs []net.IPAddr }

func (s staticResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return s.addrs, nil
}

type failingResolver struct{}

func (failingResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}
