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

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonv1 "go.opentelemetry.io/proto/otlp/common/v1"
	logsv1 "go.opentelemetry.io/proto/otlp/logs/v1"
	metricsv1 "go.opentelemetry.io/proto/otlp/metrics/v1"
	resourcev1 "go.opentelemetry.io/proto/otlp/resource/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"

	otlp "github.com/joseernestoRH/heimdall/backend/internal/adapters/inbound/otlp"
	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/memory"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/apm"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/clock"
	"github.com/joseernestoRH/heimdall/backend/internal/platform/idgen"
)

type grpcIngestLab struct {
	creds   *usecases.IngestCredentialService
	store   *memory.TelemetryRepository
	ingest  *usecases.TelemetryIngest
	client  coltrace.TraceServiceClient
	metrics colmetrics.MetricsServiceClient
	conn    *grpc.ClientConn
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
	return &grpcIngestLab{creds: creds, store: store, ingest: ingest, client: coltrace.NewTraceServiceClient(conn), metrics: colmetrics.NewMetricsServiceClient(conn), conn: conn}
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

func checkoutMetrics(traceID []byte, points ...*metricsv1.NumberDataPoint) *colmetrics.ExportMetricsServiceRequest {
	return &colmetrics.ExportMetricsServiceRequest{ResourceMetrics: []*metricsv1.ResourceMetrics{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{{
			Key: "service.name", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "checkout"}},
		}}},
		ScopeMetrics: []*metricsv1.ScopeMetrics{{Metrics: []*metricsv1.Metric{{
			Name: "http.server.duration",
			Data: &metricsv1.Metric_Gauge{Gauge: &metricsv1.Gauge{DataPoints: points}},
		}}}},
	}}}
}

func metricPoint(value float64, ts uint64, route, traceID string) *metricsv1.NumberDataPoint {
	attrs := []*commonv1.KeyValue{{
		Key: "http.route", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: route}},
	}}
	if traceID != "" {
		attrs = append(attrs, &commonv1.KeyValue{
			Key: "trace.id", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: traceID}},
		})
	}
	return &metricsv1.NumberDataPoint{
		Attributes: attrs, TimeUnixNano: ts,
		Value: &metricsv1.NumberDataPoint_AsDouble{AsDouble: value},
	}
}

