//go:build demolab

package agentpki

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/url"
	"time"
)

// Issuer signs agent credentials only in the isolated Demo Lab.
type Issuer struct {
	ca  *x509.Certificate
	key crypto.PrivateKey
}

// NewIssuer loads the lab CA and checks that its private key matches.
func NewIssuer(caFile, keyFile string) (*Issuer, error) {
	pair, err := tls.LoadX509KeyPair(caFile, keyFile)
	if err != nil {
		return nil, errors.New("cannot load lab CA key pair")
	}
	ca, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil || !ca.BasicConstraintsValid || !ca.IsCA || ca.KeyUsage&x509.KeyUsageCertSign == 0 {
		return nil, errors.New("invalid lab signing CA")
	}
	return &Issuer{ca: ca, key: pair.PrivateKey}, nil
}

// Issue uses only the verified public key from the CSR. Both identifiers
// must come from the authorized enrollment or renewal, never from the CSR.
func (i *Issuer) Issue(ctx context.Context, ownerID, agentID string, csrDER []byte, now time.Time) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	start := now.UTC().Truncate(time.Second)
	end := start.Add(24 * time.Hour)
	if i == nil || i.ca == nil || start.Before(i.ca.NotBefore) || end.After(i.ca.NotAfter) {
		return nil, errors.New("lab CA unavailable for requested validity period")
	}
	uri, err := principalURI(ownerID, agentID)
	if err != nil {
		return nil, err
	}
	if len(csrDER) > 64<<10 {
		return nil, errors.New("agent certificate request too large")
	}
	csr, err := x509.ParseCertificateRequest(csrDER)
	if err != nil || csr.SignatureAlgorithm == x509.SHA1WithRSA || csr.SignatureAlgorithm == x509.ECDSAWithSHA1 {
		return nil, errors.New("invalid agent certificate request")
	}
	if key, ok := csr.PublicKey.(*rsa.PublicKey); ok && (key.N.BitLen() < 2048 || key.N.BitLen() > 4096) {
		return nil, errors.New("unsupported agent RSA key size")
	}
	if err := csr.CheckSignature(); err != nil {
		return nil, errors.New("invalid agent certificate request signature")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	leaf := &x509.Certificate{
		NotBefore: start, NotAfter: end,
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		URIs:                  []*url.URL{uri},
	}
	return x509.CreateCertificate(rand.Reader, leaf, i.ca, csr.PublicKey, i.key)
}
