// Package ratelimit provides per-key token buckets. The Redis implementation runs the
// bucket as one atomic Lua script so every worker shares a single bucket per endpoint. If
// Redis is unreachable it falls back to a conservative in-process bucket (ADR-0005).
package ratelimit

import (
	"context"
	_ "embed"
	"errors"
	"math"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/redisgate"
)

//go:embed token_bucket.lua
var tokenBucketLua string

var tokenBucket = redis.NewScript(tokenBucketLua)

// Result of one Take: Wait is 0 when a token was taken; Remaining is whole tokens left.
type Result struct {
	Wait      time.Duration
	Remaining int
}

// Limiter takes one token from the bucket named key.
type Limiter interface {
	Take(ctx context.Context, key string, ratePerSec float64, burst int) (Result, error)
}

// Bucket is the pure token-bucket state, shared by the local limiter and the tests. The
// maths matches token_bucket.lua exactly.
type Bucket struct {
	Tokens float64
	TS     int64 // ms
}

// Take refills the bucket for elapsed time and tries to remove one token. It returns the
// wait in ms (0 when a token was taken).
func (b *Bucket) Take(rate, burst float64, nowMS int64, fresh bool) int64 {
	if fresh {
		b.Tokens, b.TS = burst, nowMS
	}
	elapsed := float64(nowMS - b.TS)
	if elapsed < 0 {
		elapsed = 0 // clock went backwards between workers; never mint negative tokens
	}
	b.Tokens = math.Min(burst, b.Tokens+elapsed*rate/1000)
	b.TS = nowMS
	if b.Tokens < 1 {
		return int64(math.Ceil((1 - b.Tokens) * 1000 / rate))
	}
	b.Tokens--
	return 0
}

// Local is an in-process limiter. Used directly in tests and as the Redis fallback.
type Local struct {
	mu      sync.Mutex
	buckets map[string]*Bucket
	now     func() time.Time
}

func NewLocal() *Local { return &Local{buckets: map[string]*Bucket{}, now: time.Now} }

func (l *Local) Take(_ context.Context, key string, rate float64, burst int) (Result, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, ok := l.buckets[key]
	if !ok {
		b = &Bucket{}
		l.buckets[key] = b
	}
	wait := b.Take(rate, float64(burst), l.now().UnixMilli(), !ok)
	return Result{Wait: time.Duration(wait) * time.Millisecond, Remaining: int(b.Tokens)}, nil
}

// Redis is the shared limiter with a local fallback.
type Redis struct {
	client   redis.Scripter
	fallback *Local
	// FallbackDivisor shrinks the local rate: with N workers each enforcing the full rate
	// locally, the endpoint could see N times its limit, so the fallback is conservative.
	FallbackDivisor int
	// OnFallback is called (for a metric) for every Take served by the fallback: with the
	// Redis error, or redisgate.ErrPresumedDown while Redis is skipped after a failure.
	OnFallback func(err error)
	now        func() time.Time
	gate       redisgate.Gate
}

func NewRedis(client redis.Scripter, fallbackDivisor int, onFallback func(error)) *Redis {
	if fallbackDivisor < 1 {
		fallbackDivisor = 1
	}
	return &Redis{client: client, fallback: NewLocal(), FallbackDivisor: fallbackDivisor, OnFallback: onFallback, now: time.Now}
}

func (r *Redis) Take(ctx context.Context, key string, rate float64, burst int) (Result, error) {
	if r.client != nil {
		err := redisgate.ErrPresumedDown
		if now := r.now(); r.gate.Try(now) {
			var res []int64
			res, err = tokenBucket.Run(ctx, r.client, []string{"hl:rl:" + key}, rate, burst, now.UnixMilli()).Int64Slice()
			if err == nil && len(res) == 2 {
				r.gate.Succeeded()
				return Result{Wait: time.Duration(res[0]) * time.Millisecond, Remaining: int(res[1])}, nil
			}
			if err == nil {
				err = errors.New("ratelimit: unexpected script result")
			}
			r.gate.Failed(r.now())
		}
		if r.OnFallback != nil {
			r.OnFallback(err)
		}
	}
	lr := rate / float64(r.FallbackDivisor)
	lb := max(1, burst/r.FallbackDivisor)
	return r.fallback.Take(ctx, key, lr, lb)
}
