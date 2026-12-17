package localseal_test

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/joseernestoRH/heimdall/backend/internal/adapters/outbound/localseal"
)

func TestSealRoundTripAndFileKey(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "envelope.key")
	env, err := localseal.NewFromFile(path, true)
	if err != nil {
		t.Fatal(err)
	}
	ct, err := env.Seal([]byte("Bearer secret-token"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ct, []byte("secret-token")) {
		t.Fatal("plaintext leaked into ciphertext")
	}
	pt, err := env.Open(ct)
	if err != nil || string(pt) != "Bearer secret-token" {
		t.Fatalf("open=%q err=%v", pt, err)
	}
	env2, err := localseal.NewFromFile(path, false)
	if err != nil {
		t.Fatal(err)
	}
	pt2, err := env2.Open(ct)
	if err != nil || string(pt2) != "Bearer secret-token" {
		t.Fatal(err)
	}
}
