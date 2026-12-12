package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	AccessTTL  = 15 * time.Minute
	RefreshTTL = 30 * 24 * time.Hour
	issuer     = "hookline"
)

// AccessClaims is the JWT body. Role is deliberately NOT included: the membership row is
// read on every request, so a demotion or removal takes effect immediately.
type AccessClaims struct {
	TenantID string `json:"tid"`
	jwt.RegisteredClaims
}

// Signer issues and verifies HS256 access tokens.
type Signer struct {
	key []byte
	now func() time.Time
}

func NewSigner(key []byte) *Signer { return &Signer{key: key, now: time.Now} }

func (s *Signer) Issue(userID, tenantID uuid.UUID) (string, time.Time, error) {
	now := s.now()
	exp := now.Add(AccessTTL)
	claims := AccessClaims{
		TenantID: tenantID.String(),
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    issuer,
			Subject:   userID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        uuid.NewString(),
		},
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
	return tok, exp, err
}

// Verify parses tok, pinning the algorithm to HS256 (prevents alg=none / key confusion).
func (s *Signer) Verify(tok string) (userID, tenantID uuid.UUID, err error) {
	var c AccessClaims
	_, err = jwt.ParseWithClaims(tok, &c, func(t *jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithIssuer(issuer), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	if userID, err = uuid.Parse(c.Subject); err != nil {
		return uuid.Nil, uuid.Nil, errors.New("invalid subject")
	}
	if tenantID, err = uuid.Parse(c.TenantID); err != nil {
		return uuid.Nil, uuid.Nil, errors.New("invalid tenant")
	}
	return userID, tenantID, nil
}

// NewOpaqueToken returns a random URL-safe token and its SHA-256 hash for storage. Refresh
// tokens and CSRF tokens use it. A 256-bit random token does not need a slow hash.
func NewOpaqueToken() (token string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return "", nil, err
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

func HashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

// API keys look like hl_live_<prefix>_<secret>. The prefix is stored in clear (unique, used
// for lookup and display); only SHA-256(full key) is stored. The fixed hl_live_ marker lets
// secret scanners detect leaked keys.
const apiKeyMarker = "hl_live_"

type APIKey struct {
	Full   string // shown to the user exactly once
	Prefix string
	Hash   []byte
}

func NewAPIKey() (APIKey, error) {
	p := make([]byte, 4)
	s := make([]byte, 24)
	if _, err := rand.Read(p); err != nil {
		return APIKey{}, err
	}
	if _, err := rand.Read(s); err != nil {
		return APIKey{}, err
	}
	prefix := hex.EncodeToString(p)
	full := fmt.Sprintf("%s%s_%s", apiKeyMarker, prefix, base64.RawURLEncoding.EncodeToString(s))
	return APIKey{Full: full, Prefix: prefix, Hash: HashToken(full)}, nil
}

// ParseAPIKey extracts the lookup prefix from a presented key. It does not verify it.
func ParseAPIKey(key string) (prefix string, ok bool) {
	if !strings.HasPrefix(key, apiKeyMarker) {
		return "", false
	}
	rest := strings.TrimPrefix(key, apiKeyMarker)
	prefix, secret, found := strings.Cut(rest, "_")
	if !found || len(prefix) != 8 || len(secret) < 16 {
		return "", false
	}
	return prefix, true
}

func IsAPIKey(bearer string) bool { return strings.HasPrefix(bearer, apiKeyMarker) }

// Known scopes. Dashboard users (JWT) are governed by roles; API keys by scopes.
const (
	ScopeMessagesWrite = "messages:write"
	ScopeMessagesRead  = "messages:read"
	ScopeConfigRead    = "config:read"
	ScopeConfigWrite   = "config:write"
)

var AllScopes = []string{ScopeMessagesWrite, ScopeMessagesRead, ScopeConfigRead, ScopeConfigWrite}

func ValidScope(s string) bool {
	for _, k := range AllScopes {
		if k == s {
			return true
		}
	}
	return false
}
