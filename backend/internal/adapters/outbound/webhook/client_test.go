package webhook_test

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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

type staticResolver struct{ addrs []net.IPAddr }

func (s staticResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return s.addrs, nil
}
