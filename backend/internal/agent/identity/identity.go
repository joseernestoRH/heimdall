// Package identity manages the private agent's local client key material.
package identity

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	certFile = "agent.crt"
	keyFile  = "agent.key"
)

// NewRequest creates a fresh P-256 key and a CSR that carries only that key.
// The control plane assigns owner and agent identity when it signs the leaf.
func NewRequest() (csrDER, keyDER []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate agent key: %w", err)
	}
	csrDER, err = x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{}, key)
	if err != nil {
		return nil, nil, fmt.Errorf("create agent CSR: %w", err)
	}
	keyDER, err = x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("marshal agent key: %w", err)
	}
	return csrDER, keyDER, nil
}

// Save writes the leaf and private key as PEM under dir.
// Directory mode is 0700; both files are 0600 and replaced atomically.
func Save(dir string, certDER, keyDER []byte) error {
	if dir == "" {
		return errors.New("agent identity directory is empty")
	}
	cert, key, err := parseMatching(certDER, keyDER)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("agent identity directory: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return fmt.Errorf("agent identity directory mode: %w", err)
	}
	if err := writeAtomic(filepath.Join(dir, keyFile), pemBlock("PRIVATE KEY", keyDER), 0o600); err != nil {
		return err
	}
	if err := writeAtomic(filepath.Join(dir, certFile), pemBlock("CERTIFICATE", cert.Raw), 0o600); err != nil {
		return err
	}
	_, err = tlsCertificate(cert, key)
	return err
}

// Load returns the stored client certificate. Leaf is always populated.
// A missing identity directory or either file returns errors.Is(err, os.ErrNotExist).
func Load(dir string) (tls.Certificate, error) {
	if dir == "" {
		return tls.Certificate{}, errors.New("agent identity directory is empty")
	}
	certPEM, err := os.ReadFile(filepath.Join(dir, certFile))
	if err != nil {
		return tls.Certificate{}, mapNotExist(err)
	}
	keyPEM, err := os.ReadFile(filepath.Join(dir, keyFile))
	if err != nil {
		return tls.Certificate{}, mapNotExist(err)
	}
	certDER, err := decodeSinglePEM(certPEM, "CERTIFICATE")
	if err != nil {
		return tls.Certificate{}, err
	}
	keyDER, err := decodePrivateKeyPEM(keyPEM)
	if err != nil {
		return tls.Certificate{}, err
	}
	cert, key, err := parseMatching(certDER, keyDER)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tlsCertificate(cert, key)
}

func parseMatching(certDER, keyDER []byte) (*x509.Certificate, crypto.PrivateKey, error) {
	if len(certDER) == 0 || len(keyDER) == 0 {
		return nil, nil, errors.New("agent identity material is incomplete")
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, nil, fmt.Errorf("parse agent certificate: %w", err)
	}
	key, err := x509.ParsePKCS8PrivateKey(keyDER)
	if err != nil {
		return nil, nil, fmt.Errorf("parse agent private key: %w", err)
	}
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, nil, errors.New("agent private key cannot sign")
	}
	if !pubEqual(cert.PublicKey, signer.Public()) {
		return nil, nil, errors.New("agent certificate does not match private key")
	}
	return cert, key, nil
}

func tlsCertificate(cert *x509.Certificate, key crypto.PrivateKey) (tls.Certificate, error) {
	if cert == nil || key == nil {
		return tls.Certificate{}, errors.New("agent leaf certificate is unset")
	}
	return tls.Certificate{
		Certificate: [][]byte{cert.Raw},
		PrivateKey:  key,
		Leaf:        cert,
	}, nil
}

func writeAtomic(path string, raw []byte, mode os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*")
	if err != nil {
		return fmt.Errorf("agent identity temp: %w", err)
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("agent identity write: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("agent identity mode: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("agent identity close: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("agent identity rename: %w", err)
	}
	cleanup = false
	return nil
}

func pemBlock(typ string, der []byte) []byte {
	var buf bytes.Buffer
	_ = pem.Encode(&buf, &pem.Block{Type: typ, Bytes: der})
	return buf.Bytes()
}

func decodeSinglePEM(raw []byte, typ string) ([]byte, error) {
	block, rest := pem.Decode(raw)
	if block == nil || block.Type != typ || len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("expected a single %s PEM block", typ)
	}
	return block.Bytes, nil
}

func decodePrivateKeyPEM(raw []byte) ([]byte, error) {
	block, rest := pem.Decode(raw)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, errors.New("expected a single private key PEM block")
	}
	switch block.Type {
	case "PRIVATE KEY":
		return block.Bytes, nil
	default:
		return nil, fmt.Errorf("unsupported private key PEM type %q", block.Type)
	}
}

func mapNotExist(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("agent identity: %w", os.ErrNotExist)
	}
	return err
}

func pubEqual(a, b any) bool {
	eq, ok := a.(interface{ Equal(crypto.PublicKey) bool })
	return ok && eq.Equal(b)
}
