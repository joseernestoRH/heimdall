package httpprobe_test

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/httpprobe"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

type fakeResolver struct {
	mu    sync.Mutex
	addrs map[string][]net.IPAddr
	err   error
	calls int
}

func (f *fakeResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	if addrs, ok := f.addrs[host]; ok {
		out := make([]net.IPAddr, len(addrs))
		copy(out, addrs)
		return out, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

func loopbackAllowlist(t *testing.T) *netpolicy.Allowlist {
	t.Helper()
	a, err := netpolicy.NewAllowlist("127.0.0.1/8", "::1/128")
	if err != nil {
		t.Fatalf("allowlist: %v", err)
	}
	return a
}

func newTestClient(t *testing.T, opts httpprobe.Options) *httpprobe.Client {
	t.Helper()
	if opts.Allowlist == nil {
		opts.Allowlist = loopbackAllowlist(t)
	}
	c, err := httpprobe.NewForTest(opts)
	if err != nil {
		t.Fatalf("NewForTest: %v", err)
	}
	return c
}

func TestNew_RejectsAllowlist(t *testing.T) {
	_, err := httpprobe.New(httpprobe.Options{Allowlist: loopbackAllowlist(t)})
	if err == nil {
		t.Fatal("expected New to reject Allowlist")
	}
	_, err = httpprobe.New(httpprobe.Options{})
	if err != nil {
		t.Fatalf("New without allowlist: %v", err)
	}
}

func TestCheck_TimeoutIncludesSemaphoreWait(t *testing.T) {
	hold := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-hold:
		case <-r.Context().Done():
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{MaxConcurrent: 1})

	startedFirst := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		close(startedFirst)
		_, _ = client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 5 * time.Second})
	}()
	<-startedFirst
	time.Sleep(30 * time.Millisecond) // let first Check acquire the semaphore

	started := time.Now()
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 80 * time.Millisecond})
	elapsed := time.Since(started)
	close(hold)
	wg.Wait()

	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonTimeout {
		t.Fatalf("reason=%q want timeout (semaphore wait must honor probe timeout)", res.FailureReason)
	}
	if elapsed > 400*time.Millisecond {
		t.Fatalf("elapsed=%v, expected timeout to bound semaphore wait", elapsed)
	}
}

func TestCheck_Healthy2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Outcome != check.OutcomeHealthy || res.StatusCode == nil || *res.StatusCode != 200 {
		t.Fatalf("result=%#v", res)
	}
	if res.Duration <= 0 {
		t.Fatalf("expected positive duration, got %v", res.Duration)
	}
}

func TestCheck_HTTP500Unhealthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Outcome != check.OutcomeUnhealthy || res.FailureReason != check.ReasonHTTP5xx {
		t.Fatalf("result=%#v", res)
	}
}

func TestCheck_PolicyDeniedPrivateIP_NoDial(t *testing.T) {
	resolver := &fakeResolver{addrs: map[string][]net.IPAddr{
		"evil.example": {{IP: net.ParseIP("10.0.0.5")}},
	}}
	var dials atomic.Int32
	client := newTestClient(t, httpprobe.Options{
		Allowlist: nil, // production deny
		Resolver:  resolver,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			dials.Add(1)
			return nil, errorsNew("should not dial")
		},
	})

	res, err := client.Check(context.Background(), ports.ProbeRequest{
		URL:     "http://evil.example/",
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
	if dials.Load() != 0 {
		t.Fatalf("dials=%d, want 0", dials.Load())
	}
	if len(client.DialedAddresses()) != 0 {
		t.Fatalf("dialed=%v", client.DialedAddresses())
	}
}

func errorsNew(s string) error { return &net.OpError{Op: "dial", Err: errString(s)} }

type errString string

func (e errString) Error() string { return string(e) }

func TestCheck_RedirectToMetadataDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
	}))
	defer srv.Close()

	// Fixture allowlist covers httptest loopback; redirect target remains denied.
	client := newTestClient(t, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonRedirectDenied && res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_RedirectCap(t *testing.T) {
	var hops atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(hops.Add(1))
		if n > 5 {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, srv.URL+r.URL.Path+"/n", http.StatusFound)
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{MaxRedirects: 3})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL + "/start", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonRedirectDenied {
		t.Fatalf("reason=%q hops=%d result=%#v", res.FailureReason, hops.Load(), res)
	}
}

func TestCheck_Timeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonTimeout && res.FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_ResponseTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, strings.NewReader(strings.Repeat("x", 300*1024)))
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{MaxBodyBytes: 256 * 1024})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonResponseTooLarge {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_TLSInvalid(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{TLSInsecure: false})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonTLS && res.FailureReason != check.ReasonConnect {
		// httptest cert often surfaces as tls verification failure.
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_TLSInsecureAllowsSelfSigned(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{TLSInsecure: true})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Outcome != check.OutcomeHealthy {
		t.Fatalf("result=%#v", res)
	}
}

func TestCheck_ConcurrencyBound(t *testing.T) {
	var inFlight atomic.Int32
	var maxFlight atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := inFlight.Add(1)
		for {
			prev := maxFlight.Load()
			if cur <= prev || maxFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		time.Sleep(80 * time.Millisecond)
		inFlight.Add(-1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{MaxConcurrent: 2})
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
		}()
	}
	wg.Wait()
	if maxFlight.Load() > 2 {
		t.Fatalf("max in-flight=%d, want <=2", maxFlight.Load())
	}
}

func TestCheck_AnyPrivateResolvedDenies(t *testing.T) {
	resolver := &fakeResolver{addrs: map[string][]net.IPAddr{
		"mixed.example": {
			{IP: net.ParseIP("8.8.8.8")},
			{IP: net.ParseIP("10.0.0.1")},
		},
	}}
	var dials atomic.Int32
	client := newTestClient(t, httpprobe.Options{
		Allowlist: nil,
		Resolver:  resolver,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			dials.Add(1)
			return nil, errString("no")
		},
	})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: "https://mixed.example/", Timeout: time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("reason=%q", res.FailureReason)
	}
	if dials.Load() != 0 {
		t.Fatalf("dials=%d", dials.Load())
	}
}

func TestCheck_PinValidatedAddress(t *testing.T) {
	// Resolver returns a public IP; dial must use that IP (pinned), not re-resolve.
	resolver := &fakeResolver{addrs: map[string][]net.IPAddr{
		"pin.example": {{IP: net.ParseIP("203.0.113.10")}}, // documentation range — blocked!
	}}
	// Use allowlist for documentation IP to simulate "validated public" pin target in tests.
	allow, err := netpolicy.NewAllowlist("203.0.113.10")
	if err != nil {
		t.Fatal(err)
	}
	var dialed string
	client := newTestClient(t, httpprobe.Options{
		Allowlist: allow,
		Resolver:  resolver,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			dialed = address
			return nil, errString("refuse after observe")
		},
	})
	_, _ = client.Check(context.Background(), ports.ProbeRequest{URL: "http://pin.example/", Timeout: time.Second})
	if !strings.HasPrefix(dialed, "203.0.113.10:") {
		t.Fatalf("dialed=%q, want pinned documentation IP", dialed)
	}
}

func TestCheck_CanceledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := newTestClient(t, httpprobe.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := client.Check(ctx, ports.ProbeRequest{URL: srv.URL, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonCanceled && res.FailureReason != check.ReasonTimeout {
		t.Fatalf("reason=%q", res.FailureReason)
	}
}

// Silence unused import in case TLS path differs.
var _ = tls.VersionTLS12
