package grpcagent

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/agentpki"
	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/application/usecases/agents"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// Server is the inbound gRPC adapter for private agents.
type Server struct {
	agentv1.UnimplementedAgentsServer
	enroll *agents.Enroll
	renew  *agents.Renew
	accept *agents.AcceptResult
	agents ports.AgentRepository
	jobs   ports.RemoteJobRepository
	sess   ports.AgentSessionRegistry
	clock  ports.Clock
	logger *slog.Logger
}

// Deps wires use cases and ports into the gRPC adapter.
type Deps struct {
	Enroll *agents.Enroll
	Renew  *agents.Renew
	Accept *agents.AcceptResult
	Agents ports.AgentRepository
	Jobs   ports.RemoteJobRepository
	Sess   ports.AgentSessionRegistry
	Clock  ports.Clock
	Logger *slog.Logger
}

// New constructs the Agents gRPC service.
func New(d Deps) *Server {
	logger := d.Logger
	if logger == nil {
		logger = slog.Default()
	}
	return &Server{
		enroll: d.Enroll, renew: d.Renew, accept: d.Accept,
		agents: d.Agents, jobs: d.Jobs, sess: d.Sess, clock: d.Clock, logger: logger,
	}
}

// Enroll issues a leaf from a one-use grant. The RPC does not require a client
// certificate; ownership comes from the consumed grant.
func (s *Server) Enroll(ctx context.Context, in *agentv1.Enrollment) (*agentv1.Certificate, error) {
	if in == nil || in.GetGrant() == "" || len(in.GetCsrDer()) == 0 || len(in.GetCsrDer()) > MaxMessageBytes {
		return nil, status.Error(codes.InvalidArgument, "invalid enrollment")
	}
	if s.enroll == nil {
		return nil, status.Error(codes.FailedPrecondition, "issuer unavailable")
	}
	leaf, err := s.enroll.Execute(ctx, agents.EnrollInput{Grant: in.GetGrant(), CSRDER: in.GetCsrDer()})
	if err != nil {
		return nil, mapAgentErr(err)
	}
	if len(leaf) == 0 || len(leaf) > MaxMessageBytes {
		return nil, status.Error(codes.Internal, "internal")
	}
	return &agentv1.Certificate{LeafDer: leaf}, nil
}

// RenewCertificate issues a replacement leaf for the verified mTLS principal.
func (s *Server) RenewCertificate(ctx context.Context, in *agentv1.Renewal) (*agentv1.Certificate, error) {
	if err := requireVerifiedPeer(ctx); err != nil {
		return nil, err
	}
	if in == nil || len(in.GetCsrDer()) == 0 || len(in.GetCsrDer()) > MaxMessageBytes {
		return nil, status.Error(codes.InvalidArgument, "invalid renewal")
	}
	if s.renew == nil {
		return nil, status.Error(codes.FailedPrecondition, "issuer unavailable")
	}
	p, err := principalFromContext(ctx)
	if err != nil {
		return nil, status.Error(codes.Unauthenticated, "missing client certificate")
	}
	leaf, err := s.renew.Execute(ctx, agents.RenewInput{Principal: p, CSRDER: in.GetCsrDer()})
	if err != nil {
		return nil, mapAgentErr(err)
	}
	if len(leaf) == 0 || len(leaf) > MaxMessageBytes {
		return nil, status.Error(codes.Internal, "internal")
	}
	return &agentv1.Certificate{LeafDer: leaf}, nil
}

func (s *Server) now() time.Time {
	if s.clock == nil {
		return time.Now().UTC()
	}
	return s.clock.Now().UTC()
}

func (s *Server) authorize(ctx context.Context, p agent.Principal, now time.Time) error {
	if s.agents == nil {
		return status.Error(codes.Unavailable, "session unavailable")
	}
	st, err := s.agents.Get(ctx, p.Key)
	if err != nil || !st.Allows(p, now) {
		return status.Error(codes.PermissionDenied, "agent not authorized")
	}
	return nil
}

func (s *Server) disconnect(ctx context.Context, key agent.Key) {
	if s.sess == nil {
		return
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.sess.Disconnect(cctx, key)
}

func principalFromContext(ctx context.Context) (agent.Principal, error) {
	p, ok := peer.FromContext(ctx)
	if !ok || p == nil || p.AuthInfo == nil {
		return agent.Principal{}, errors.New("no peer")
	}
	tlsInfo, ok := p.AuthInfo.(credentials.TLSInfo)
	if !ok || len(tlsInfo.State.VerifiedChains) == 0 || len(tlsInfo.State.VerifiedChains[0]) == 0 {
		return agent.Principal{}, errors.New("no verified client certificate")
	}
	cert := tlsInfo.State.VerifiedChains[0][0]
	owner, id, err := agentpki.Principal(cert)
	if err != nil {
		return agent.Principal{}, err
	}
	return agent.Principal{
		Key:         agent.Key{Owner: owner, ID: id},
		Fingerprint: agent.FingerprintSHA256(cert.Raw),
	}, nil
}

func mapAgentErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return status.Error(codes.Canceled, "canceled")
	case errors.Is(err, context.DeadlineExceeded):
		return status.Error(codes.DeadlineExceeded, "deadline exceeded")
	case errors.Is(err, agent.ErrDenied), errors.Is(err, ports.ErrForbidden):
		return status.Error(codes.PermissionDenied, "denied")
	case errors.Is(err, agent.ErrInvalid):
		return status.Error(codes.InvalidArgument, "invalid")
	case errors.Is(err, agent.ErrUnavailable):
		return status.Error(codes.FailedPrecondition, "issuer unavailable")
	case errors.Is(err, agent.ErrBusy):
		return status.Error(codes.ResourceExhausted, "busy")
	case errors.Is(err, ports.ErrNotFound):
		return status.Error(codes.NotFound, "not found")
	case errors.Is(err, ports.ErrConflict):
		return status.Error(codes.Aborted, "conflict")
	default:
		return status.Error(codes.Internal, "internal")
	}
}

// ListenAndServe starts the Agents gRPC server.
// tlsConfig uses OptionalClientAuth for a shared port (Enroll without a client
// certificate) or MutualTLSClientAuth when every handshake must present one.
// Connect and RenewCertificate still reject a missing verified peer.
func ListenAndServe(ctx context.Context, addr string, tlsConfig *tls.Config, svc *Server) error {
	if svc == nil {
		return errors.New("agent gRPC service is nil")
	}
	tlsConfig, err := normalizeServerTLS(tlsConfig)
	if err != nil {
		return err
	}
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen agent grpc: %w", err)
	}
	srv := grpc.NewServer(
		grpc.Creds(credentials.NewTLS(tlsConfig)),
		grpc.MaxRecvMsgSize(MaxMessageBytes),
		grpc.MaxSendMsgSize(MaxMessageBytes),
		grpc.UnaryInterceptor(methodPeerInterceptor),
		grpc.StreamInterceptor(streamPeerInterceptor),
	)
	agentv1.RegisterAgentsServer(srv, svc)
	go func() {
		<-ctx.Done()
		srv.GracefulStop()
	}()
	if err := srv.Serve(lis); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
		return err
	}
	return nil
}
