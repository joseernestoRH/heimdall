package grpcagent

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"math/big"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/agentpki"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/monitor"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

type wallClock struct{}

func (wallClock) Now() time.Time { return time.Now().UTC() }

type leafIssuer struct {
	mu   sync.Mutex
	leaf []byte
}

func (i *leafIssuer) Issue(context.Context, string, string, []byte, time.Time) ([]byte, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]byte(nil), i.leaf...), nil
}

func TestTLSPolicy(t *testing.T) {
	t.Parallel()
	if OptionalClientAuth() != tls.VerifyClientCertIfGiven {
		t.Fatal(OptionalClientAuth())
	}
	if MutualTLSClientAuth() != tls.RequireAndVerifyClientCert {
		t.Fatal(MutualTLSClientAuth())
	}
	base := &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{{1}}}},
		ClientCAs:    x509.NewCertPool(),
		ClientAuth:   tls.NoClientCert,
		MinVersion:   tls.VersionTLS10,
	}
	got, err := normalizeServerTLS(base)
	if err != nil {
		t.Fatal(err)
	}
	if got.ClientAuth != tls.VerifyClientCertIfGiven || got.MinVersion != tls.VersionTLS12 {
		t.Fatalf("auth=%v min=%x", got.ClientAuth, got.MinVersion)
	}
	base.ClientAuth = tls.RequireAndVerifyClientCert
	got, err = normalizeServerTLS(base)
	if err != nil || got.ClientAuth != tls.RequireAndVerifyClientCert {
		t.Fatalf("mutual auth=%v err=%v", got.ClientAuth, err)
	}
	if _, err := methodPeerInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: agentv1.Agents_Enroll_FullMethodName}, func(context.Context, any) (any, error) {
		return "ok", nil
	}); err != nil {
		t.Fatal(err)
	}
	_, err = methodPeerInterceptor(context.Background(), nil, &grpc.UnaryServerInfo{FullMethod: agentv1.Agents_RenewCertificate_FullMethodName}, func(context.Context, any) (any, error) {
		return "ok", nil
	})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("renew without peer = %v", err)
	}
}

