package agents

import (
	"context"
	"crypto/x509"
	"fmt"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

// EnrollInput consumes a one-use grant and issues a leaf certificate.
type EnrollInput struct {
	Grant  string
	CSRDER []byte
}

// Enroll exchanges a grant + CSR for a short-lived client certificate.
type Enroll struct {
	agents ports.AgentRepository
	grants ports.EnrollmentRepository
	issuer ports.CertificateIssuer
	clock  ports.Clock
}

// NewEnroll constructs the use case.
func NewEnroll(agents ports.AgentRepository, grants ports.EnrollmentRepository, issuer ports.CertificateIssuer, clock ports.Clock) *Enroll {
	return &Enroll{agents: agents, grants: grants, issuer: issuer, clock: clock}
}

// Execute consumes the grant and returns leaf DER.
func (uc *Enroll) Execute(ctx context.Context, in EnrollInput) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if uc.issuer == nil {
		return nil, agent.ErrUnavailable
	}
	if in.Grant == "" || len(in.CSRDER) == 0 {
		return nil, agent.ErrInvalid
	}
	now := uc.clock.Now().UTC()
	g, err := uc.grants.ConsumeGrant(ctx, agent.HashGrant(in.Grant), now)
	if err != nil {
		return nil, agent.ErrDenied
	}
	st, err := uc.agents.Get(ctx, agent.Key{Owner: g.OwnerID, ID: g.AgentID})
	if err != nil || st.Revoked {
		return nil, agent.ErrDenied
	}
	leaf, err := uc.issuer.Issue(ctx, g.OwnerID, g.AgentID, in.CSRDER, now)
	if err != nil {
		return nil, fmt.Errorf("issue certificate: %w", err)
	}
	cert, err := x509.ParseCertificate(leaf)
	if err != nil {
		return nil, agent.ErrInvalid
	}
	fp := agent.FingerprintSHA256(cert.Raw)
	if err := st.ApplyCertificate(fp, cert.NotAfter, now); err != nil {
		return nil, err
	}
	if err := uc.agents.Update(ctx, st, st.Revision); err != nil {
		return nil, err
	}
	return leaf, nil
}
