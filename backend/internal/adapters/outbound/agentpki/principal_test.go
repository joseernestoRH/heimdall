package agentpki_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"math/big"
	"net/url"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/agentpki"
)

func TestPrincipalAcceptsSpecialOwnerCharacters(t *testing.T) {
	t.Parallel()
	owner := "acme/prod:eu-1"
	agent := "edge-01"
	uri := &url.URL{
		Scheme: "heimdall",
		Host:   "agent",
		Path:   "/" + base64.RawURLEncoding.EncodeToString([]byte(owner)) + "/" + base64.RawURLEncoding.EncodeToString([]byte(agent)),
	}
	cert := issueClient(t, []*url.URL{uri}, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth})
	gotOwner, gotAgent, err := agentpki.Principal(cert)
	if err != nil || gotOwner != owner || gotAgent != agent {
		t.Fatalf("Principal = %q %q %v", gotOwner, gotAgent, err)
	}
}

func TestPrincipalRejectsAmbiguousSAN(t *testing.T) {
	t.Parallel()
	uri := &url.URL{
		Scheme: "heimdall",
		Host:   "agent",
		Path:   "/" + base64.RawURLEncoding.EncodeToString([]byte("owner")) + "/" + base64.RawURLEncoding.EncodeToString([]byte("agent")),
	}
	extra := &url.URL{Scheme: "heimdall", Host: "agent", Path: "/other"}
	if _, _, err := agentpki.Principal(issueClient(t, []*url.URL{uri, extra}, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth})); err == nil {
		t.Fatal("expected multi-URI rejection")
	}
	if _, _, err := agentpki.Principal(issueClient(t, []*url.URL{uri}, []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth, x509.ExtKeyUsageServerAuth})); err == nil {
		t.Fatal("expected EKU rejection")
	}
	if _, _, err := agentpki.Principal(nil); err == nil {
		t.Fatal("expected nil rejection")
	}
}

func issueClient(t *testing.T, uris []*url.URL, eku []x509.ExtKeyUsage) *x509.Certificate {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	caTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTmpl, caTmpl, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(2),
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           eku,
		BasicConstraintsValid: true,
		URIs:                  uris,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTmpl, ca, &leafKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}
	// Ensure the SAN extension exists for the strict Principal check.
	var found bool
	for _, ext := range leaf.Extensions {
		if ext.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 17}) {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("SAN extension missing")
	}
	return leaf
}
