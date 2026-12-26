package synthprobe_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/synthprobe"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/probe"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/netpolicy"
)

func TestTCPRunnerRefusedAndPolicy(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	allow, err := netpolicy.NewAllowlist(net.JoinHostPort(host, portStr))
	if err != nil {
		t.Fatal(err)
	}
	r := &synthprobe.TCPRunner{Allow: allow}
	res, err := r.Run(context.Background(), probe.Spec{
		Type: probe.TypeTCP, Version: 1,
		TCP: &probe.TCPSpec{Host: host, Port: port, Timeout: time.Second},
	})
	if err != nil || res.Outcome != check.OutcomeHealthy {
		t.Fatalf("open port: %+v %v", res, err)
	}
	_ = ln.Close()
	res, err = r.Run(context.Background(), probe.Spec{
		Type: probe.TypeTCP, Version: 1,
		TCP: &probe.TCPSpec{Host: host, Port: port, Timeout: 200 * time.Millisecond},
	})
	if err != nil || res.Outcome != check.OutcomeUnhealthy {
		t.Fatalf("refused: %+v %v", res, err)
	}
	denied := &synthprobe.TCPRunner{} // no allowlist → loopback denied
	res, err = denied.Run(context.Background(), probe.Spec{
		Type: probe.TypeTCP, Version: 1,
		TCP: &probe.TCPSpec{Host: "127.0.0.1", Port: 9, Timeout: 50 * time.Millisecond},
	})
	if err != nil || res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("policy: %+v %v", res, err)
	}
}

func TestHTTPAssertAndMultiStep(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("X-Env", "lab")
			_, _ = w.Write([]byte(`{"status":"up","token":"abc"}`))
		case "/step2":
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	doer := &passthroughDoer{client: srv.Client()}
	assert := &synthprobe.AssertRunner{Doer: doer}
	res, err := assert.Run(context.Background(), probe.Spec{
		Type: probe.TypeHTTPAssert, Version: 1,
		Assert: &probe.AssertSpec{
			URL: srv.URL + "/ok", Timeout: time.Second,
			ExpectStatus: 200, HeaderName: "X-Env", HeaderValue: "lab",
			JSONPath: "status", JSONEquals: "up", JSONMustExist: true,
		},
	})
	if err != nil || res.Outcome != check.OutcomeHealthy {
		t.Fatalf("assert: %+v %v", res, err)
	}

	steps := &synthprobe.MultiStepRunner{Doer: doer}
	res, err = steps.Run(context.Background(), probe.Spec{
		Type: probe.TypeMultiStep, Version: 1,
		Steps: []probe.StepSpec{
			{ID: "s1", URL: srv.URL + "/ok", Timeout: time.Second, Extract: []probe.ExtractSpec{{Name: "token", Path: "token"}}},
			{ID: "s2", URL: srv.URL + "/step2", Timeout: time.Second, Assert: &probe.AssertSpec{ExpectStatus: 200, JSONPath: "ok", JSONEquals: "true"}},
		},
	})
	if err != nil || res.Outcome != check.OutcomeHealthy {
		t.Fatalf("steps: %+v %v", res, err)
	}

	res, err = steps.Run(context.Background(), probe.Spec{
		Type: probe.TypeMultiStep, Version: 1,
		Steps: []probe.StepSpec{
			{ID: "s1", URL: srv.URL + "/ok", Timeout: time.Second, Extract: []probe.ExtractSpec{{Name: "token", Path: "token"}}},
			{ID: "s2", URL: srv.URL + "/step2?t={{token}}", Timeout: time.Second},
		},
	})
	if err == nil {
		t.Fatalf("interpolated destination must be rejected, got %+v", res)
	}
}

