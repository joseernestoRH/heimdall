package webhook_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "80"
	}
	a, err := netpolicy.NewAllowlist(net.JoinHostPort(host, port))
	if err != nil {
		t.Fatal(err)
	}
	return a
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

	c, err := webhook.NewForTest(webhook.Options{HTTPClient: srv.Client(), Timeout: time.Second}, allowlistForURL(t, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	err = c.Deliver(context.Background(), ports.NotificationRequest{
		URL: srv.URL, EventID: "evt-1", Body: []byte(`{"eventId":"evt-1"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if gotKey != "evt-1" || gotUA == "" || string(body) != `{"eventId":"evt-1"}` {
		t.Fatalf("key=%q ua=%q body=%s", gotKey, gotUA, body)
	}
}

func TestDeliver_RejectsPrivateURL(t *testing.T) {
	c, err := webhook.New(webhook.Options{
		Resolver: staticResolver{addrs: []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}},
		Timeout:  time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = c.Deliver(context.Background(), ports.NotificationRequest{
		URL: "http://127.0.0.1/hook", EventID: "e", Body: []byte("{}"),
	})
	if err == nil {
		t.Fatal("want SSRF denial")
	}
}

func TestDeliver_Non2xxIsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c, err := webhook.NewForTest(webhook.Options{HTTPClient: srv.Client()}, allowlistForURL(t, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Deliver(context.Background(), ports.NotificationRequest{
		URL: srv.URL, EventID: "e", Body: []byte("{}"),
	}); err == nil {
		t.Fatal("want error")
	}
}

const (
	secretPath  = "SECRETPATHTOKEN123"
	secretQuery = "SECRETQUERYTOKEN456"
	tokenURL    = "https://hooks.example.test/services/" + secretPath + "?token=" + secretQuery
)

func assertSanitized(t *testing.T, err error, wantClass string) {
	t.Helper()
	if err == nil {
		t.Fatal("want error")
	}
	var ne *ports.NotificationError
	if !errors.As(err, &ne) {
		t.Fatalf("err %T is not a NotificationError", err)
	}
	if ne.Class != wantClass {
		t.Fatalf("class=%q want %q", ne.Class, wantClass)
	}
	for _, s := range []string{secretPath, secretQuery, "hooks.example.test", "203.0.113.10"} {
		if strings.Contains(err.Error(), s) {
			t.Fatalf("error leaks %q: %q", s, err.Error())
		}
	}
}

func tokenClient(t *testing.T, r webhook.Resolver, dial webhook.DialFunc) *webhook.Client {
	t.Helper()
	allow, err := netpolicy.NewAllowlist("203.0.113.10:443")
	if err != nil {
		t.Fatal(err)
	}
	c, err := webhook.NewForTest(webhook.Options{Resolver: r, DialContext: dial, Timeout: time.Second}, allow)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDeliver_ConnectFailureDoesNotLeakTokenURL(t *testing.T) {
	dialed := false
	c := tokenClient(t,
		staticResolver{addrs: []net.IPAddr{{IP: net.ParseIP("203.0.113.10")}}},
		func(_ context.Context, network, address string) (net.Conn, error) {
			dialed = true
			return nil, &net.OpError{Op: "dial", Net: network, Err: errors.New("connection refused")}
		})
	err := c.Deliver(context.Background(), ports.NotificationRequest{URL: tokenURL, EventID: "e", Body: []byte("{}")})
	if !dialed {
		t.Fatal("dial hook not reached")
	}
	assertSanitized(t, err, webhook.ClassConnect)
}

func TestDeliver_DNSFailureDoesNotLeakTokenURL(t *testing.T) {
	c := tokenClient(t, failingResolver{}, nil)
	err := c.Deliver(context.Background(), ports.NotificationRequest{URL: tokenURL, EventID: "e", Body: []byte("{}")})
	assertSanitized(t, err, webhook.ClassDNS)
}

func TestDeliver_PolicyDeniedIsClassified(t *testing.T) {
	c, err := webhook.New(webhook.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	err = c.Deliver(context.Background(), ports.NotificationRequest{
		URL: "http://127.0.0.1/hook/" + secretPath, EventID: "e", Body: []byte("{}"),
	})
	assertSanitized(t, err, webhook.ClassPolicyDenied)
}

func TestDeliver_HTTPStatusIsClassified(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	c, err := webhook.NewForTest(webhook.Options{HTTPClient: srv.Client()}, allowlistForURL(t, srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	err = c.Deliver(context.Background(), ports.NotificationRequest{URL: srv.URL + "/" + secretPath, EventID: "e", Body: []byte("{}")})
	assertSanitized(t, err, webhook.ClassHTTPStatus)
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

type staticResolver struct{ addrs []net.IPAddr }

func (s staticResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return s.addrs, nil
}

type failingResolver struct{}

func (failingResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}
