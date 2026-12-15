package httpprobe_test

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	fn    func(ctx context.Context, host string) ([]net.IPAddr, error)
	calls int
}

func (f *fakeResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fn != nil {
		return f.fn(ctx, host)
	}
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

// recordingDialer observes dial targets without retaining state on the production client.
type recordingDialer struct {
	mu    sync.Mutex
	addrs []string
	next  httpprobe.DialFunc
}

func (d *recordingDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	d.mu.Lock()
	d.addrs = append(d.addrs, address)
	d.mu.Unlock()
	if d.next != nil {
		return d.next(ctx, network, address)
	}
	var dialer net.Dialer
	return dialer.DialContext(ctx, network, address)
}

func (d *recordingDialer) Addrs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, len(d.addrs))
	copy(out, d.addrs)
	return out
}

func allowlistForURL(t *testing.T, raw string) *netpolicy.Allowlist {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	entry := net.JoinHostPort(host, port)
	a, err := netpolicy.NewAllowlist(entry)
	if err != nil {
		t.Fatalf("allowlist %q: %v", entry, err)
	}
	return a
}

func newTestClient(t *testing.T, srvURL string, opts httpprobe.Options) *httpprobe.Client {
	t.Helper()
	allow := allowlistForURL(t, srvURL)
	if opts.DialContext == nil {
		opts.DialContext = (&recordingDialer{}).DialContext
	}
	c, err := httpprobe.NewForTest(opts, allow)
	if err != nil {
		t.Fatalf("NewForTest: %v", err)
	}
	return c
}

func newProductionStyleClient(t *testing.T, opts httpprobe.Options) *httpprobe.Client {
	t.Helper()
	c, err := httpprobe.NewForTest(opts, nil)
	if err != nil {
		t.Fatalf("NewForTest nil allow: %v", err)
	}
	return c
}

func TestNew_ProductionCannotEnablePrivateExceptions(t *testing.T) {
	c, err := httpprobe.New(httpprobe.Options{})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	res, err := c.Check(context.Background(), ports.ProbeRequest{
		URL:     "http://127.0.0.1/",
		Timeout: time.Second,
	})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonInvalidURL && res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("reason=%q want policy/invalid for loopback without fixture allowlist", res.FailureReason)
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

	client := newTestClient(t, srv.URL, httpprobe.Options{MaxConcurrent: 1})

	startedFirst := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		close(startedFirst)
		_, _ = client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 5 * time.Second})
	}()
	<-startedFirst
	time.Sleep(30 * time.Millisecond)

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

	client := newTestClient(t, srv.URL, httpprobe.Options{})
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

	client := newTestClient(t, srv.URL, httpprobe.Options{})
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
	rec := &recordingDialer{
		next: func(ctx context.Context, network, address string) (net.Conn, error) {
			return nil, &net.OpError{Op: "dial", Err: errString("should not dial")}
		},
	}
	client := newProductionStyleClient(t, httpprobe.Options{
		Resolver:    resolver,
		DialContext: rec.DialContext,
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
	if len(rec.Addrs()) != 0 {
		t.Fatalf("dials=%v, want none", rec.Addrs())
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestCheck_RedirectToMetadataDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/", http.StatusFound)
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonRedirectDenied && res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_AllowsExactlyThreeRedirects(t *testing.T) {
	var hops atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(hops.Add(1))
		if n <= 3 {
			http.Redirect(w, r, fmt.Sprintf("%s/h%d", srv.URL, n), http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{MaxRedirects: 3})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL + "/start", Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Outcome != check.OutcomeHealthy {
		t.Fatalf("result=%#v hops=%d want healthy after exactly 3 redirects", res, hops.Load())
	}
	if hops.Load() != 4 { // original + 3 redirect targets
		t.Fatalf("hops=%d want 4 requests", hops.Load())
	}
}

func TestCheck_RejectsFourthRedirect(t *testing.T) {
	var hops atomic.Int32
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = hops.Add(1)
		http.Redirect(w, r, srv.URL+r.URL.Path+"/n", http.StatusFound)
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{MaxRedirects: 3})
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

	client := newTestClient(t, srv.URL, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 50 * time.Millisecond})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonTimeout {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_ResponseTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.Copy(w, strings.NewReader(strings.Repeat("x", 300*1024)))
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{MaxBodyBytes: 256 * 1024})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonResponseTooLarge {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_TruncatedBodyNeverHealthy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "no hijack", http.StatusInternalServerError)
			return
		}
		conn, buf, err := hj.Hijack()
		if err != nil {
			return
		}
		_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\nConnection: close\r\n\r\npartial")
		_ = buf.Flush()
		_ = conn.Close()
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Outcome == check.OutcomeHealthy {
		t.Fatalf("must not be healthy on truncated body: %#v", res)
	}
	if res.FailureReason != check.ReasonConnect {
		t.Fatalf("reason=%q want connect (transport body failure)", res.FailureReason)
	}
	if res.StatusCode == nil || *res.StatusCode != 200 {
		t.Fatalf("want preserved status 200, got %#v", res.StatusCode)
	}
}

func TestCheck_SlowBodyExceedsDeadline(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		w.WriteHeader(http.StatusOK)
		flusher, _ := w.(http.Flusher)
		for {
			if _, err := w.Write([]byte("x")); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 80 * time.Millisecond})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Outcome == check.OutcomeHealthy {
		t.Fatalf("must not be healthy: %#v", res)
	}
	if res.FailureReason != check.ReasonTimeout {
		t.Fatalf("reason=%q want timeout", res.FailureReason)
	}
	if res.StatusCode == nil || *res.StatusCode != 200 {
		t.Fatalf("want preserved status 200, got %#v", res.StatusCode)
	}
}

