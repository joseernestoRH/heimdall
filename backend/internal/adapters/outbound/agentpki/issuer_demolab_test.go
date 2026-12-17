//go:build demolab

package agentpki_test

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/agentpki"
	"github.com/joseernestoRH/heimdall/backend/internal/agent/identity"
)

func TestIssueAndPrincipal(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeLabCA(t, dir)
	issuer, err := agentpki.NewIssuer(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	csr, pub := mustCSR(t, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "ignored"}})

	certDER, err := issuer.Issue(context.Background(), "owner/with:chars", "agent-1", csr, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatal(err)
	}
	if leaf.NotBefore != now || leaf.NotAfter != now.Add(24*time.Hour) {
		t.Fatalf("validity %v..%v", leaf.NotBefore, leaf.NotAfter)
	}
	if !pubEqual(leaf.PublicKey, pub) {
		t.Fatal("leaf public key mismatch")
	}
	owner, agent, err := agentpki.Principal(leaf)
	if err != nil || owner != "owner/with:chars" || agent != "agent-1" {
		t.Fatalf("principal = %q %q %v", owner, agent, err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(mustParsePEM(t, filepath.Join(dir, "ca.crt")))
	if _, err := leaf.Verify(x509.VerifyOptions{
		Roots: roots, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, CurrentTime: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestIssueIgnoresCSRIdentityAndRejectsBadSignature(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeLabCA(t, dir)
	issuer, err := agentpki.NewIssuer(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	uri, err := url.Parse("heimdall://agent/forged/identity")
	if err != nil {
		t.Fatal(err)
	}
	csr, _ := mustCSR(t, &x509.CertificateRequest{
		Subject: pkix.Name{CommonName: "forged"},
		URIs:    []*url.URL{uri},
	})
	certDER, err := issuer.Issue(context.Background(), "real-owner", "real-agent", csr, now)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatal(err)
	}
	owner, agent, err := agentpki.Principal(leaf)
	if err != nil || owner != "real-owner" || agent != "real-agent" {
		t.Fatalf("got %q %q %v", owner, agent, err)
	}

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 0xff
	if _, err := issuer.Issue(context.Background(), "o", "a", raw, now); err == nil {
		t.Fatal("expected signature rejection")
	}
}

func TestRotationOverlapAndPrincipalStrictness(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeLabCA(t, dir)
	issuer, err := agentpki.NewIssuer(filepath.Join(dir, "ca.crt"), filepath.Join(dir, "ca.key"))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	firstCSR, _ := mustCSR(t, &x509.CertificateRequest{})
	secondCSR, _ := mustCSR(t, &x509.CertificateRequest{})
	firstDER, err := issuer.Issue(context.Background(), "ownerA", "agent-42", firstCSR, start)
	if err != nil {
		t.Fatal(err)
	}
	// Renew at 66% of the 24h leaf lifetime with a five-minute overlap window.
	renewAt := start.Add(16*time.Hour + time.Minute)
	secondDER, err := issuer.Issue(context.Background(), "ownerA", "agent-42", secondCSR, renewAt)
	if err != nil {
		t.Fatal(err)
	}
	first, err := x509.ParseCertificate(firstDER)
	if err != nil {
		t.Fatal(err)
	}
	second, err := x509.ParseCertificate(secondDER)
	if err != nil {
		t.Fatal(err)
	}
	overlapStart := second.NotBefore
	overlapEnd := first.NotAfter
	if !overlapEnd.After(overlapStart) {
		t.Fatalf("no overlap: first ends %v second starts %v", overlapEnd, overlapStart)
	}
	if overlapEnd.Sub(overlapStart) < 5*time.Minute {
		t.Fatalf("overlap too short: %v", overlapEnd.Sub(overlapStart))
	}
	for _, leaf := range []*x509.Certificate{first, second} {
		owner, agent, err := agentpki.Principal(leaf)
		if err != nil || owner != "ownerA" || agent != "agent-42" {
			t.Fatalf("principal = %q %q %v", owner, agent, err)
		}
	}

	bad := *first
	bad.URIs = append([]*url.URL{}, first.URIs...)
	bad.URIs = append(bad.URIs, mustParseURL(t, "heimdall://agent/extra"))
	if _, _, err := agentpki.Principal(&bad); err == nil {
		t.Fatal("expected multi-URI rejection")
	}
	if _, _, err := agentpki.Principal(nil); err == nil {
		t.Fatal("expected nil rejection")
	}
}

func writeLabCA(t *testing.T, dir string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "heimdall-lab-ca"},
		NotBefore:             time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLenZero:        true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	writePEM(t, filepath.Join(dir, "ca.crt"), "CERTIFICATE", der)
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	writePEM(t, filepath.Join(dir, "ca.key"), "EC PRIVATE KEY", keyDER)
}

func mustCSR(t *testing.T, tmpl *x509.CertificateRequest) ([]byte, *ecdsa.PublicKey) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, key)
	if err != nil {
		t.Fatal(err)
	}
	return der, &key.PublicKey
}

func writePEM(t *testing.T, path, typ string, der []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := pem.Encode(f, &pem.Block{Type: typ, Bytes: der}); err != nil {
		t.Fatal(err)
	}
}

func mustParsePEM(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(raw)
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func pubEqual(a, b any) bool {
	switch left := a.(type) {
	case *ecdsa.PublicKey:
		right, ok := b.(*ecdsa.PublicKey)
		return ok && left.Equal(right)
	case *rsa.PublicKey:
		right, ok := b.(*rsa.PublicKey)
		return ok && left.Equal(right)
	default:
		return false
	}
}

func TestIssueIdentityRoundTrip(t *testing.T) {
	t.Parallel()
	caDir := t.TempDir()
	writeLabCA(t, caDir)
	issuer, err := agentpki.NewIssuer(filepath.Join(caDir, "ca.crt"), filepath.Join(caDir, "ca.key"))
	if err != nil {
		t.Fatal(err)
	}
	csrDER, keyDER, err := identity.NewRequest()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC)
	certDER, err := issuer.Issue(context.Background(), "owner/special:chars", "agent-9", csrDER, now)
	if err != nil {
		t.Fatal(err)
	}
	idDir := t.TempDir()
	if err := identity.Save(idDir, certDER, keyDER); err != nil {
		t.Fatal(err)
	}
	loaded, err := identity.Load(idDir)
	if err != nil {
		t.Fatal(err)
	}
	owner, agent, err := agentpki.Principal(loaded.Leaf)
	if err != nil || owner != "owner/special:chars" || agent != "agent-9" {
		t.Fatalf("principal = %q %q %v", owner, agent, err)
	}
}
