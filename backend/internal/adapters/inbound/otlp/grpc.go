package otlp

import (
	"context"
	"errors"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	collogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	colmetrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/ingestcred"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/telemetry"
)

type traceService struct {
	coltrace.UnimplementedTraceServiceServer
	ingest *usecases.TelemetryIngest
}

type metricsService struct {
	colmetrics.UnimplementedMetricsServiceServer
	ingest *usecases.TelemetryIngest
}

type logsService struct {
	collogs.UnimplementedLogsServiceServer
	ingest *usecases.TelemetryIngest
}

// RegisterGRPC registers authenticated OTLP gRPC services.
func RegisterGRPC(server *grpc.Server, ingest *usecases.TelemetryIngest) {
	coltrace.RegisterTraceServiceServer(server, &traceService{ingest: ingest})
	colmetrics.RegisterMetricsServiceServer(server, &metricsService{ingest: ingest})
	collogs.RegisterLogsServiceServer(server, &logsService{ingest: ingest})
}

func (s *traceService) Export(ctx context.Context, req *coltrace.ExportTraceServiceRequest) (*coltrace.ExportTraceServiceResponse, error) {
	if err := ingestFromContext(ctx, s.ingest, func(limits decodeLimits) ([]ports.Record, error) {
		return recordsFromTraces(req.GetResourceSpans(), limits)
	}); err != nil {
		return nil, err
	}
	return &coltrace.ExportTraceServiceResponse{}, nil
}

func (s *metricsService) Export(ctx context.Context, req *colmetrics.ExportMetricsServiceRequest) (*colmetrics.ExportMetricsServiceResponse, error) {
	if err := ingestFromContext(ctx, s.ingest, func(limits decodeLimits) ([]ports.Record, error) {
		return recordsFromMetrics(req.GetResourceMetrics(), limits)
	}); err != nil {
		return nil, err
	}
	return &colmetrics.ExportMetricsServiceResponse{}, nil
}

func (s *logsService) Export(ctx context.Context, req *collogs.ExportLogsServiceRequest) (*collogs.ExportLogsServiceResponse, error) {
	if err := ingestFromContext(ctx, s.ingest, func(limits decodeLimits) ([]ports.Record, error) {
		return recordsFromLogs(req.GetResourceLogs(), limits)
	}); err != nil {
		return nil, err
	}
	return &collogs.ExportLogsServiceResponse{}, nil
}

func ingestFromContext(ctx context.Context, ingest *usecases.TelemetryIngest, transform func(decodeLimits) ([]ports.Record, error)) error {
	token, owner := metadataAuth(ctx)
	ownerID, err := ingest.ReserveAdmission(ctx, token, owner)
	if err != nil {
		return grpcStatus(err)
	}
	defer ingest.ReleaseAdmission(ownerID)
	records, err := transform(grpcDecodeLimits(ingest))
	if err != nil {
		ingest.Reject()
		if errors.Is(err, errTooManyRecords) || errors.Is(err, errNormalizedTooLarge) {
			return status.Error(codes.ResourceExhausted, "too many records")
		}
		return status.Error(codes.InvalidArgument, "invalid telemetry")
	}
	return grpcStatus(ingest.IngestAdmitted(ctx, token, owner, records))
}

func grpcDecodeLimits(ingest *usecases.TelemetryIngest) decodeLimits {
	limits := defaultDecodeLimits()
	if ingest == nil {
		return limits
	}
	active := ingest.Limits()
	if active.MaxRecords > 0 {
		limits.maxRecords = active.MaxRecords
	}
	if active.MaxNormalizedBatchBytes > 0 {
		limits.maxBytes = active.MaxNormalizedBatchBytes
	}
	return limits
}

func metadataAuth(ctx context.Context) (string, string) {
	md, _ := metadata.FromIncomingContext(ctx)
	token := ""
	if vals := md.Get("authorization"); len(vals) > 0 {
		token = bearer(vals[0])
	}
	owner := ""
	if vals := md.Get("x-heimdall-owner-id"); len(vals) > 0 {
		owner = strings.TrimSpace(vals[0])
	}
	return token, owner
}

func grpcStatus(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, ingestcred.ErrDenied) {
		return status.Error(codes.Unauthenticated, "unauthorized")
	}
	if errors.Is(err, telemetry.ErrDenied) {
		return status.Error(codes.PermissionDenied, "denied")
	}
	if errors.Is(err, telemetry.ErrInvalid) {
		return status.Error(codes.ResourceExhausted, "too many records")
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return status.Error(codes.Canceled, "canceled")
	}
	return status.Error(codes.Unavailable, "ingest failed")
}