func TestOTLPGRPCRoundTripsTwoMetricDatapoints(t *testing.T) {
	lab := startGRPCIngest(t, defaultLabLimits(), 4<<20)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	req := checkoutMetrics(nil,
		metricPoint(1.5, 1766750400000000000, "/checkout", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
		metricPoint(9.25, 1766750401000000000, "/health", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"),
	)
	if _, err := lab.metrics.Export(ctx, req); err != nil {
		t.Fatal(err)
	}
	signals, err := lab.store.ListSignals(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(signals) != 2 {
		t.Fatalf("signals=%#v err=%v", signals, err)
	}
	got := map[string]float64{}
	for _, signal := range signals {
		if !signal.HasMetricValue || signal.Timestamp.IsZero() {
			t.Fatalf("metric missing value or timestamp: %#v", signal)
		}
		got[signal.Attributes["http.route"]] = signal.MetricValue
	}
	if got["/checkout"] != 1.5 || got["/health"] != 9.25 {
		t.Fatalf("datapoints=%#v", got)
	}
}

func TestOTLPGRPCRejectsForbiddenDatapointLabelAndCardinalityOverflow(t *testing.T) {
	limits := defaultLabLimits()
	limits.MaxSeries = 1
	lab := startGRPCIngest(t, limits, 4<<20)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	forbidden := checkoutMetrics(nil, &metricsv1.NumberDataPoint{
		TimeUnixNano: 1766750400000000000,
		Value:        &metricsv1.NumberDataPoint_AsDouble{AsDouble: 1},
		Attributes: []*commonv1.KeyValue{
			{Key: "user.id", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "u1"}}},
			{Key: "trace.id", Value: &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}}},
		},
	})
	if _, err := lab.metrics.Export(ctx, forbidden); grpcCode(err) != codes.PermissionDenied {
		t.Fatalf("forbidden code=%s err=%v", grpcCode(err), err)
	}
	if signals, err := lab.store.ListSignals(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10); err == nil && len(signals) != 0 {
		t.Fatalf("forbidden label stored: %#v", signals)
	}
	if _, err := lab.metrics.Export(ctx, checkoutMetrics(nil, metricPoint(1, 1766750400000000000, "/checkout", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"))); err != nil {
		t.Fatal(err)
	}
	if _, err := lab.metrics.Export(ctx, checkoutMetrics(nil, metricPoint(2, 1766750400000000000, "/health", "cccccccccccccccccccccccccccccccc"))); grpcCode(err) != codes.PermissionDenied {
		t.Fatalf("cardinality code=%s err=%v", grpcCode(err), err)
	}
	if signals, err := lab.store.ListSignals(context.Background(), "owner-a", "cccccccccccccccccccccccccccccccc", 10); err == nil && len(signals) != 0 {
		t.Fatalf("cardinality overflow stored: %#v", signals)
	}
}

func TestOTLPGRPCUnauthenticatedRequestDoesNotTransformOrConsumeQuota(t *testing.T) {
	limits := defaultLabLimits()
	limits.Burst = 1
	limits.RateRPS = 0.0001
	lab := startGRPCIngest(t, limits, 4<<20)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	req := checkoutTrace(50, strings.Repeat("x", 128))
	if _, err := lab.client.Export(context.Background(), req); grpcCode(err) != codes.Unauthenticated {
		t.Fatalf("code=%s err=%v", grpcCode(err), err)
	}
	if snap := lab.ingest.Snapshot(); snap.Accepted != 0 {
		t.Fatalf("unauthenticated transform accepted records: %#v", snap)
	}
	auth := metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+issued.Token))
	if _, err := lab.client.Export(auth, checkoutTrace(1, "")); err != nil {
		t.Fatalf("tenant quota changed by unauthenticated request: %v", err)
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

func TestOTLPGRPCKeepsTypedMetricFields(t *testing.T) {
	lab := startGRPCIngest(t, usecases.IngestLimits{}, 0)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "go"})
	if err != nil {
		t.Fatal(err)
	}
	text := func(v string) *commonv1.AnyValue {
		return &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: v}}
	}
	now := time.Now().UTC().Truncate(time.Second)
	sum := 0.4
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+issued.Token)
	_, err = lab.metrics.Export(ctx, &colmetrics.ExportMetricsServiceRequest{ResourceMetrics: []*metricsv1.ResourceMetrics{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{{Key: "service.name", Value: text("checkout")}}},
		ScopeMetrics: []*metricsv1.ScopeMetrics{{Metrics: []*metricsv1.Metric{{Name: "http.server.request.duration", Unit: "s",
			Data: &metricsv1.Metric_Histogram{Histogram: &metricsv1.Histogram{
				AggregationTemporality: metricsv1.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA,
				DataPoints: []*metricsv1.HistogramDataPoint{{
					StartTimeUnixNano: uint64(now.Add(-time.Second).UnixNano()), TimeUnixNano: uint64(now.UnixNano()),
					Count: 2, Sum: &sum, ExplicitBounds: []float64{1}, BucketCounts: []uint64{2, 0},
				}},
			}},
		}}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	var points []apm.Point
	err = lab.store.ScanPoints(context.Background(), "owner-a", ports.APMFilter{
		Services: []apm.Service{{Name: "checkout"}}, Metrics: apm.DurationMetrics(), From: now.Add(-time.Minute), To: now,
	}, func(p apm.Point) error { points = append(points, p); return nil })
	if err != nil || len(points) != 1 || points[0].Count != 2 || points[0].Temporality != apm.Delta || len(points[0].Counts) != 2 {
		t.Fatalf("points=%#v err=%v", points, err)
	}
}

func TestOTLPGRPCRedactsLogSecretsAndStoresSeverity(t *testing.T) {
	lab := startGRPCIngest(t, defaultLabLimits(), 0)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	text := func(v string) *commonv1.AnyValue {
		return &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: v}}
	}
	client := collogs.NewLogsServiceClient(lab.conn)
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+issued.Token)
	_, err = client.Export(ctx, &collogs.ExportLogsServiceRequest{ResourceLogs: []*logsv1.ResourceLogs{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{{Key: "service.name", Value: text("checkout")}}},
		ScopeLogs: []*logsv1.ScopeLogs{{LogRecords: []*logsv1.LogRecord{{
			TimeUnixNano: uint64(time.Now().UnixNano()), TraceId: bytes16(0xaa), SpanId: bytes8(0xbb),
			SeverityText: "ERROR", SeverityNumber: logsv1.SeverityNumber_SEVERITY_NUMBER_ERROR,
			Body:       text("password=hunter2"),
			Attributes: []*commonv1.KeyValue{{Key: "password", Value: text("hunter2")}, {Key: "note", Value: text("token=abc123")}},
		}}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := lab.store.ListSignals(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("signals=%#v err=%v", got, err)
	}
	if got[0].SeverityText != "ERROR" || got[0].SeverityNumber != 17 {
		t.Fatalf("severity=%q/%d", got[0].SeverityText, got[0].SeverityNumber)
	}
	if strings.Contains(got[0].Body, "hunter2") || strings.Contains(got[0].Attributes["note"], "abc123") {
		t.Fatalf("secret stored: %#v", got[0])
	}
}

func TestOTLPGRPCRedactsStructuredLogSecretsAndCredentialHeaders(t *testing.T) {
	lab := startGRPCIngest(t, defaultLabLimits(), 0)
	issued, err := lab.creds.Create(context.Background(), usecases.CreateIngestCredentialInput{OwnerID: "owner-a", Name: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	text := func(v string) *commonv1.AnyValue {
		return &commonv1.AnyValue{Value: &commonv1.AnyValue_StringValue{StringValue: v}}
	}
	client := collogs.NewLogsServiceClient(lab.conn)
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+issued.Token)
	_, err = client.Export(ctx, &collogs.ExportLogsServiceRequest{ResourceLogs: []*logsv1.ResourceLogs{{
		Resource: &resourcev1.Resource{Attributes: []*commonv1.KeyValue{{Key: "service.name", Value: text("checkout")}}},
		ScopeLogs: []*logsv1.ScopeLogs{{LogRecords: []*logsv1.LogRecord{{
			TimeUnixNano: uint64(time.Now().UnixNano()), TraceId: bytes16(0xaa), SpanId: bytes8(0xbb),
			SeverityText: "ERROR", SeverityNumber: logsv1.SeverityNumber_SEVERITY_NUMBER_ERROR,
			Body:       text(`{"password":"hunter2"} Authorization: Basic dXNlcjpwYXNz Cookie: sid=abc; theme=dark`),
			Attributes: []*commonv1.KeyValue{{Key: "payload", Value: text(`{"token":"abc123"}`)}},
		}}}},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := lab.store.ListSignals(context.Background(), "owner-a", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", 10)
	if err != nil || len(got) != 1 {
		t.Fatalf("signals=%#v err=%v", got, err)
	}
	blob := got[0].Body + got[0].Attributes["payload"]
	for _, secret := range []string{"hunter2", "dXNlcjpwYXNz", "sid=abc", "theme=dark", "abc123"} {
		if strings.Contains(blob, secret) {
			t.Fatalf("secret %q stored: %#v", secret, got[0])
		}
	}
}
