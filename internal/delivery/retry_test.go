package delivery

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"testing"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

func rng() *rand.Rand { return rand.New(rand.NewPCG(1, 2)) }

func TestNextDelayBounds(t *testing.T) {
	base, cap := 5*time.Second, 4*time.Hour
	r := rng()
	for attempt := 0; attempt <= 40; attempt++ {
		ceiling := min(cap, base<<min(attempt, 20))
		for i := 0; i < 500; i++ {
			d := NextDelay(attempt, base, cap, r)
			if d <= 0 || d > ceiling {
				t.Fatalf("attempt %d: delay %v outside (0, %v]", attempt, d, ceiling)
			}
		}
	}
}

// TestNextDelayDistribution checks full jitter is roughly uniform over (0, ceiling]:
// the mean should be close to ceiling/2 and each decile should hold ~10% of samples.
func TestNextDelayDistribution(t *testing.T) {
	base, cap := 5*time.Second, 4*time.Hour
	ceiling := base << 3 // attempt 3 -> 40 s
	r := rng()
	const n = 100_000
	var sum float64
	var deciles [10]int
	for i := 0; i < n; i++ {
		d := NextDelay(3, base, cap, r)
		sum += float64(d)
		idx := int(float64(d-1) / float64(ceiling) * 10)
		deciles[min(idx, 9)]++
	}
	mean := sum / n / float64(ceiling)
	if mean < 0.48 || mean > 0.52 {
		t.Fatalf("mean/ceiling = %.3f, want ~0.5", mean)
	}
	for i, c := range deciles {
		if frac := float64(c) / n; frac < 0.09 || frac > 0.11 {
			t.Errorf("decile %d holds %.3f of samples, want ~0.10", i, frac)
		}
	}
}

func TestNextDelayHugeBaseDoesNotOverflow(t *testing.T) {
	d := NextDelay(20, 1000*time.Hour, 4*time.Hour, rng())
	if d <= 0 || d > 4*time.Hour {
		t.Fatalf("overflow produced %v", d)
	}
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

func TestClassify(t *testing.T) {
	cases := []struct {
		code int
		err  error
		want store.AttemptOutcome
	}{
		{200, nil, store.AttemptOutcomeSuccess},
		{204, nil, store.AttemptOutcomeSuccess},
		{301, nil, store.AttemptOutcomeHttp5xx},
		{400, nil, store.AttemptOutcomeHttp4xx},
		{410, nil, store.AttemptOutcomeHttp4xx},
		{429, nil, store.AttemptOutcomeHttp4xx},
		{500, nil, store.AttemptOutcomeHttp5xx},
		{503, nil, store.AttemptOutcomeHttp5xx},
		{0, fmt.Errorf("dial: %w", ssrf.ErrBlocked), store.AttemptOutcomeSsrfBlocked},
		{0, &net.DNSError{Err: "no such host", Name: "x.invalid"}, store.AttemptOutcomeDnsError},
		{0, x509.UnknownAuthorityError{}, store.AttemptOutcomeTlsError},
		{0, context.DeadlineExceeded, store.AttemptOutcomeTimeout},
		{0, &net.OpError{Op: "read", Err: timeoutErr{}}, store.AttemptOutcomeTimeout},
		{0, errors.New("connection refused"), store.AttemptOutcomeConnectionError},
	}
	for _, c := range cases {
		if got := Classify(c.code, c.err); got != c.want {
			t.Errorf("Classify(%d, %v) = %s, want %s", c.code, c.err, got, c.want)
		}
	}
}

func TestDecide(t *testing.T) {
	p := RetryPolicy{Base: 5 * time.Second, Cap: 4 * time.Hour, MaxAttempts: 10}
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	r := rng()

	if d := Decide(p, store.AttemptOutcomeSuccess, 200, "", 1, now, r); d.Status != store.TaskStatusSucceeded {
		t.Fatalf("2xx: %+v", d)
	}
	if d := Decide(p, store.AttemptOutcomeHttp4xx, 410, "", 1, now, r); d.Status != store.TaskStatusDead || !d.DisableEndpoint {
		t.Fatalf("410 must dead-letter and disable: %+v", d)
	}
	if d := Decide(p, store.AttemptOutcomeHttp5xx, 500, "", 10, now, r); d.Status != store.TaskStatusDead {
		t.Fatalf("last attempt must dead-letter: %+v", d)
	}
	d := Decide(p, store.AttemptOutcomeHttp5xx, 500, "", 3, now, r)
	if d.Status != store.TaskStatusPending || !d.NextAttemptAt.After(now) || d.NextAttemptAt.Sub(now) > 40*time.Second {
		t.Fatalf("5xx retry: %+v", d)
	}
	if d := Decide(p, store.AttemptOutcomeHttp4xx, 429, "120", 1, now, r); d.NextAttemptAt.Sub(now) != 120*time.Second {
		t.Fatalf("429 must honour Retry-After: %v", d.NextAttemptAt.Sub(now))
	}
	if d := Decide(p, store.AttemptOutcomeHttp5xx, 503, "999999", 1, now, r); d.NextAttemptAt.Sub(now) != p.Cap {
		t.Fatalf("Retry-After must be capped: %v", d.NextAttemptAt.Sub(now))
	}
	httpDate := now.Add(90 * time.Second).UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")
	if d := Decide(p, store.AttemptOutcomeHttp5xx, 503, httpDate, 1, now, r); d.NextAttemptAt.Sub(now) != 90*time.Second {
		t.Fatalf("HTTP-date Retry-After: %v", d.NextAttemptAt.Sub(now))
	}
	if d := Decide(p, store.AttemptOutcomeTimeout, 0, "", 2, now, r); d.Status != store.TaskStatusPending {
		t.Fatalf("timeouts retry: %+v", d)
	}
}
