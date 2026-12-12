// Package crypto implements AES-256-GCM envelope encryption for endpoint signing secrets.
//
// Each secret gets a fresh random 256-bit data key (DEK). The secret is sealed with the DEK;
// the DEK is sealed ("wrapped") with a master key (KEK) chosen by version. Only the wrapped
// DEK is stored. Rotating the master key means re-wrapping DEKs, not re-encrypting secrets,
// and the KeyWrapper interface is the seam where a cloud KMS can replace the env key.
package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
)

// KeyWrapper wraps and unwraps data keys. LocalKEK implements it with keys from env;
// a KMS-backed implementation would call the provider's Encrypt/Decrypt.
type KeyWrapper interface {
	Wrap(dek []byte) (wrapped []byte, version int, err error)
	Unwrap(wrapped []byte, version int) ([]byte, error)
}

// LocalKEK holds master keys by version and wraps with the current one.
type LocalKEK struct {
	keys    map[int][]byte
	current int
}

func NewLocalKEK(keys map[int][]byte, current int) (*LocalKEK, error) {
	for v, k := range keys {
		if len(k) != 32 {
			return nil, fmt.Errorf("master key v%d must be 32 bytes", v)
		}
	}
	if _, ok := keys[current]; !ok {
		return nil, fmt.Errorf("current master key v%d missing", current)
	}
	return &LocalKEK{keys: keys, current: current}, nil
}

func (l *LocalKEK) Wrap(dek []byte) ([]byte, int, error) {
	out, err := seal(l.keys[l.current], dek, []byte("hookline-dek"))
	return out, l.current, err
}

func (l *LocalKEK) Unwrap(wrapped []byte, version int) ([]byte, error) {
	k, ok := l.keys[version]
	if !ok {
		return nil, fmt.Errorf("master key v%d not configured", version)
	}
	return open(k, wrapped, []byte("hookline-dek"))
}

// Envelope encrypts and decrypts secrets.
type Envelope struct{ kek KeyWrapper }

func NewEnvelope(kek KeyWrapper) *Envelope { return &Envelope{kek: kek} }

// Sealed is what gets persisted in endpoint_secrets.
type Sealed struct {
	Ciphertext []byte
	Nonce      []byte
	WrappedDEK []byte
	KeyVersion int
}

// Encrypt seals plaintext. aad binds the ciphertext to its owner (the endpoint ID), so a
// ciphertext copied onto another endpoint's row fails to decrypt.
func (e *Envelope) Encrypt(plaintext, aad []byte) (Sealed, error) {
	dek := make([]byte, 32)
	if _, err := rand.Read(dek); err != nil {
		return Sealed{}, err
	}
	gcm, err := newGCM(dek)
	if err != nil {
		return Sealed{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return Sealed{}, err
	}
	ct := gcm.Seal(nil, nonce, plaintext, aad)
	wrapped, ver, err := e.kek.Wrap(dek)
	if err != nil {
		return Sealed{}, err
	}
	return Sealed{Ciphertext: ct, Nonce: nonce, WrappedDEK: wrapped, KeyVersion: ver}, nil
}

func (e *Envelope) Decrypt(s Sealed, aad []byte) ([]byte, error) {
	dek, err := e.kek.Unwrap(s.WrappedDEK, s.KeyVersion)
	if err != nil {
		return nil, err
	}
	gcm, err := newGCM(dek)
	if err != nil {
		return nil, err
	}
	if len(s.Nonce) != gcm.NonceSize() {
		return nil, errors.New("invalid nonce length")
	}
	return gcm.Open(nil, s.Nonce, s.Ciphertext, aad)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal/open prepend the nonce to the ciphertext; used for wrapping DEKs.
func seal(key, plaintext, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, aad), nil
}

func open(key, data, aad []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	if len(data) < gcm.NonceSize() {
		return nil, errors.New("wrapped key too short")
	}
	return gcm.Open(nil, data[:gcm.NonceSize()], data[gcm.NonceSize():], aad)
}
