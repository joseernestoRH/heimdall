package runtime

import (
	"context"
	"crypto/x509"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/domain/check"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

func TestToResultMapsProbeOutcome(t *testing.T) {
	t.Parallel()
	code := 503
	got, err := ToResult("job-1", "fence-1", check.Unhealthy(check.ReasonHTTP5xx, &code, 1500*time.Millisecond, time.Now()))
	if err != nil {
		t.Fatal(err)
	}
	if got.GetReason() != "http_5xx" || got.GetStatusCode() != 503 || got.GetDurationMs() != 1500 {
		t.Fatalf("result = %+v", got)
	}
	healthy, err := ToResult("job-1", "fence-1", check.Healthy(200, 5*time.Millisecond, time.Now()))
	if err != nil || healthy.GetReason() != "" || healthy.GetStatusCode() != 200 {
		t.Fatalf("healthy = %+v %v", healthy, err)
	}
	if _, err := ToResult("job-1", "fence-1", check.Result{Outcome: check.OutcomeUnknown, FailureReason: check.ReasonAgentOffline}); err == nil {
		t.Fatal("server-only reason must not be sent")
	}
}

func TestPendingCapsUnacknowledgedResults(t *testing.T) {
	t.Parallel()
	p := NewPending()
	for i := 0; i < MaxPendingResults; i++ {
		if err := p.Add(context.Background(), &agentv1.Result{Id: string(rune('a' + i)), Fence: "f"}); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if err := p.Add(ctx, &agentv1.Result{Id: "overflow", Fence: "f"}); err == nil {
		t.Fatal("expected the buffer to block")
	}
	p.Ack("a")
	if err := p.Add(context.Background(), &agentv1.Result{Id: "next", Fence: "f"}); err != nil {
		t.Fatal(err)
	}
	if p.Len() != MaxPendingResults {
		t.Fatalf("len = %d", p.Len())
	}
}

func TestParseConfigFlagsOverrideEnv(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tokenPath := filepath.Join(dir, "token")
	if err := os.WriteFile(tokenPath, []byte("one-time-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseConfig([]string{
		"-server", "agent-api:443",
		"-identity-dir", dir,
		"-policy", filepath.Join(dir, "policy.json"),
		"-ca-file", filepath.Join(dir, "ca.crt"),
		"-token-file", tokenPath,
		"-renew-threshold", "0.5",
	}, func(string) string { return "ignored" })
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server != "agent-api:443" || cfg.Token != "one-time-token" || cfg.RenewThreshold != 0.5 {
		t.Fatalf("cfg = %+v", cfg)
	}
	if cfg.CAFile == "" || cfg.IdentityDir != dir {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestParseConfigRequiresTrustBundle(t *testing.T) {
	t.Parallel()
	_, err := ParseConfig(nil, func(string) string { return "" })
	if err == nil {
		t.Fatal("expected missing CA file")
	}
}

func TestClientTLSVerifiesServer(t *testing.T) {
	t.Parallel()
	pool := x509.NewCertPool()
	cfg, err := ClientTLS("agent-api", pool, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InsecureSkipVerify || cfg.MinVersion != tlsVersion12() || cfg.ServerName != "agent-api" || cfg.RootCAs != pool {
		t.Fatalf("tls = %+v", cfg)
	}
	if _, err := ClientTLS("", pool, nil); err == nil {
		t.Fatal("expected server name")
	}
	if _, err := ClientTLS("agent-api", nil, nil); err == nil {
		t.Fatal("expected roots")
	}
}

func tlsVersion12() uint16 { return 0x0303 }

type scriptStream struct {
	ctx  context.Context
	mu   sync.Mutex
	sent []*agentv1.AgentFrame
	jobs []*agentv1.Job
	i    int
	done chan struct{}
	once sync.Once
}

func (s *scriptStream) Send(frame *agentv1.AgentFrame) error {
	s.mu.Lock()
	s.sent = append(s.sent, frame)
	hasResult := frame.GetResult() != nil
	s.mu.Unlock()
	if hasResult {
		s.once.Do(func() { close(s.done) })
	}
	return nil
}

func (s *scriptStream) Recv() (*agentv1.ServerFrame, error) {
	if s.i < len(s.jobs) {
		job := s.jobs[s.i]
		s.i++
		return &agentv1.ServerFrame{Value: &agentv1.ServerFrame_Job{Job: job}}, nil
	}
	select {
	case <-s.done:
		return nil, io.EOF
	case <-s.ctx.Done():
		return nil, s.ctx.Err()
	}
}

type recordChecker struct {
	mu     sync.Mutex
	alias  string
	calls  int
	result check.Result
}

func (c *recordChecker) Check(_ context.Context, alias string, _ time.Duration) check.Result {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	c.alias = alias
	return c.result
}

func TestSessionMapsCheckAndSkipsURLAlias(t *testing.T) {
	t.Parallel()
	code := 503
	checker := &recordChecker{result: check.Unhealthy(check.ReasonHTTP5xx, &code, 20*time.Millisecond, time.Now())}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	stream := &scriptStream{
		ctx:  ctx,
		done: make(chan struct{}),
		jobs: []*agentv1.Job{
			{
				Id: "job-1", Fence: "fence-1", Alias: "billing_api",
				TimeoutSeconds: 5, DeadlineUnixMs: time.Now().Add(time.Minute).UnixMilli(),
			},
			{
				Id: "job-2", Fence: "fence-2", Alias: "http://10.1.0.5/secret",
				TimeoutSeconds: 5, DeadlineUnixMs: time.Now().Add(time.Minute).UnixMilli(),
			},
		},
	}
	if _, err := ServeSession(ctx, ctx, stream, checker, NewPending(), Options{Heartbeat: time.Hour}); err != nil && ctx.Err() == nil {
		t.Fatal(err)
	}
	checker.mu.Lock()
	calls, alias := checker.calls, checker.alias
	checker.mu.Unlock()
	if calls != 1 || alias != "billing_api" {
		t.Fatalf("calls=%d alias=%q", calls, alias)
	}
	var saw5xx, sawDenied bool
	stream.mu.Lock()
	defer stream.mu.Unlock()
	for _, frame := range stream.sent {
		res := frame.GetResult()
		if res == nil {
			continue
		}
		switch res.GetId() {
		case "job-1":
			if res.GetReason() != "http_5xx" || res.GetStatusCode() != 503 || res.GetFence() != "fence-1" {
				t.Fatalf("result = %+v", res)
			}
			saw5xx = true
		case "job-2":
			if res.GetReason() != string(check.ReasonPolicyDenied) || res.GetStatusCode() != 0 {
				t.Fatalf("denied result = %+v", res)
			}
			sawDenied = true
		}
	}
	if !saw5xx || !sawDenied {
		t.Fatalf("saw5xx=%v sawDenied=%v frames=%d", saw5xx, sawDenied, len(stream.sent))
	}
}
