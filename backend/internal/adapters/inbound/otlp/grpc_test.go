package otlp_test

import (
	"context"
	"net"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

type grpcIngestLab struct {
	creds  *usecases.IngestCredentialService
	store  *memory.TelemetryRepository
	ingest *usecases.TelemetryIngest
	client coltrace.TraceServiceClient
}

func startGRPCIngest(t *testing.T, limits usecases.IngestLimits, maxRecv int) *grpcIngestLab {
	t.Helper()
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	if limits.MaxRecords > 0 || limits.Burst > 0 || limits.MaxPayloadBytes > 0 {
		ingest = ingest.WithLimits(limits)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	opts := []grpc.ServerOption{}
	if maxRecv > 0 {
		opts = append(opts, grpc.MaxRecvMsgSize(maxRecv))
	}
	server := grpc.NewServer(opts...)
	otlp.RegisterGRPC(server, ingest)
	go server.Serve(lis)
	t.Cleanup(server.Stop)

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return &grpcIngestLab{creds: creds, store: store, ingest: ingest, client: coltrace.NewTraceServiceClient(conn)}
}

func checkoutTrace(spanCount int, name string) *coltrace.ExportTraceServiceRequest {
	if spanCount < 1 {
		spanCount = 1
	}
	if name == "" {
		name = "GET /checkout"
	}
	spans := make([]*tracev1.Span, 0, spanCount)
	now := uint64(time.Now().UnixNano())
	for i := 0; i < spanCount; i++ {
		spanID := bytes8(0xbb)
		spanID[7] = byte(i + 1)
		spans = append(spans, &tracev1.Span{
			TraceId: bytes16(0xaa), SpanId: spanID, Name: name,
			StartTimeUnixNano: now, EndTimeUnixNano: now + 5_000_000,
		})
	}
	return &coltrace.ExportTraceServiceRequest{ResourceSpans: []*tracev1.ResourceSpans{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{{
			Key: "service.name", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "checkout"}},
		}}},
		ScopeSpans: []*tracev1.ScopeSpans{{Spans: spans}},
	}}}
}

func grpcCode(err error) codes.Code {
	if err == nil {
		return codes.OK
	}
	st, ok := status.FromError(err)
	if !ok {
		return codes.Unknown
	}
	return st.Code()
}

func defaultLabLimits() usecases.IngestLimits {
	return usecases.IngestLimits{
		MaxPayloadBytes: 4 << 20, MaxRecords: 10_000, RateRPS: 50, Burst: 100, InFlight: 32,
		Queue: 1000, Retries: 3, RetryElapsed: 15 * time.Second, MaxSeries: 10_000,
	}
}

func TestOTLPGRPCAcceptsAuthenticatedTraceAndRejectsMissingCredential(t *testing.T) {
	creds := usecases.NewIngestCredentialService(memory.NewIngestCredentialRepository(), clock.System{}, idgen.UUID{})
	issued, err := creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	store := memory.NewTelemetryRepository()
	ingest := usecases.NewTelemetryIngest(creds, store)
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := grpc.NewServer()
	otlp.RegisterGRPC(server, ingest)
	go server.Serve(lis)
	defer server.Stop()

	conn, err := grpc.NewClient(lis.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	client := coltrace.NewTraceServiceClient(conn)
	req := &coltrace.ExportTraceServiceRequest{ResourceSpans: []*tracev1.ResourceSpans{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{{
			Key: "service.name", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "checkout"}},
		}}},
		ScopeSpans: []*tracev1.ScopeSpans{{Spans: []*tracev1.Span{{
			TraceId: bytes16(0xaa), SpanId: bytes8(0xbb), Name: "GET /checkout",
			StartTimeUnixNano: uint64(time.Now().UnixNano()), EndTimeUnixNano: uint64(time.Now().UnixNano() + 5_000_000),
		}}}},
	}}}
	if _, err := client.Export(context.Background(), req); err == nil {
		t.Fatal("missing credential must fail")
	}
	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	if _, err := client.Export(ctx, req); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(got.Spans) != 1 {
		t.Fatalf("trace=%#v err=%v", got, err)
	}
}

func TestOTLPGRPCRejectsMissingInvalidAndRevokedCredentialsAndStoresNothing(t *testing.T) {
	lab := startGRPCIngest(t, defaultLabLimits(), 4<<20)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	revoked, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "revoked"})
	if err != nil {
		t.Fatal(err)
	}
	if err := lab.creds.Revoke(context.Background(), "owner-a", revoked.Credential.ID); err != nil {
		t.Fatal(err)
	}
	req := checkoutTrace(1, "")
	cases := []struct {
		name  string
		token string
	}{
		{name: "missing", token: ""},
		{name: "invalid", token: "not-a-valid-ingest-token"},
		{name: "revoked", token: revoked.Token},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			if tc.token != "" {
				ctx = metadata.NewOutgoingContext(ctx, metadata.Pairs("authorization", "Bearer "+tc.token, "x-heimdall-owner-id", "owner-a"))
			}
			_, err := lab.client.Export(ctx, req)
			if grpcCode(err) != codes.Unauthenticated {
				t.Fatalf("code=%s err=%v", grpcCode(err), err)
			}
			if _, err := lab.store.GetTrace(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
				t.Fatal("unauthenticated ingest stored a trace")
			}
		})
	}
	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	if _, err := lab.client.Export(ctx, req); err != nil {
		t.Fatal(err)
	}
}

