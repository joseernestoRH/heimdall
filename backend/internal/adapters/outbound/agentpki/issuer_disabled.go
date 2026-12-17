//go:build !demolab

package agentpki

import (
	"context"
	"errors"
	"time"
)

var errDisabled = errors.New("agent certificate issuance requires the demolab build")

// Issuer has no signing capability in ordinary builds.
type Issuer struct{}

// NewIssuer fails closed without opening any key material.
func NewIssuer(caFile, keyFile string) (*Issuer, error) {
	return nil, errDisabled
}

// Issue is disabled even for a zero-value Issuer.
func (*Issuer) Issue(context.Context, string, string, []byte, time.Time) ([]byte, error) {
	return nil, errDisabled
}
