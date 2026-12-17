package identity_test

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/joseernestoRH/heimdall/backend/internal/agent/identity"
)

func TestNewRequestSaveLoadAndAbsent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := identity.Load(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("absent Load error = %v", err)
	}

	csrDER, keyDER, err := identity.NewRequest()
	if err != nil {
		t.Fatal(err)
	}
	csr, err := x509.ParseCertificateRequest(csrDER)
	if err != nil {
		t.Fatal(err)
	}
	if err := csr.CheckSignature(); err != nil {
		t.Fatal(err)
	}
	key, err := x509.ParsePKCS8PrivateKey(keyDER)
	if err != nil {
		t.Fatal(err)
	}
	priv := key.(*ecdsa.PrivateKey)
	certDER := selfSign(t, csr.PublicKey, priv)

	if err := identity.Save(dir, certDER, keyDER); err != nil {
		t.Fatal(err)
	}
	assertMode(t, dir, 0o700)
	assertMode(t, filepath.Join(dir, "agent.crt"), 0o600)
	assertMode(t, filepath.Join(dir, "agent.key"), 0o600)

	loaded, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Leaf == nil || len(loaded.Certificate) != 1 {
		t.Fatal("Leaf must be set")
	}
	if !priv.PublicKey.Equal(loaded.Leaf.PublicKey) {
		t.Fatal("loaded public key mismatch")
	}

	_, otherKey, err := identity.NewRequest()
	if err != nil {
		t.Fatal(err)
	}
	if err := identity.Save(dir, certDER, otherKey); err == nil {
		t.Fatal("expected key mismatch rejection")
	}
}

func TestSaveRotationReplacesMaterial(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	csr1, key1, err := identity.NewRequest()
	if err != nil {
		t.Fatal(err)
	}
	priv1 := mustKey(t, key1)
	if err := identity.Save(dir, selfSign(t, mustCSRPublic(t, csr1), priv1), key1); err != nil {
		t.Fatal(err)
	}
	first, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}

	csr2, key2, err := identity.NewRequest()
	if err != nil {
		t.Fatal(err)
	}
	priv2 := mustKey(t, key2)
	if err := identity.Save(dir, selfSign(t, mustCSRPublic(t, csr2), priv2), key2); err != nil {
		t.Fatal(err)
	}
	second, err := identity.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(first.Leaf.Raw, second.Leaf.Raw) {
		t.Fatal("expected rotated leaf")
	}
	if !priv2.PublicKey.Equal(second.Leaf.PublicKey) {
		t.Fatal("rotated key mismatch")
	}
}

func selfSign(t *testing.T, pub any, priv *ecdsa.PrivateKey) []byte {
	t.Helper()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "agent-test"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func mustCSRPublic(t *testing.T, csrDER []byte) any {
	t.Helper()
	csr, err := x509.ParseCertificateRequest(csrDER)
	if err != nil {
		t.Fatal(err)
	}
	return csr.PublicKey
}

func mustKey(t *testing.T, keyDER []byte) *ecdsa.PrivateKey {
	t.Helper()
	key, err := x509.ParsePKCS8PrivateKey(keyDER)
	if err != nil {
		t.Fatal(err)
	}
	priv, ok := key.(*ecdsa.PrivateKey)
	if !ok || priv.Curve != elliptic.P256() {
		t.Fatal("expected P-256 private key")
	}
	return priv
}

func assertMode(t *testing.T, path string, want os.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != want {
		t.Fatalf("%s mode = %o, want %o", path, got, want)
	}
}
