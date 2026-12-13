package auth

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

var fastArgon = Argon2Params{Memory: 1024, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func TestPasswordRoundTrip(t *testing.T) {
	h, err := HashPassword("correct horse battery staple", fastArgon)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=1024,t=1,p=1$") {
		t.Fatalf("unexpected encoding %q", h)
	}
	if err := VerifyPassword("correct horse battery staple", h); err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if err := VerifyPassword("wrong", h); !errors.Is(err, ErrMismatch) {
		t.Fatalf("want ErrMismatch, got %v", err)
	}
	h2, _ := HashPassword("correct horse battery staple", fastArgon)
	if h == h2 {
		t.Fatal("salts must differ between hashes")
	}
}

func TestVerifyRejectsGarbage(t *testing.T) {
	for _, bad := range []string{"", "$bcrypt$x", "$argon2id$v=19$m=x$a$b", "$argon2id$v=1$m=1,t=1,p=1$YQ$YQ"} {
		if VerifyPassword("x", bad) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestJWT(t *testing.T) {
	s := NewSigner([]byte(strings.Repeat("k", 32)))
	u, tn := uuid.New(), uuid.New()
	tok, exp, err := s.Issue(u, tn)
	if err != nil || time.Until(exp) > AccessTTL+time.Second {
		t.Fatalf("issue: %v exp=%v", err, exp)
	}
	gu, gt, err := s.Verify(tok)
	if err != nil || gu != u || gt != tn {
		t.Fatalf("verify: %v %v %v", err, gu, gt)
	}

	// Expired.
	s.now = func() time.Time { return time.Now().Add(AccessTTL + time.Minute) }
	if _, _, err := s.Verify(tok); err == nil {
		t.Fatal("expired token accepted")
	}
	s.now = time.Now

	// Wrong key.
	if _, _, err := NewSigner([]byte(strings.Repeat("x", 32))).Verify(tok); err == nil {
		t.Fatal("token signed with another key accepted")
	}

	// alg=none must be rejected.
	none := jwt.NewWithClaims(jwt.SigningMethodNone, AccessClaims{TenantID: tn.String(),
		RegisteredClaims: jwt.RegisteredClaims{Issuer: issuer, Subject: u.String(), ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour))}})
	nt, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, _, err := s.Verify(nt); err == nil {
		t.Fatal("alg=none accepted")
	}
}

func TestAPIKeyFormat(t *testing.T) {
	k, err := NewAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	prefix, ok := ParseAPIKey(k.Full)
	if !ok || prefix != k.Prefix || !IsAPIKey(k.Full) {
		t.Fatalf("parse failed for %q", k.Full)
	}
	if string(HashToken(k.Full)) != string(k.Hash) {
		t.Fatal("hash mismatch")
	}
	for _, bad := range []string{"hl_test_abcd1234_x", "hl_live_short_secretsecretsecret", "hl_live_abcd1234", "Bearer x"} {
		if _, ok := ParseAPIKey(bad); ok {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestOpaqueTokens(t *testing.T) {
	a, ha, _ := NewOpaqueToken()
	b, _, _ := NewOpaqueToken()
	if a == b || len(a) < 40 || string(HashToken(a)) != string(ha) {
		t.Fatal("opaque tokens must be random and hash consistently")
	}
}
