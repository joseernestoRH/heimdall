package agents

import (
	"context"
	"crypto/x509"
	"fmt"

	"github.com/joseernestoRH/heimdall/backend/internal/application/ports"
	"github.com/joseernestoRH/heimdall/backend/internal/domain/agent"
)

// RenewInput renews a leaf using an already-authenticated principal.
type RenewInput struct {
	Principal agent.Principal
	CSRDER    []byte
}

// Renew issues a replacement certificate for an authorized agent.
type Renew struct {
	agents ports.AgentRepository
	issuer ports.CertificateIssuer
	clock  ports.Clock
}

// NewRenew constructs the use case.
func NewRenew(agents ports.AgentRepository, issuer ports.CertificateIssuer, clock ports.Clock) *Renew {
	return &Renew{agents: agents, issuer: issuer, clock: clock}
}

// Execute validates the principal and returns a new leaf DER.
func (uc *Renew) Execute(ctx context.Context, in RenewInput) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if uc.issuer == nil {
		return nil, agent.ErrUnavailable
	}
	if len(in.CSRDER) == 0 {
		return nil, agent.ErrInvalid
	}
	now := uc.clock.Now().UTC()
	st, err := uc.agents.Get(ctx, in.Principal.Key)
	if err != nil || !st.Allows(in.Principal, now) {
		return nil, agent.ErrDenied
	}
	leaf, err := uc.issuer.Issue(ctx, st.Owner, st.ID, in.CSRDER, now)
	if err != nil {
		return nil, fmt.Errorf("renew certificate: %w", err)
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
