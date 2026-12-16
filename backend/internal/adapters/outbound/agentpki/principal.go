// Package agentpki binds a verified client certificate to a private agent.
package agentpki

import (
	"bytes"
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

var errPrincipal = errors.New("invalid agent certificate identity")

// Encode each identifier separately: owner IDs may contain URI delimiters.
func principalURI(ownerID, agentID string) (*url.URL, error) {
	for _, id := range []string{ownerID, agentID} {
		if strings.TrimSpace(id) == "" || !utf8.ValidString(id) || strings.IndexFunc(id, unicode.IsControl) >= 0 {
			return nil, errPrincipal
		}
	}
	encode := base64.RawURLEncoding.EncodeToString
	return &url.URL{
		Scheme: "heimdall", Host: "agent",
		Path: "/" + encode([]byte(ownerID)) + "/" + encode([]byte(agentID)),
	}, nil
}

// Principal extracts the sole identity from a TLS-verified client leaf.
// The caller must verify the chain and enforce expiration and revocation.
func Principal(cert *x509.Certificate) (ownerID, agentID string, err error) {
	if cert == nil || len(cert.Raw) == 0 || cert.IsCA ||
		len(cert.ExtKeyUsage) != 1 || cert.ExtKeyUsage[0] != x509.ExtKeyUsageClientAuth ||
		len(cert.UnknownExtKeyUsage) != 0 || len(cert.URIs) != 1 || cert.URIs[0] == nil {
		return "", "", errPrincipal
	}
	a, b, ok := strings.Cut(strings.TrimPrefix(cert.URIs[0].Path, "/"), "/")
	owner, ownerErr := base64.RawURLEncoding.DecodeString(a)
	agent, agentErr := base64.RawURLEncoding.DecodeString(b)
	if !ok || ownerErr != nil || agentErr != nil {
		return "", "", errPrincipal
	}
	uri, err := principalURI(string(owner), string(agent))
	if err != nil || uri.String() != cert.URIs[0].String() {
		return "", "", errPrincipal
	}
	// Compare the full SAN extension: crypto/x509 omits unsupported GeneralName
	// types and net/url can normalize a noncanonical wire representation.
	expected, err := asn1.Marshal([]asn1.RawValue{{
		Class: asn1.ClassContextSpecific, Tag: 6, Bytes: []byte(uri.String()),
	}})
	if err != nil {
		return "", "", errPrincipal
	}
	for _, ext := range cert.Extensions {
		if ext.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 17}) && bytes.Equal(ext.Value, expected) {
			return string(owner), string(agent), nil
		}
	}
	return "", "", errPrincipal
}