func TestEnrollAndRenew(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := memory.NewAgentStore(memory.NewMonitorRepository(), memory.NewCheckRepository())
	st, err := agent.NewState("acme", "edge", "edge", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Create(ctx, st); err != nil {
		t.Fatal(err)
	}
	token := "grant-token"
	if err := store.PutGrant(ctx, ports.EnrollmentGrant{
		OwnerID: st.Owner, AgentID: st.ID, Hash: agent.HashGrant(token), ExpiresAt: time.Now().Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	leaf := selfSignedLeaf(t)
	issuer := &leafIssuer{leaf: leaf.Raw}
	clk := wallClock{}
	srv := New(Deps{
		Enroll: agents.NewEnroll(store, store, issuer, clk),
		Renew:  agents.NewRenew(store, issuer, clk),
		Accept: agents.NewAcceptResult(store, store, store, clk),
		Agents: store, Jobs: store, Sess: store, Clock: clk,
	})
	out, err := srv.Enroll(ctx, &agentv1.Enrollment{Grant: token, CsrDer: []byte{0x30, 0x00}})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.GetLeafDer()) == 0 {
		t.Fatal("empty leaf")
	}
	got, err := store.Get(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	if got.Current != agent.FingerprintSHA256(leaf.Raw) || got.GrantHash != "" {
		t.Fatalf("state current=%q grant=%q", got.Current, got.GrantHash)
	}
	_, err = srv.Enroll(ctx, &agentv1.Enrollment{Grant: token, CsrDer: []byte{0x30, 0x00}})
	if status.Code(err) != codes.PermissionDenied {
		t.Fatalf("replay enroll = %v", err)
	}

	peerCert := issueClient(t, "acme", "edge")
	current := got
	current.Current = agent.FingerprintSHA256(peerCert.Raw)
	current.Expires = peerCert.NotAfter
	if err := store.Update(ctx, current, current.Revision); err != nil {
		t.Fatal(err)
	}
	renewLeaf := selfSignedLeaf(t)
	issuer.mu.Lock()
	issuer.leaf = renewLeaf.Raw
	issuer.mu.Unlock()
	renewed, err := srv.RenewCertificate(peerContext(context.Background(), peerCert), &agentv1.Renewal{CsrDer: []byte{0x30, 0x00}})
	if err != nil {
		t.Fatal(err)
	}
	if len(renewed.GetLeafDer()) == 0 {
		t.Fatal("empty renewal")
	}
	after, err := store.Get(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	if after.Current != agent.FingerprintSHA256(renewLeaf.Raw) {
		t.Fatalf("renewed fingerprint = %s", after.Current)
	}
	_, err = srv.RenewCertificate(context.Background(), &agentv1.Renewal{CsrDer: []byte{0x30}})
	if status.Code(err) != codes.Unauthenticated {
		t.Fatalf("renew without peer = %v", err)
	}
}

func TestConnectDeliversAliasAndReceipt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peerCert := issueClient(t, "acme", "edge")
	owner, id, err := agentpki.Principal(peerCert)
	if err != nil {
		t.Fatal(err)
	}
	monitors := memory.NewMonitorRepository()
	checks := memory.NewCheckRepository()
	store := memory.NewAgentStore(monitors, checks)
	now := time.Now().UTC()
	st, err := agent.NewState(owner, id, "edge", now)
	if err != nil {
		t.Fatal(err)
	}
	st.Current = agent.FingerprintSHA256(peerCert.Raw)
	st.Expires = peerCert.NotAfter
	if err := store.Create(ctx, st); err != nil {
		t.Fatal(err)
	}
	due := now.Add(time.Second)
	m, err := monitor.NewMonitor(monitor.NewMonitorInput{
		ID: "mon-1", OwnerID: owner, Name: "billing",
		Execution: monitor.ExecutionPrivateAgent, AgentID: id, Alias: "billing_api",
		Interval: 30 * time.Second, Timeout: 5 * time.Second, Enabled: true,
		NextCheckAt: due, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := monitors.Create(ctx, m); err != nil {
		t.Fatal(err)
	}
	if _, err := store.DispatchPrivate(ctx, ports.DispatchPrivateInput{
		Monitor: m, ScheduledAt: m.NextCheckAt, NextDue: m.NextCheckAt.Add(m.Interval),
		JobID: "job-1", Deadline: now.Add(time.Minute), ExpectedVersion: m.Version,
	}); err != nil {
		t.Fatal(err)
	}
	clk := wallClock{}
	srv := New(Deps{
		Enroll: agents.NewEnroll(store, store, &leafIssuer{}, clk),
		Renew:  agents.NewRenew(store, &leafIssuer{}, clk),
		Accept: agents.NewAcceptResult(store, store, store, clk),
		Agents: store, Jobs: store, Sess: store, Clock: clk,
	})
	streamCtx, cancel := context.WithCancel(peerContext(context.Background(), peerCert))
	defer cancel()
	stream := &chanStream{ctx: streamCtx, in: make(chan *agentv1.AgentFrame)}
	done := make(chan error, 1)
	go func() { done <- srv.Connect(stream) }()

	stream.in <- &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Heartbeat{Heartbeat: &agentv1.Heartbeat{Capacity: 1}}}
	job := waitJob(t, stream)
	if job.GetAlias() != "billing_api" || job.GetFence() == "" || strings.Contains(job.String(), "://") {
		t.Fatalf("job = %+v", job)
	}
	stream.in <- &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Result{Result: &agentv1.Result{
		Id: job.GetId(), Fence: job.GetFence(), StatusCode: 200, DurationMs: 5,
	}}}
	receipt := waitReceipt(t, stream)
	if !receipt.GetAccepted() || receipt.GetId() != job.GetId() {
		t.Fatalf("receipt = %+v", receipt)
	}
	close(stream.in)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("connect did not finish")
	}
	if _, ok := store.GetSession(ctx, st.Key); ok {
		t.Fatal("session still registered")
	}
}

func TestConnectRevokeUnregisters(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	peerCert := issueClient(t, "acme", "edge")
	owner, id, err := agentpki.Principal(peerCert)
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewAgentStore(memory.NewMonitorRepository(), memory.NewCheckRepository())
	now := time.Now().UTC()
	st, err := agent.NewState(owner, id, "edge", now)
	if err != nil {
		t.Fatal(err)
	}
	st.Current = agent.FingerprintSHA256(peerCert.Raw)
	st.Expires = peerCert.NotAfter
	if err := store.Create(ctx, st); err != nil {
		t.Fatal(err)
	}
	clk := wallClock{}
	srv := New(Deps{
		Agents: store, Jobs: store, Sess: store, Clock: clk,
		Accept: agents.NewAcceptResult(store, store, store, clk),
	})
	streamCtx, cancel := context.WithCancel(peerContext(context.Background(), peerCert))
	defer cancel()
	stream := &chanStream{ctx: streamCtx, in: make(chan *agentv1.AgentFrame)}
	done := make(chan error, 1)
	go func() { done <- srv.Connect(stream) }()
	stream.in <- &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Heartbeat{Heartbeat: &agentv1.Heartbeat{Capacity: 1}}}
	waitHeartbeat(t, store, st.Key)
	current, err := store.Get(ctx, st.Key)
	if err != nil {
		t.Fatal(err)
	}
	current.Revoke()
	if err := store.Update(ctx, current, current.Revision); err != nil {
		t.Fatal(err)
	}
	stream.in <- &agentv1.AgentFrame{Value: &agentv1.AgentFrame_Heartbeat{Heartbeat: &agentv1.Heartbeat{Capacity: 1}}}
	select {
	case err := <-done:
		if status.Code(err) != codes.PermissionDenied {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("revoke did not close the stream")
	}
	if _, ok := store.GetSession(ctx, st.Key); ok {
		t.Fatal("revoked session still registered")
	}
}

type chanStream struct {
	ctx  context.Context
	in   chan *agentv1.AgentFrame
	mu   sync.Mutex
	sent []*agentv1.ServerFrame
}

func (s *chanStream) Context() context.Context { return s.ctx }
func (s *chanStream) Send(frame *agentv1.ServerFrame) error {
	s.mu.Lock()
	s.sent = append(s.sent, frame)
	s.mu.Unlock()
	return nil
}
func (s *chanStream) Recv() (*agentv1.AgentFrame, error) {
	select {
	case <-s.ctx.Done():
		return nil, io.EOF
	case frame, ok := <-s.in:
		if !ok {
			return nil, io.EOF
		}
		return frame, nil
	}
}
func (s *chanStream) SetHeader(metadata.MD) error  { return nil }
func (s *chanStream) SendHeader(metadata.MD) error { return nil }
func (s *chanStream) SetTrailer(metadata.MD)       {}
func (s *chanStream) SendMsg(any) error            { return nil }
func (s *chanStream) RecvMsg(any) error            { return nil }

func (s *chanStream) snapshot() []*agentv1.ServerFrame {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*agentv1.ServerFrame, len(s.sent))
	copy(out, s.sent)
	return out
}

func waitJob(t *testing.T, stream *chanStream) *agentv1.Job {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, frame := range stream.snapshot() {
			if job := frame.GetJob(); job != nil {
				return job
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for job")
	return nil
}

func waitReceipt(t *testing.T, stream *chanStream) *agentv1.Receipt {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		for _, frame := range stream.snapshot() {
			if receipt := frame.GetReceipt(); receipt != nil {
				return receipt
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for receipt")
	return nil
}

func waitHeartbeat(t *testing.T, store *memory.AgentStore, key agent.Key) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if sess, ok := store.GetSession(context.Background(), key); ok && !sess.LastBeat.IsZero() && sess.Capacity == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for heartbeat")
}

func peerContext(ctx context.Context, cert *x509.Certificate) context.Context {
	state := tls.ConnectionState{
		PeerCertificates: []*x509.Certificate{cert},
		VerifiedChains:   [][]*x509.Certificate{{cert}},
	}
	return peer.NewContext(ctx, &peer.Peer{AuthInfo: credentials.TLSInfo{State: state}})
}

func selfSignedLeaf(t *testing.T) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(7),
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func issueClient(t *testing.T, owner, agentID string) *x509.Certificate {
	t.Helper()
	uri := &url.URL{
		Scheme: "heimdall",
		Host:   "agent",
		Path:   "/" + base64.RawURLEncoding.EncodeToString([]byte(owner)) + "/" + base64.RawURLEncoding.EncodeToString([]byte(agentID)),
	}
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber: big.NewInt(2), NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true, URIs: []*url.URL{uri},
	}
	der, err := x509.CreateCertificate(rand.Reader, leafTmpl, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}
