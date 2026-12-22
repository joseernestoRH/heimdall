package synthprobe_test

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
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
