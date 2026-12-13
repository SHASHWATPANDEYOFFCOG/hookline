// Package delivery is the worker: it claims due tasks, applies per-endpoint protection,
// signs and sends webhooks, and records results. This file holds the pure decision logic.
package delivery

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

// RetryPolicy holds the retry knobs (RETRY_BASE, RETRY_CAP, RETRY_MAX_ATTEMPTS).
type RetryPolicy struct {
	Base        time.Duration
	Cap         time.Duration
	MaxAttempts int
}

// NextDelay is "full jitter" backoff: a uniform random delay in (0, min(cap, base*2^attempt)].
// Plain exponential backoff makes every failed delivery retry at the same instants, so a
// recovering endpoint is hit by synchronised waves; full jitter spreads them out.
func NextDelay(attempt int, base, cap time.Duration, rnd *rand.Rand) time.Duration {
	ceiling := min(cap, base<<min(attempt, 20)) // bounded exponential; shift capped to avoid overflow
	if ceiling <= 0 {                           // base<<20 can overflow for huge bases
		ceiling = cap
	}
	return time.Duration(rnd.Int64N(int64(ceiling)) + 1)
}

// Classify maps an HTTP result or transport error to an attempt outcome.
func Classify(statusCode int, err error) store.AttemptOutcome {
	if err != nil {
		var dnsErr *net.DNSError
		var certErr *tls.CertificateVerificationError
		var recordErr tls.RecordHeaderError
		var unknownAuth x509.UnknownAuthorityError
		var hostErr x509.HostnameError
		var netErr net.Error
		switch {
		case errors.Is(err, ssrf.ErrBlocked):
			return store.AttemptOutcomeSsrfBlocked
		case errors.As(err, &dnsErr):
			return store.AttemptOutcomeDnsError
		case errors.As(err, &certErr), errors.As(err, &recordErr), errors.As(err, &unknownAuth), errors.As(err, &hostErr):
			return store.AttemptOutcomeTlsError
		case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
			return store.AttemptOutcomeTimeout
		default:
			return store.AttemptOutcomeConnectionError
		}
	}
	switch {
	case statusCode >= 200 && statusCode < 300:
		return store.AttemptOutcomeSuccess
	case statusCode >= 400 && statusCode < 500:
		return store.AttemptOutcomeHttp4xx
	default: // 1xx, 3xx (redirects are never followed) and 5xx are failures
		return store.AttemptOutcomeHttp5xx
	}
}

// Decision is what happens to a task after one attempt.
type Decision struct {
	Status          store.TaskStatus
	NextAttemptAt   time.Time
	DisableEndpoint bool // 410 Gone
}

// Decide applies the spec's outcome rules. attemptNo is 1-based (the attempt just made).
func Decide(p RetryPolicy, outcome store.AttemptOutcome, statusCode int, retryAfter string,
	attemptNo int, now time.Time, rnd *rand.Rand) Decision {
	if outcome == store.AttemptOutcomeSuccess {
		return Decision{Status: store.TaskStatusSucceeded, NextAttemptAt: now}
	}
	if statusCode == http.StatusGone {
		return Decision{Status: store.TaskStatusDead, NextAttemptAt: now, DisableEndpoint: true}
	}
	if attemptNo >= p.MaxAttempts {
		return Decision{Status: store.TaskStatusDead, NextAttemptAt: now}
	}
	delay := NextDelay(attemptNo, p.Base, p.Cap, rnd)
	if statusCode == http.StatusTooManyRequests || statusCode == http.StatusServiceUnavailable {
		if ra, ok := ParseRetryAfter(retryAfter, now); ok {
			delay = min(max(ra, time.Second), p.Cap) // honour Retry-After, up to the cap
		}
	}
	return Decision{Status: store.TaskStatusPending, NextAttemptAt: now.Add(delay)}
}

// ParseRetryAfter accepts delta-seconds or an HTTP-date.
func ParseRetryAfter(v string, now time.Time) (time.Duration, bool) {
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
		return time.Duration(secs) * time.Second, true
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := t.Sub(now); d > 0 {
			return d, true
		}
		return 0, true
	}
	return 0, false
}