func TestOTLPGRPCUnauthenticatedOversizedRequestDoesNotPersistOrConsumeQuota(t *testing.T) {
	limits := defaultLabLimits()
	limits.Burst = 1
	limits.RateRPS = 0.0001
	lab := startGRPCIngest(t, limits, 512)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	oversize := checkoutTrace(1, strings.Repeat("x", 2048))
	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-heimdall-owner-id", "owner-a"))
	if _, err := lab.client.Export(ctx, oversize); err == nil {
		t.Fatal("unauthenticated oversized gRPC request must fail")
	}
	if _, err := lab.store.GetTrace(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("unauthenticated oversized ingest stored a trace")
	}
	auth := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	if _, err := lab.client.Export(auth, checkoutTrace(1, "")); err != nil {
		t.Fatalf("tenant quota changed by unauthenticated oversized request: %v", err)
	}
}

func TestOTLPGRPCUnauthenticatedRecordOverflowReturnsUnauthorizedAndLeavesQuota(t *testing.T) {
	limits := defaultLabLimits()
	limits.MaxRecords = 1
	limits.Burst = 1
	limits.RateRPS = 0.0001
	lab := startGRPCIngest(t, limits, 4<<20)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("x-heimdall-owner-id", "owner-a"))
	_, err = lab.client.Export(ctx, checkoutTrace(2, ""))
	if grpcCode(err) != codes.Unauthenticated {
		t.Fatalf("code=%s err=%v", grpcCode(err), err)
	}
	if _, err := lab.store.GetTrace(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("unauthenticated record overflow stored a trace")
	}
	auth := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	if _, err := lab.client.Export(auth, checkoutTrace(1, "")); err != nil {
		t.Fatalf("tenant quota changed by unauthenticated overflow: %v", err)
	}
}

func TestOTLPGRPCAuthenticatedRecordOverflowRejectedAfterCredentialCheck(t *testing.T) {
	limits := defaultLabLimits()
	limits.MaxRecords = 1
	lab := startGRPCIngest(t, limits, 4<<20)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	_, err = lab.client.Export(ctx, checkoutTrace(2, ""))
	if grpcCode(err) != codes.ResourceExhausted {
		t.Fatalf("code=%s err=%v", grpcCode(err), err)
	}
	if _, err := lab.store.GetTrace(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("authenticated record overflow stored a trace")
	}
	if lab.ingest.Snapshot().Rejected == 0 {
		t.Fatal("authenticated record overflow did not count a rejection")
	}
}

func TestOTLPGRPCTwoOwnersWithCheckoutStayIsolated(t *testing.T) {
	lab := startGRPCIngest(t, defaultLabLimits(), 4<<20)
	ownerA, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "a"})
	if err != nil {
		t.Fatal(err)
	}
	ownerB, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-b", Name: "b"})
	if err != nil {
		t.Fatal(err)
	}
	reqA := checkoutTrace(1, "")
	reqB := checkoutTrace(1, "")
	reqB.ResourceSpans[0].ScopeSpans[0].Spans[0].TraceId = bytes16(0xcc)
	ctxA := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+ownerA.Token))
	ctxB := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+ownerB.Token, "x-heimdall-owner-id", "owner-a"))
	if _, err := lab.client.Export(ctxA, reqA); err != nil {
		t.Fatal(err)
	}
	if _, err := lab.client.Export(ctxB, reqB); grpcCode(err) != codes.PermissionDenied {
		t.Fatalf("spoof code=%s err=%v", grpcCode(err), err)
	}
	if _, err := lab.client.Export(metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+ownerB.Token)), reqB); err != nil {
		t.Fatal(err)
	}
	gotA, err := lab.store.GetTrace(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(gotA.Spans) != 1 || gotA.Spans[0].OwnerID != "owner-a" {
		t.Fatalf("owner-a trace=%#v err=%v", gotA, err)
	}
	if _, err := lab.store.GetTrace(context.Background(), "owner-b", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil {
		t.Fatal("owner-b read owner-a checkout trace")
	}
	gotB, err := lab.store.GetTrace(context.Background(), "owner-b", "cccccccccccccccccccccccccccccccc", 10)
	if err != nil || len(gotB.Spans) != 1 || gotB.Spans[0].OwnerID != "owner-b" {
		t.Fatalf("owner-b trace=%#v err=%v", gotB, err)
	}
	if _, err := lab.store.GetTrace(context.Background(), "owner-a", "cccccccccccccccccccccccccccccccc", 10); err == nil {
		t.Fatal("owner-a read owner-b checkout trace")
	}
}

func bytes16(b byte) []byte {
	out := make([]byte, 16)
	for i := range out {
		out[i] = b
	}
	return out
}

func bytes8(b byte) []byte {
	out := make([]byte, 8)
	for i := range out {
		out[i] = b
	}
	return out
}
