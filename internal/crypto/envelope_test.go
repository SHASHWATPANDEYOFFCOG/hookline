package crypto

import (
	"bytes"
	"testing"
)

func kek(t *testing.T) *LocalKEK {
	t.Helper()
	k, err := NewLocalKEK(map[int][]byte{1: bytes.Repeat([]byte{1}, 32), 2: bytes.Repeat([]byte{2}, 32)}, 2)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestEnvelopeRoundTrip(t *testing.T) {
	e := NewEnvelope(kek(t))
	s, err := e.Encrypt([]byte("whsec_secret"), []byte("endpoint-1"))
	if err != nil {
		t.Fatal(err)
	}
	if s.KeyVersion != 2 || bytes.Contains(s.Ciphertext, []byte("whsec_secret")) {
		t.Fatalf("bad sealed value: %+v", s)
	}
	pt, err := e.Decrypt(s, []byte("endpoint-1"))
	if err != nil || string(pt) != "whsec_secret" {
		t.Fatalf("decrypt: %v %q", err, pt)
	}
}

func TestEnvelopeTamperAndAAD(t *testing.T) {
	e := NewEnvelope(kek(t))
	s, _ := e.Encrypt([]byte("secret"), []byte("endpoint-1"))
	if _, err := e.Decrypt(s, []byte("endpoint-2")); err == nil {
		t.Fatal("ciphertext moved to another endpoint must not decrypt")
	}
	bad := s
	bad.Ciphertext = append([]byte{}, s.Ciphertext...)
	bad.Ciphertext[0] ^= 0xff
	if _, err := e.Decrypt(bad, []byte("endpoint-1")); err == nil {
		t.Fatal("tampered ciphertext accepted")
	}
	bad = s
	bad.KeyVersion = 1
	if _, err := e.Decrypt(bad, []byte("endpoint-1")); err == nil {
		t.Fatal("unwrap with wrong key version accepted")
	}
}

func TestOldKeyVersionStillDecrypts(t *testing.T) {
	old, _ := NewLocalKEK(map[int][]byte{1: bytes.Repeat([]byte{1}, 32)}, 1)
	s, _ := NewEnvelope(old).Encrypt([]byte("v1-secret"), nil)
	pt, err := NewEnvelope(kek(t)).Decrypt(s, nil) // current is v2, v1 still configured
	if err != nil || string(pt) != "v1-secret" {
		t.Fatalf("rotation compatibility broken: %v", err)
	}
}

func TestNewLocalKEKValidation(t *testing.T) {
	if _, err := NewLocalKEK(map[int][]byte{1: make([]byte, 16)}, 1); err == nil {
		t.Fatal("short key accepted")
	}
	if _, err := NewLocalKEK(map[int][]byte{1: make([]byte, 32)}, 3); err == nil {
		t.Fatal("missing current version accepted")
	}
}