func TestCheck_CanceledDuringBody(t *testing.T) {
	bodyStarted := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100000")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		if _, err := w.Write([]byte("chunk")); err != nil {
			return
		}
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(bodyStarted)
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-bodyStarted
		time.Sleep(30 * time.Millisecond) // ensure client entered body drain
		cancel()
	}()

	res, err := client.Check(ctx, ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.Outcome == check.OutcomeHealthy {
		t.Fatalf("must not be healthy: %#v", res)
	}
	if res.FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q want canceled", res.FailureReason)
	}
	if res.StatusCode == nil || *res.StatusCode != 200 {
		t.Fatalf("want preserved status 200, got %#v", res.StatusCode)
	}
}

func TestCheck_TLSInvalid(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{TLSInsecure: false})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: 2 * time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonTLS && res.FailureReason != check.ReasonConnect {
		t.Fatalf("reason=%q result=%#v", res.FailureReason, res)
	}
}

func TestCheck_TLSInsecureAllowsSelfSigned(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{TLSInsecure: true})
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

	client := newTestClient(t, srv.URL, httpprobe.Options{MaxConcurrent: 2})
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
	rec := &recordingDialer{
		next: func(ctx context.Context, network, address string) (net.Conn, error) {
			return nil, errString("no")
		},
	}
	client := newProductionStyleClient(t, httpprobe.Options{
		Resolver:    resolver,
		DialContext: rec.DialContext,
	})
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: "https://mixed.example/", Timeout: time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("reason=%q", res.FailureReason)
	}
	if len(rec.Addrs()) != 0 {
		t.Fatalf("dials=%v", rec.Addrs())
	}
}

func TestCheck_PinValidatedAddress(t *testing.T) {
	resolver := &fakeResolver{addrs: map[string][]net.IPAddr{
		"pin.example": {{IP: net.ParseIP("203.0.113.10")}},
	}}
	allow, err := netpolicy.NewAllowlist("203.0.113.10:80")
	if err != nil {
		t.Fatal(err)
	}
	rec := &recordingDialer{
		next: func(ctx context.Context, network, address string) (net.Conn, error) {
			return nil, errString("refuse after observe")
		},
	}
	client, err := httpprobe.NewForTest(httpprobe.Options{
		Resolver:    resolver,
		DialContext: rec.DialContext,
	}, allow)
	if err != nil {
		t.Fatalf("NewForTest: %v", err)
	}
	_, _ = client.Check(context.Background(), ports.ProbeRequest{URL: "http://pin.example/", Timeout: time.Second})
	addrs := rec.Addrs()
	if len(addrs) != 1 || !strings.HasPrefix(addrs[0], "203.0.113.10:") {
		t.Fatalf("dialed=%v, want pinned documentation IP", addrs)
	}
}

func TestCheck_CanceledContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()

	client := newTestClient(t, srv.URL, httpprobe.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res, err := client.Check(ctx, ports.ProbeRequest{URL: srv.URL, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q", res.FailureReason)
	}
}

func TestCheck_DNSTimeoutClassifiedAsTimeout(t *testing.T) {
	resolver := &fakeResolver{
		fn: func(ctx context.Context, host string) ([]net.IPAddr, error) {
			<-ctx.Done()
			return nil, fmt.Errorf("lookup stalled: %w", ctx.Err())
		},
	}
	client := newProductionStyleClient(t, httpprobe.Options{
		Resolver: resolver,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			t.Fatal("should not dial")
			return nil, errString("no")
		},
	})
	res, err := client.Check(context.Background(), ports.ProbeRequest{
		URL:     "http://slow-dns.example/",
		Timeout: 40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonTimeout {
		t.Fatalf("reason=%q want timeout (deadline over DNS)", res.FailureReason)
	}
}

func TestCheck_DNSCanceledClassifiedAsCanceled(t *testing.T) {
	block := make(chan struct{})
	resolver := &fakeResolver{
		fn: func(ctx context.Context, host string) ([]net.IPAddr, error) {
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("lookup canceled: %w", ctx.Err())
			case <-block:
				return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
			}
		},
	}
	client := newProductionStyleClient(t, httpprobe.Options{
		Resolver: resolver,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return nil, errString("no")
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(20 * time.Millisecond)
		cancel()
	}()
	res, err := client.Check(ctx, ports.ProbeRequest{
		URL:     "http://cancel-dns.example/",
		Timeout: 2 * time.Second,
	})
	close(block)
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q want canceled", res.FailureReason)
	}
}

func TestAllowlist_ExactIPPortOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	wrongPortAllow, err := netpolicy.NewAllowlist(net.JoinHostPort(u.Hostname(), "9"))
	if err != nil {
		t.Fatal(err)
	}
	client, err := httpprobe.NewForTest(httpprobe.Options{}, wrongPortAllow)
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Check(context.Background(), ports.ProbeRequest{URL: srv.URL, Timeout: time.Second})
	if err != nil {
		t.Fatalf("Check: %v", err)
	}
	if res.FailureReason != check.ReasonInvalidURL && res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("wrong-port allowlist must not open fixture: reason=%q", res.FailureReason)
	}
}

// Silence unused import in case TLS path differs.
var _ = tls.VersionTLS12
