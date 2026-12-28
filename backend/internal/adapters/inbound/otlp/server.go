package otlp

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"google.golang.org/grpc"

	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases"
)

// Server runs authenticated OTLP HTTP and gRPC listeners.
type Server struct {
	httpAddr string
	grpcAddr string
	http     *http.Server
	grpc     *grpc.Server
}

// NewServer constructs OTLP listeners. Empty addresses disable that transport.
func NewServer(httpAddr, grpcAddr string, ingest *usecases.TelemetryIngest) *Server {
	limits := ingest.Limits()
	maxPayload := 4 << 20
	if n := limits.MaxPayloadBytes; n > 0 {
		maxPayload = n
	}
	writeTimeout := limits.RetryElapsed
	if writeTimeout <= 0 {
		writeTimeout = 15 * time.Second
	}
	grpcServer := grpc.NewServer(grpc.MaxRecvMsgSize(maxPayload))
	RegisterGRPC(grpcServer, ingest)
	httpServer := NewHTTPServer(ingest)
	return &Server{
		httpAddr: httpAddr,
		grpcAddr: grpcAddr,
		http: &http.Server{
			Addr:              httpAddr,
			Handler:           safeIngestLog(httpServer.Handler()),
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       10 * time.Second,
			WriteTimeout:      writeTimeout,
		},
		grpc: grpcServer,
	}
}

// HTTPHandler exposes the OTLP HTTP handler for tests.
func (s *Server) HTTPHandler() http.Handler { return s.http.Handler }

// HTTPWriteTimeout exposes the OTLP HTTP write timeout for tests.
func (s *Server) HTTPWriteTimeout() time.Duration {
	if s == nil || s.http == nil {
		return 0
	}
	return s.http.WriteTimeout
}

// ListenAndServe starts both listeners until ctx is canceled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	errCh := make(chan error, 2)
	if s.httpAddr != "" {
		ln, err := net.Listen("tcp", s.httpAddr)
		if err != nil {
			return err
		}
		go func() { errCh <- s.http.Serve(ln) }()
	}
	if s.grpcAddr != "" {
		ln, err := net.Listen("tcp", s.grpcAddr)
		if err != nil {
			return err
		}
		go func() { errCh <- s.grpc.Serve(ln) }()
	}
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = s.http.Shutdown(shutdownCtx)
		s.grpc.GracefulStop()
		return nil
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

func safeIngestLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		slog.Info("otlp ingest", "path", r.URL.Path, "status", rec.status)
	})
}
