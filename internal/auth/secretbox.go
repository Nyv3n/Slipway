package auth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
)

const secretKeySize = 32

// SecretBox encrypts listener secrets (webhook URLs, signing keys) at rest with AES-256-GCM.
// The key lives in its own 0600 file next to the database. This protects against a leaked database
// file; it is not a defense against someone with full access to the data volume.
type SecretBox struct {
	aead cipher.AEAD
}

// OpenSecretBox loads the key at path, generating it on first start.
func OpenSecretBox(path string) (*SecretBox, error) {
	key, err := os.ReadFile(path) //nolint:gosec // path comes from operator configuration, not request input
	switch {
	case errors.Is(err, fs.ErrNotExist):
		key = make([]byte, secretKeySize)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		// O_EXCL: never overwrite an existing key (that would make stored secrets unreadable).
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // operator-configured path
		if err != nil {
			return nil, fmt.Errorf("secretbox: create key: %w", err)
		}
		if _, err := f.Write(key); err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("secretbox: write key: %w", err)
		}
		if err := f.Sync(); err != nil {
			_ = f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, fmt.Errorf("secretbox: read key: %w", err)
	}
	if len(key) != secretKeySize {
		return nil, fmt.Errorf("secretbox: key file %s has %d bytes, want %d", path, len(key), secretKeySize)
	}
	return newSecretBox(key)
}

func newSecretBox(key []byte) (*SecretBox, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &SecretBox{aead: aead}, nil
}

// Seal encrypts plaintext; aad binds the ciphertext to its owner (e.g. the listener name) so it
// cannot be swapped between rows.
func (b *SecretBox) Seal(plaintext, aad []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize(), b.aead.NonceSize()+len(plaintext)+b.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plaintext, aad), nil
}

// Open decrypts a value produced by Seal with the same aad.
func (b *SecretBox) Open(sealed, aad []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(sealed) < n+b.aead.Overhead() {
		return nil, errors.New("secretbox: ciphertext too short")
	}
	return b.aead.Open(nil, sealed[:n], sealed[n:], aad)
}
