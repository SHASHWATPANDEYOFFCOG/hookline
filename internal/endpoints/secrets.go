// Package endpoints manages endpoint signing secrets: creation, rotation with a 24 h
// overlap, reveal, and loading the active keys the worker signs with.
package endpoints

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/crypto"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/signing"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

// RotationOverlap is how long the previous secret keeps signing after a rotation.
const RotationOverlap = 24 * time.Hour

// Secrets wraps envelope encryption around the endpoint_secrets table.
type Secrets struct{ env *crypto.Envelope }

func NewSecrets(env *crypto.Envelope) *Secrets { return &Secrets{env: env} }

// aad binds a ciphertext to its endpoint.
func aad(endpointID uuid.UUID) []byte { return []byte("endpoint:" + endpointID.String()) }

// Create generates and stores a new current secret, returning its plaintext.
func (s *Secrets) Create(ctx context.Context, q *store.Queries, endpointID uuid.UUID) (string, error) {
	secret, err := signing.NewSecret()
	if err != nil {
		return "", err
	}
	sealed, err := s.env.Encrypt([]byte(secret), aad(endpointID))
	if err != nil {
		return "", err
	}
	_, err = q.InsertEndpointSecret(ctx, store.InsertEndpointSecretParams{EndpointID: endpointID,
		Ciphertext: sealed.Ciphertext, Nonce: sealed.Nonce, WrappedDek: sealed.WrappedDEK, KeyVersion: int32(sealed.KeyVersion)})
	return secret, err
}

// Rotate schedules the current secret(s) to expire after the overlap and creates a new one.
// Call inside a transaction so both steps commit together.
func (s *Secrets) Rotate(ctx context.Context, q *store.Queries, endpointID uuid.UUID, now time.Time) (string, time.Time, error) {
	expires := now.Add(RotationOverlap)
	if err := q.ExpireCurrentSecrets(ctx, store.ExpireCurrentSecretsParams{EndpointID: endpointID, ExpiresAt: &expires}); err != nil {
		return "", time.Time{}, err
	}
	secret, err := s.Create(ctx, q, endpointID)
	return secret, expires, err
}

// ActiveSecret is a decrypted secret still valid for signing.
type ActiveSecret struct {
	Secret    string
	CreatedAt time.Time
	ExpiresAt *time.Time
}

// Active returns all secrets still valid, newest first.
func (s *Secrets) Active(ctx context.Context, q *store.Queries, endpointID uuid.UUID) ([]ActiveSecret, error) {
	rows, err := q.ListActiveSecrets(ctx, endpointID)
	if err != nil {
		return nil, err
	}
	out := make([]ActiveSecret, 0, len(rows))
	for _, r := range rows {
		pt, err := s.env.Decrypt(crypto.Sealed{Ciphertext: r.Ciphertext, Nonce: r.Nonce,
			WrappedDEK: r.WrappedDek, KeyVersion: int(r.KeyVersion)}, aad(endpointID))
		if err != nil {
			return nil, err
		}
		out = append(out, ActiveSecret{Secret: string(pt), CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt})
	}
	return out, nil
}

// ErrNoSecret means an endpoint has no valid secret (should not happen: one is created
// with every endpoint).
var ErrNoSecret = errors.New("endpoint has no active signing secret")

// SigningKeys returns the raw HMAC keys, newest first, for the webhook-signature header.
func (s *Secrets) SigningKeys(ctx context.Context, q *store.Queries, endpointID uuid.UUID) ([][]byte, error) {
	act, err := s.Active(ctx, q, endpointID)
	if err != nil {
		return nil, err
	}
	if len(act) == 0 {
		return nil, ErrNoSecret
	}
	keys := make([][]byte, 0, len(act))
	for _, a := range act {
		k, err := signing.DecodeSecret(a.Secret)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return keys, nil
}
