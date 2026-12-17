package localseal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
)

// Envelope is a Demo Lab / local AES-GCM seal using a file-backed key.
// Not a KMS; production must replace with a managed envelope.
type Envelope struct {
	gcm cipher.AEAD
}

// NewFromFile loads a 32-byte key from path (created if missing when create=true).
func NewFromFile(path string, create bool) (*Envelope, error) {
	key, err := readOrCreateKey(path, create)
	if err != nil {
		return nil, err
	}
	return New(key)
}

// New builds an envelope from a 16/24/32-byte AES key.
func New(key []byte) (*Envelope, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Envelope{gcm: gcm}, nil
}

// Seal encrypts plaintext; ciphertext is nonce||sealed.
func (e *Envelope) Seal(plaintext []byte) ([]byte, error) {
	if e == nil || e.gcm == nil {
		return nil, errors.New("seal not configured")
	}
	nonce := make([]byte, e.gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return e.gcm.Seal(nonce, nonce, plaintext, nil), nil
}

// Open decrypts ciphertext produced by Seal.
func (e *Envelope) Open(ciphertext []byte) ([]byte, error) {
	if e == nil || e.gcm == nil {
		return nil, errors.New("seal not configured")
	}
	ns := e.gcm.NonceSize()
	if len(ciphertext) < ns {
		return nil, errors.New("ciphertext too short")
	}
	nonce, rest := ciphertext[:ns], ciphertext[ns:]
	return e.gcm.Open(nil, nonce, rest, nil)
}

func readOrCreateKey(path string, create bool) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err == nil {
		if len(b) != 32 {
			return nil, fmt.Errorf("envelope key must be 32 bytes")
		}
		return b, nil
	}
	if !create || !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := os.WriteFile(path, key, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}
