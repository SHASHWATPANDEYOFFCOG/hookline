// Package verify checks Hookline (Standard Webhooks) signatures on the receiving side.
// It has no dependencies: go get github.com/SHASHWATPANDEYOFFCOG/hookline/sdk/verify-go@main
//
//	err := verify.Request(r, body, []string{os.Getenv("HOOKLINE_SECRET")})
//
// Deduplicate on the webhook-id header: delivery is at-least-once.
package verify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Tolerance is the maximum clock difference accepted (replay protection).
const Tolerance = 5 * time.Minute

var (
	ErrMissingHeaders = errors.New("verify: missing webhook-id, webhook-timestamp or webhook-signature")
	ErrTimestamp      = errors.New("verify: timestamp outside tolerance")
	ErrSignature      = errors.New("verify: no valid signature")
	ErrSecret         = errors.New("verify: secret must be whsec_<base64>")
)

// Verify checks one delivery. secrets may hold the current and previous secret during a
// rotation; any match is accepted. Comparison is constant-time.
func Verify(body []byte, id, timestamp, signature string, secrets []string, now time.Time) error {
	if id == "" || timestamp == "" || signature == "" {
		return ErrMissingHeaders
	}
	sec, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrTimestamp
	}
	if d := now.Sub(time.Unix(sec, 0)); d > Tolerance || d < -Tolerance {
		return ErrTimestamp
	}
	for _, s := range secrets {
		key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, "whsec_"))
		if err != nil || len(key) == 0 {
			return ErrSecret
		}
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(id + "." + timestamp + "."))
		mac.Write(body)
		want := []byte("v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		for _, got := range strings.Split(signature, " ") {
			if hmac.Equal([]byte(got), want) {
				return nil
			}
		}
	}
	return ErrSignature
}

// Request verifies an *http.Request whose body has already been read into body.
func Request(r *http.Request, body []byte, secrets []string) error {
	return Verify(body, r.Header.Get("webhook-id"), r.Header.Get("webhook-timestamp"), r.Header.Get("webhook-signature"), secrets, time.Now())
}
