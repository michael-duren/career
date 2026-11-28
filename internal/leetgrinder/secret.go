package leetgrinder

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
)

// ErrNoSecretKey means LEETGRINDER_SECRET_KEY is unset in production.
var ErrNoSecretKey = errors.New("LEETGRINDER_SECRET_KEY is not configured")

// Errors for a malformed key or ciphertext.
var (
	errSecretKeyLength = errors.New("leetgrinder secret key must be 32 bytes")
	errCiphertextShort = errors.New("ciphertext is too short")
)

// SecretBox encrypts small secrets, such as the ntfy token, with AES-256-GCM.
// Ciphertexts are nonce-prefixed.
type SecretBox struct{ aead cipher.AEAD }

// NewSecretBox takes the 32-byte key from config.Config.LeetgrinderSecretKey.
func NewSecretBox(key []byte) (*SecretBox, error) {
	if len(key) == 0 {
		return nil, ErrNoSecretKey
	}
	if len(key) != 32 {
		return nil, errSecretKeyLength
	}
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

// Seal encrypts plaintext under a fresh random nonce.
func (b *SecretBox) Seal(plaintext []byte) ([]byte, error) {
	nonce := make([]byte, b.aead.NonceSize(), b.aead.NonceSize()+len(plaintext)+b.aead.Overhead())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return b.aead.Seal(nonce, nonce, plaintext, nil), nil
}

// Open decrypts a ciphertext made by Seal.
func (b *SecretBox) Open(ciphertext []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(ciphertext) < n+b.aead.Overhead() {
		return nil, errCiphertextShort
	}
	return b.aead.Open(nil, ciphertext[:n], ciphertext[n:], nil)
}