func TestTCPDeniedDestinationNeverDials(t *testing.T) {
	t.Parallel()
	dialer := &countingDialer{}
	r := &synthprobe.TCPRunner{Dialer: dialer}
	res, err := r.Run(context.Background(), probe.Spec{
		Type: probe.TypeTCP, Version: 1,
		TCP: &probe.TCPSpec{Host: "127.0.0.1", Port: 9, Timeout: 50 * time.Millisecond},
	})
	if err != nil || res.FailureReason != check.ReasonPolicyDenied {
		t.Fatalf("policy: %+v %v", res, err)
	}
	if dialer.n != 0 {
		t.Fatalf("denied destination dialed %d times", dialer.n)
	}
}

type countingDialer struct{ n int }

func (c *countingDialer) DialContext(context.Context, string, string) (net.Conn, error) {
	c.n++
	return nil, errors.New("dial should not run")
}

type passthroughDoer struct{ client *http.Client }

func (p *passthroughDoer) Do(ctx context.Context, method, rawURL string, header http.Header, maxBody int64) (int, http.Header, []byte, check.FailureReason, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return 0, nil, nil, check.ReasonInvalidURL, nil
	}
	for k, vals := range header {
		for _, v := range vals {
			req.Header.Add(k, v)
		}
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, nil, nil, check.ReasonConnect, nil
	}
	defer resp.Body.Close()
	body, over, err := synthprobe.LimitBody(resp.Body, maxBody)
	if err != nil {
		return resp.StatusCode, resp.Header.Clone(), nil, check.ReasonConnect, nil
	}
	if over {
		return resp.StatusCode, resp.Header.Clone(), nil, check.ReasonResponseTooLarge, nil
	}
	return resp.StatusCode, resp.Header.Clone(), body, "", nil
}

func TestTCPRunnerHonorsParentDeadline(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	r := &synthprobe.TCPRunner{
		Resolve: func(ctx context.Context, host string) ([]net.IPAddr, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	start := time.Now()
	res, err := r.Run(ctx, probe.Spec{
		Type: probe.TypeTCP, Version: 1,
		TCP: &probe.TCPSpec{Host: "example.test", Port: 443, Timeout: 5 * time.Second},
	})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("runner ignored parent deadline: %s", time.Since(start))
	}
	if res.FailureReason != check.ReasonTimeout && res.FailureReason != check.ReasonDNS && res.FailureReason != check.ReasonCanceled {
		t.Fatalf("reason=%q", res.FailureReason)
	}
}

func TestDNSRunnerExpect(t *testing.T) {
	t.Parallel()
	r := &synthprobe.DNSRunner{Resolver: stubResolver{addrs: []net.IPAddr{{IP: net.ParseIP("1.2.3.4")}}}}
	res, err := r.Run(context.Background(), probe.Spec{
		Type: probe.TypeDNS, Version: 1,
		DNS: &probe.DNSSpec{Name: "example.test", QType: "A", Timeout: time.Second, Expect: "1.2.3.4"},
	})
	if err != nil || res.Outcome != check.OutcomeHealthy {
		t.Fatalf("%+v %v", res, err)
	}
	res, err = r.Run(context.Background(), probe.Spec{
		Type: probe.TypeDNS, Version: 1,
		DNS: &probe.DNSSpec{Name: "example.test", QType: "A", Timeout: time.Second, Expect: "9.9.9.9"},
	})
	if err != nil || res.FailureReason != check.ReasonAssertFailed {
		t.Fatalf("%+v %v", res, err)
	}
}

type stubResolver struct{ addrs []net.IPAddr }

func (s stubResolver) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return s.addrs, nil
}

