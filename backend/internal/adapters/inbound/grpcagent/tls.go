package grpcagent

import (
	"context"
	"crypto/tls"
	"errors"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

// OptionalClientAuth is the handshake for a shared Agents listener.
// Enroll may connect with client certificates off. A certificate that is
// presented is still verified. Connect and RenewCertificate then require a
// verified peer, which is the RPC equivalent of RequireAndVerifyClientCert.
func OptionalClientAuth() tls.ClientAuthType {
	return tls.VerifyClientCertIfGiven
}

// MutualTLSClientAuth is RequireAndVerifyClientCert for a listener that serves
// only Connect and RenewCertificate.
func MutualTLSClientAuth() tls.ClientAuthType {
	return tls.RequireAndVerifyClientCert
}

func normalizeServerTLS(cfg *tls.Config) (*tls.Config, error) {
	if cfg == nil || len(cfg.Certificates) == 0 {
		return nil, errors.New("agent gRPC requires a server certificate")
	}
	if cfg.ClientCAs == nil {
		return nil, errors.New("agent gRPC requires client CAs")
	}
	next := cfg.Clone()
	if next.MinVersion < tls.VersionTLS12 {
		next.MinVersion = tls.VersionTLS12
	}
	next.NextProtos = []string{"h2"}
	switch next.ClientAuth {
	case tls.RequireAndVerifyClientCert:
		// Dedicated mutual-TLS listener.
	case tls.VerifyClientCertIfGiven:
		// Shared listener: Enroll may omit a client certificate.
	case tls.NoClientCert, tls.RequestClientCert:
		// Client certificates are optional for Enroll. Verify any that arrive
		// so Connect and Renew cannot present an untrusted certificate.
		next.ClientAuth = tls.VerifyClientCertIfGiven
	default:
		return nil, errors.New("agent gRPC client authentication must verify certificates")
	}
	return next, nil
}

func methodPeerInterceptor(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
	if info != nil && info.FullMethod == agentv1.Agents_RenewCertificate_FullMethodName {
		if err := requireVerifiedPeer(ctx); err != nil {
			return nil, err
		}
	}
	return handler(ctx, req)
}

func streamPeerInterceptor(srv any, ss grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
	if info != nil && info.FullMethod == agentv1.Agents_Connect_FullMethodName {
		if err := requireVerifiedPeer(ss.Context()); err != nil {
			return err
		}
	}
	return handler(srv, ss)
}

func requireVerifiedPeer(ctx context.Context) error {
	if _, err := principalFromContext(ctx); err != nil {
		return status.Error(codes.Unauthenticated, "missing client certificate")
	}
	return nil
}
