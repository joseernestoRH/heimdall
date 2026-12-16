//go:build demolab

package main

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestWriteLabPKICreatesExclusiveMaterial(t *testing.T) {
	dir := t.TempDir()
	if err := writeLabPKI(dir); err != nil {
		t.Fatal(err)
	}
	for name, mode := range map[string]os.FileMode{
		"ca.crt": 0o644, "server.crt": 0o644,
		"ca.key": 0o600, "server.key": 0o600,
	} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != mode {
			t.Fatalf("%s mode=%o want %o", name, info.Mode().Perm(), mode)
		}
	}
	ca := mustCert(t, filepath.Join(dir, "ca.crt"))
	server := mustCert(t, filepath.Join(dir, "server.crt"))
	if !ca.IsCA {
		t.Fatal("expected CA")
	}
	if err := server.CheckSignatureFrom(ca); err != nil {
		t.Fatal(err)
	}
	wantDNS := map[string]bool{"api": true, "agent-api": true, "localhost": true}
	for _, name := range server.DNSNames {
		delete(wantDNS, name)
	}
	if len(wantDNS) != 0 {
		t.Fatalf("missing DNS SANs: %v", wantDNS)
	}
	if len(server.IPAddresses) != 1 || !server.IPAddresses[0].Equal(net.ParseIP("127.0.0.1")) {
		t.Fatalf("IP SANs = %v", server.IPAddresses)
	}
	if err := writeLabPKI(dir); err == nil {
		t.Fatal("expected overwrite refusal")
	}
}

func mustCert(t *testing.T, path string) *x509.Certificate {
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
