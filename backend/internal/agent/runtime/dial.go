package runtime

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"os"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"

	agentv1 "github.com/joseernestoRH/heimdall/backend/internal/gen/agent/v1"
)

func loadRoots(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, errors.New("trust CA file is required")
	}
	pemBytes, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read trust CA: %w", err)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, errors.New("trust CA PEM is invalid")
	}
	return pool, nil
}

// ClientTLS builds the agent dial config. Verification stays enabled.
func ClientTLS(serverName string, roots *x509.CertPool, client *tls.Certificate) (*tls.Config, error) {
	if serverName == "" {
		return nil, errors.New("server name is required")
	}
	if roots == nil {
		return nil, errors.New("trust CA file is required")
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS12,
		RootCAs:    roots,
		ServerName: serverName,
		NextProtos: []string{"h2"},
	}
	if client != nil {
		cfg.Certificates = []tls.Certificate{*client}
	}
	return cfg, nil
}

func dial(ctx context.Context, addr string, roots *x509.CertPool, client *tls.Certificate) (*grpc.ClientConn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, fmt.Errorf("agent server address: %w", err)
	}
	tlsCfg, err := ClientTLS(host, roots, client)
	if err != nil {
		return nil, err
	}
	conn, err := grpc.NewClient(addr,
		grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)),
		grpc.WithDefaultCallOptions(
			grpc.MaxCallRecvMsgSize(MaxMessageBytes),
			grpc.MaxCallSendMsgSize(MaxMessageBytes),
		),
	)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func enroll(ctx context.Context, addr string, roots *x509.CertPool, idDir, grant string) error {
	csr, keyDER, err := newIdentityRequest()
	if err != nil {
		return err
	}
	conn, err := dial(ctx, addr, roots, nil)
	if err != nil {
		return err
	}
	defer conn.Close()
	client := agentv1.NewAgentsClient(conn)
	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	out, err := client.Enroll(callCtx, &agentv1.Enrollment{Grant: grant, CsrDer: csr})
	if err != nil {
		return fmt.Errorf("enroll: %w", err)
	}
	if len(out.GetLeafDer()) == 0 {
		return errors.New("enrollment returned an empty certificate")
	}
	if err := saveIdentity(idDir, out.GetLeafDer(), keyDER); err != nil {
		return err
	}
	return nil
}

func renew(ctx context.Context, addr string, roots *x509.CertPool, idDir string, cert tls.Certificate) error {
	csr, keyDER, err := newIdentityRequest()
	if err != nil {
		return err
	}
	conn, err := dial(ctx, addr, roots, &cert)
	if err != nil {
		return err
	}
	defer conn.Close()
	client := agentv1.NewAgentsClient(conn)
	out, err := client.RenewCertificate(ctx, &agentv1.Renewal{CsrDer: csr})
	if err != nil {
		return fmt.Errorf("renew certificate: %w", err)
	}
	if len(out.GetLeafDer()) == 0 {
		return errors.New("renewal returned an empty certificate")
	}
	return saveIdentity(idDir, out.GetLeafDer(), keyDER)
}
