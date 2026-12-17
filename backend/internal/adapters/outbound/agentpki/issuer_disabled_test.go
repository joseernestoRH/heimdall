//go:build !demolab

package agentpki_test

import (
	"context"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/agentpki"
)

func TestIssuerDisabledWithoutDemolab(t *testing.T) {
	t.Parallel()
	if _, err := agentpki.NewIssuer("ca.crt", "ca.key"); err == nil {
		t.Fatal("expected disabled NewIssuer")
	}
	var issuer agentpki.Issuer
	if _, err := issuer.Issue(context.Background(), "o", "a", []byte("csr"), time.Now()); err == nil {
		t.Fatal("expected disabled Issue")
	}
}
