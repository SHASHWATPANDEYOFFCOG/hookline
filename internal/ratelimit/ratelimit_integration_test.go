//go:build integration

package ratelimit

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/testutil"
)

// TestRealRedisMatchesLocal repeats the miniredis comparison against a real Redis 8: the Lua
// arithmetic, number formatting and key expiry that production runs must match the Go bucket.
func TestRealRedisMatchesLocal(t *testing.T) {
	rc := testutil.NewRedis(t)
	ctx := context.Background()
	r := NewRedis(rc, 2, func(err error) { t.Fatalf("unexpected fallback: %v", err) })
	now := time.UnixMilli(1_000_000)
	r.now = func() time.Time { return now }
	var b Bucket
	for i := 0; i < 50; i++ {
		got, err := r.Take(ctx, "ep1", 10, 3)
		if err != nil {
			t.Fatal(err)
		}
		want := b.Take(10, 3, now.UnixMilli(), i == 0)
		if got.Wait != time.Duration(want)*time.Millisecond || (want == 0 && got.Remaining != int(b.Tokens)) {
			t.Fatalf("step %d: redis %+v, local %d ms", i, got, want)
		}
		now = now.Add(37 * time.Millisecond)
	}
	if ttl := rc.PTTL(ctx, "hl:rl:ep1").Val(); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("bucket key must expire within 60s, ttl=%v", ttl)
	}
}

// TestRealRedisSharedBucketIsAtomic has eight workers (separate limiters on one Redis, as
// separate processes would be) race for one burst-5 bucket at the same instant. Exactly five
// takes may succeed: the reason the bucket runs as a Lua script and not read-modify-write.
func TestRealRedisSharedBucketIsAtomic(t *testing.T) {
	rc := testutil.NewRedis(t)
	ctx := context.Background()
	now := time.UnixMilli(5_000_000)
	var wins atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		r := NewRedis(rc, 1, func(err error) { t.Errorf("unexpected fallback: %v", err) })
		r.now = func() time.Time { return now }
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 10; i++ {
				res, err := r.Take(ctx, "shared", 1, 5)
				if err != nil {
					t.Error(err)
					return
				}
				if res.Wait == 0 {
					wins.Add(1)
				}
			}
		}()
	}
	wg.Wait()
	if got := wins.Load(); got != 5 {
		t.Fatalf("%d takes succeeded from a burst-5 bucket, want exactly 5", got)
	}
}