func TestTLSRunnerExpiryFixtures(t *testing.T) {
	t.Parallel()
	now := time.Now()
	cases := []struct {
		name      string
		notBefore time.Time
		notAfter  time.Time
		warn      time.Duration
		want      check.Outcome
		reason    check.FailureReason
	}{
		{
			name:      "valid certificate",
			notBefore: now.Add(-time.Hour),
			notAfter:  now.Add(60 * 24 * time.Hour),
			warn:      30 * 24 * time.Hour,
			want:      check.OutcomeHealthy,
		},
		{
			name:      "soon-to-expire certificate",
			notBefore: now.Add(-time.Hour),
			notAfter:  now.Add(5 * 24 * time.Hour),
			warn:      30 * 24 * time.Hour,
			want:      check.OutcomeUnhealthy,
			reason:    check.ReasonTLSExpiry,
		},
		{
			name:      "expired certificate",
			notBefore: now.Add(-48 * time.Hour),
			notAfter:  now.Add(-time.Hour),
			warn:      30 * 24 * time.Hour,
			want:      check.OutcomeUnhealthy,
			reason:    check.ReasonTLSExpiry,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cert, pool := mustFixtureCert(t, tc.notBefore, tc.notAfter)
			host, port := serveTLSFixture(t, cert)
			allow, err := netpolicy.NewAllowlist(net.JoinHostPort(host, strconv.Itoa(port)))
			if err != nil {
				t.Fatal(err)
			}
			r := &synthprobe.TLSRunner{
				Allow:   allow,
				DialTLS: verifyingFixtureDialer(pool),
			}
			res, err := r.Run(context.Background(), probe.Spec{
				Type: probe.TypeTLSExpiry, Version: 1,
				TLS: &probe.TLSSpec{
					Host: host, Port: port, ServerName: host,
					WarnWithin: tc.warn, Timeout: 2 * time.Second,
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if res.Outcome != tc.want || res.FailureReason != tc.reason {
				t.Fatalf("got outcome=%s reason=%q want outcome=%s reason=%q", res.Outcome, res.FailureReason, tc.want, tc.reason)
			}
		})
	}
}

func TestHTTPAssertSemanticFailures(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Header().Set("X-Env", "lab")
			_, _ = w.Write([]byte(`{"status":"up"}`))
		case "/down":
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"down"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	assert := &synthprobe.AssertRunner{Doer: &passthroughDoer{client: srv.Client()}}
	cases := []struct {
		name string
		spec probe.AssertSpec
	}{
		{
			name: "unexpected status",
			spec: probe.AssertSpec{URL: srv.URL + "/down", Timeout: time.Second, ExpectStatus: 200},
		},
		{
			name: "http 200 mismatched status assertion",
			spec: probe.AssertSpec{URL: srv.URL + "/ok", Timeout: time.Second, ExpectStatus: 201},
		},
		{
			name: "http 200 mismatched header",
			spec: probe.AssertSpec{URL: srv.URL + "/ok", Timeout: time.Second, ExpectStatus: 200, HeaderName: "X-Env", HeaderValue: "prod"},
		},
		{
			name: "http 200 missing header",
			spec: probe.AssertSpec{URL: srv.URL + "/ok", Timeout: time.Second, ExpectStatus: 200, HeaderName: "X-Missing", HeaderValue: "lab"},
		},
		{
			name: "http 200 mismatched json",
			spec: probe.AssertSpec{URL: srv.URL + "/ok", Timeout: time.Second, ExpectStatus: 200, JSONPath: "status", JSONEquals: "down", JSONMustExist: true},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := assert.Run(context.Background(), probe.Spec{
				Type: probe.TypeHTTPAssert, Version: 1, Assert: &tc.spec,
			})
			if err != nil {
				t.Fatal(err)
			}
			if res.Outcome != check.OutcomeUnhealthy || res.FailureReason != check.ReasonAssertFailed {
				t.Fatalf("%s: %+v", tc.name, res)
			}
		})
	}

	res, err := assert.Run(context.Background(), probe.Spec{
		Type: probe.TypeHTTPAssert, Version: 1,
		Assert: &probe.AssertSpec{URL: "http://127.0.0.1:1/closed", Timeout: 200 * time.Millisecond, ExpectStatus: 200},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.FailureReason == check.ReasonAssertFailed || res.Outcome != check.OutcomeUnhealthy {
		t.Fatalf("transport failure must stay distinct from a semantic assertion: %+v", res)
	}
}

func TestMultiStepTotalDeadline(t *testing.T) {
	t.Parallel()

	t.Run("monitor timeout below 60 seconds", func(t *testing.T) {
		t.Parallel()
		doer := &captureDeadlineDoer{}
		steps := &synthprobe.MultiStepRunner{Doer: doer}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		res, err := steps.Run(ctx, probe.Spec{
			Type: probe.TypeMultiStep, Version: 1,
			Steps: []probe.StepSpec{{ID: "s1", URL: "https://example.test/ok", Timeout: 10 * time.Second}},
		})
		if err != nil || res.Outcome != check.OutcomeHealthy {
			t.Fatalf("deadline capture: %+v %v", res, err)
		}
		if doer.remain <= 0 || doer.remain > 2*time.Second+250*time.Millisecond {
			t.Fatalf("step deadline %s exceeds monitor timeout", doer.remain)
		}
	})

	t.Run("caps at 60 seconds without a parent deadline", func(t *testing.T) {
		t.Parallel()
		doer := &captureDeadlineDoer{}
		steps := &synthprobe.MultiStepRunner{Doer: doer}
		res, err := steps.Run(context.Background(), probe.Spec{
			Type: probe.TypeMultiStep, Version: 1,
			Steps: []probe.StepSpec{{ID: "s1", URL: "https://example.test/ok", Timeout: 60 * time.Second}},
		})
		if err != nil || res.Outcome != check.OutcomeHealthy {
			t.Fatalf("60s cap: %+v %v", res, err)
		}
		if doer.remain <= 50*time.Second || doer.remain > 60*time.Second+250*time.Millisecond {
			t.Fatalf("step deadline %s is not the 60s total cap", doer.remain)
		}
	})

	t.Run("parent deadline above 60 seconds stays at 60 seconds", func(t *testing.T) {
		t.Parallel()
		doer := &captureDeadlineDoer{}
		steps := &synthprobe.MultiStepRunner{Doer: doer}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		res, err := steps.Run(ctx, probe.Spec{
			Type: probe.TypeMultiStep, Version: 1,
			Steps: []probe.StepSpec{{ID: "s1", URL: "https://example.test/ok", Timeout: 60 * time.Second}},
		})
		if err != nil || res.Outcome != check.OutcomeHealthy {
			t.Fatalf("parent above cap: %+v %v", res, err)
		}
		if doer.remain <= 50*time.Second || doer.remain > 60*time.Second+250*time.Millisecond {
			t.Fatalf("step deadline %s ignored the 60s cap", doer.remain)
		}
	})

	t.Run("hanging step stops at the monitor timeout", func(t *testing.T) {
		t.Parallel()
		steps := &synthprobe.MultiStepRunner{Doer: hangDoer{}}
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		start := time.Now()
		res, err := steps.Run(ctx, probe.Spec{
			Type: probe.TypeMultiStep, Version: 1,
			Steps: []probe.StepSpec{
				{ID: "s1", URL: "https://example.test/ok", Timeout: 10 * time.Second},
				{ID: "s2", URL: "https://example.test/step2", Timeout: 10 * time.Second},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if time.Since(start) > 2*time.Second {
			t.Fatalf("multi-step ignored the monitor timeout: %s", time.Since(start))
		}
		if res.FailureReason != check.ReasonTimeout {
			t.Fatalf("reason=%q", res.FailureReason)
		}
	})
}

func TestMultiStepDeniedDestinationNeverDials(t *testing.T) {
	t.Parallel()

	t.Run("first destination denied", func(t *testing.T) {
		t.Parallel()
		dialer := &countingHTTPDialer{}
		steps := &synthprobe.MultiStepRunner{Doer: &synthprobe.PolicyHTTPDoer{Dial: dialer.DialContext}}
		res, err := steps.Run(context.Background(), probe.Spec{
			Type: probe.TypeMultiStep, Version: 1,
			Steps: []probe.StepSpec{{ID: "s1", URL: "http://127.0.0.1:9/", Timeout: time.Second}},
		})
		if err != nil || res.FailureReason != check.ReasonPolicyDenied {
			t.Fatalf("first denied: %+v %v", res, err)
		}
		if dialer.calls() != 0 {
			t.Fatalf("denied first destination dialed %d times", dialer.calls())
		}
	})

	t.Run("later destination denied", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"ok":true}`))
		}))
		defer srv.Close()
		host, portStr, err := net.SplitHostPort(srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		allow, err := netpolicy.NewAllowlist(net.JoinHostPort(host, portStr))
		if err != nil {
			t.Fatal(err)
		}
		dialer := &countingHTTPDialer{}
		steps := &synthprobe.MultiStepRunner{Doer: &synthprobe.PolicyHTTPDoer{
			Allow: allow,
			Dial:  dialer.DialContext,
		}}
		res, err := steps.Run(context.Background(), probe.Spec{
			Type: probe.TypeMultiStep, Version: 1,
			Steps: []probe.StepSpec{
				{ID: "s1", URL: srv.URL + "/ok", Timeout: time.Second, Assert: &probe.AssertSpec{ExpectStatus: 200}},
				{ID: "s2", URL: "http://169.254.169.254/latest/meta-data/", Timeout: time.Second},
			},
		})
		if err != nil || res.FailureReason != check.ReasonPolicyDenied {
			t.Fatalf("later denied: %+v %v", res, err)
		}
		if dialer.calls() != 1 {
			t.Fatalf("denied later destination produced %d dials, want 1 for the allowed first step", dialer.calls())
		}
	})
}

type captureDeadlineDoer struct{ remain time.Duration }

func (c *captureDeadlineDoer) Do(ctx context.Context, _, _ string, _ http.Header, _ int64) (int, http.Header, []byte, check.FailureReason, error) {
	if deadline, ok := ctx.Deadline(); ok {
		c.remain = time.Until(deadline)
	}
	return http.StatusOK, make(http.Header), []byte(`{}`), "", nil
}

type hangDoer struct{}

func (hangDoer) Do(ctx context.Context, _, _ string, _ http.Header, _ int64) (int, http.Header, []byte, check.FailureReason, error) {
	<-ctx.Done()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return 0, nil, nil, check.ReasonTimeout, nil
	}
	return 0, nil, nil, check.ReasonCanceled, nil
}

type countingHTTPDialer struct {
	mu sync.Mutex
	n  int
}

func (c *countingHTTPDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	var d net.Dialer
	return d.DialContext(ctx, network, address)
}

func (c *countingHTTPDialer) calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

func mustFixtureCert(t *testing.T, notBefore, notAfter time.Time) (tls.Certificate, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "heimdall-fixture"},
		NotBefore:    notBefore,
		NotAfter:     notAfter,
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: parsed}, pool
}

func serveTLSFixture(t *testing.T, cert tls.Certificate) (string, int) {
	t.Helper()
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				tlsConn, ok := c.(*tls.Conn)
				if !ok {
					return
				}
				_ = tlsConn.Handshake()
			}(conn)
		}
	}()
	host, portStr, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}
	return host, port
}

func verifyingFixtureDialer(pool *x509.CertPool) func(context.Context, string, string, *tls.Config) (*tls.Conn, error) {
	return func(ctx context.Context, network, addr string, cfg *tls.Config) (*tls.Conn, error) {
		var d net.Dialer
		raw, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		verified := cfg.Clone()
		if verified == nil {
			verified = &tls.Config{}
		}
		verified.RootCAs = pool
		verified.InsecureSkipVerify = false
		conn := tls.Client(raw, verified)
		if err := conn.HandshakeContext(ctx); err != nil {
			_ = raw.Close()
			return nil, err
		}
		return conn, nil
	}
}
