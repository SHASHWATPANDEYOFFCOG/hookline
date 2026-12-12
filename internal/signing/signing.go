// Package signing implements Standard Webhooks (https://www.standardwebhooks.com) HMAC
// signatures. Signed content is "{webhook-id}.{webhook-timestamp}.{raw body}"; each
// signature is "v1," + base64(HMAC-SHA256(secret, content)). Several signatures may be sent
// space-separated, which is how secret rotation works without downtime.
package signing

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"strings"
	"time"
)

const (
	SecretPrefix     = "whsec_"
	HeaderID         = "webhook-id"
	HeaderTimestamp  = "webhook-timestamp"
	HeaderSignature  = "webhook-signature"
	DefaultTolerance = 5 * time.Minute
)

var (
	ErrNoMatch       = errors.New("no matching signature")
	ErrBadTimestamp  = errors.New("invalid webhook-timestamp")
	ErrTooOld        = errors.New("webhook timestamp too old")
	ErrTooNew        = errors.New("webhook timestamp too far in the future")
	ErrMissingHeader = errors.New("missing webhook headers")
	ErrBadSecret     = errors.New("invalid signing secret")
)

// NewSecret returns a new random secret in whsec_<base64(24 bytes)> form.
func NewSecret() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return SecretPrefix + base64.StdEncoding.EncodeToString(b), nil
}

// DecodeSecret returns the raw key bytes of a whsec_ secret.
func DecodeSecret(secret string) ([]byte, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, SecretPrefix))
	if err != nil || len(key) == 0 {
		return nil, ErrBadSecret
	}
	return key, nil
}

// Sign returns the "v1,<base64>" signature for one key.
func Sign(key []byte, msgID string, ts time.Time, body []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(msgID))
	mac.Write([]byte{'.'})
	mac.Write([]byte(strconv.FormatInt(ts.Unix(), 10)))
	mac.Write([]byte{'.'})
	mac.Write(body)
	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// SignAll signs with every key (newest first) and joins them space-separated, as sent in the
// webhook-signature header during a rotation window.
func SignAll(keys [][]byte, msgID string, ts time.Time, body []byte) string {
	sigs := make([]string, 0, len(keys))
	for _, k := range keys {
		sigs = append(sigs, Sign(k, msgID, ts, body))
	}
	return strings.Join(sigs, " ")
}

// Verify checks a received webhook. It accepts if any v1 signature in header matches key,
// comparing in constant time, and rejects timestamps outside tolerance either way.
func Verify(key []byte, msgID, tsHeader, sigHeader string, body []byte, now time.Time, tolerance time.Duration) error {
	if msgID == "" || tsHeader == "" || sigHeader == "" {
		return ErrMissingHeader
	}
	sec, err := strconv.ParseInt(tsHeader, 10, 64)
	if err != nil {
		return ErrBadTimestamp
	}
	ts := time.Unix(sec, 0)
	if now.Sub(ts) > tolerance {
		return ErrTooOld
	}
	if ts.After(now.Add(tolerance)) {
		return ErrTooNew
	}
	expected := []byte(Sign(key, msgID, ts, body))
	for _, candidate := range strings.Split(sigHeader, " ") {
		if !strings.HasPrefix(candidate, "v1,") {
			continue
		}
		if hmac.Equal([]byte(candidate), expected) {
			return nil
		}
	}
	return ErrNoMatch
}
