package ratelimit

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

func TestBucketRefillMaths(t *testing.T) {
	var b Bucket
	// rate 10/s, burst 3: three immediate takes succeed, the fourth waits 100 ms.
	for i := 0; i < 3; i++ {
		if w := b.Take(10, 3, 1000, i == 0); w != 0 {
			t.Fatalf("take %d waited %d", i, w)
		}
	}
	if w := b.Take(10, 3, 1000, false); w != 100 {
		t.Fatalf("4th take: want 100 ms wait, got %d", w)
	}
	// 50 ms later half a token has refilled: wait 50 ms.
	if w := b.Take(10, 3, 1050, false); w != 50 {
		t.Fatalf("after 50ms: want 50, got %d", w)
	}
	// 100 ms after that a full token exists.
	if w := b.Take(10, 3, 1150, false); w != 0 {
		t.Fatalf("after refill: want 0, got %d", w)
	}
	// A long idle period refills only up to burst.
	b.Take(10, 3, 1_000_000, false)
	if b.Tokens > 2.0001 {
		t.Fatalf("tokens exceeded burst-1 after take: %v", b.Tokens)
	}
	// Clock moving backwards must not mint tokens.
	before := b.Tokens
	b.Take(10, 3, 500, false)
	if b.Tokens > before {
		t.Fatalf("backwards clock minted tokens: %v -> %v", before, b.Tokens)
	}
}

func TestLocalLimiterRate(t *testing.T) {
	l := NewLocal()
	now := time.Unix(0, 0)
	l.now = func() time.Time { return now }
	allowed := 0
	// Over 2 simulated seconds at 1 ms steps, rate 20/s burst 5 => 5 + 40 = 45 tokens.
	for i := 0; i < 2000; i++ {
		if r, _ := l.Take(context.Background(), "ep", 20, 5); r.Wait == 0 {
			allowed++
		}
		now = now.Add(time.Millisecond)
	}
	if allowed < 44 || allowed > 46 {
		t.Fatalf("allowed %d, want ~45", allowed)
	}
}

// TestRedisScriptMatchesLocal runs the Lua script (in miniredis) and the Go bucket side by
// side and requires identical answers. Real Redis is covered by the integration suite.
func TestRedisScriptMatchesLocal(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	r := NewRedis(rc, 2, func(error) { t.Fatal("unexpected fallback") })
	now := time.UnixMilli(1_000_000)
	r.now = func() time.Time { return now }
	var b Bucket
	for i := 0; i < 50; i++ {
		got, err := r.Take(context.Background(), "ep1", 10, 3)
		if err != nil {
			t.Fatal(err)
		}
		want := b.Take(10, 3, now.UnixMilli(), i == 0)
		if got.Wait != time.Duration(want)*time.Millisecond || (want == 0 && got.Remaining != int(b.Tokens)) {
			t.Fatalf("step %d: redis %v, local %d ms", i, got, want)
		}
		now = now.Add(37 * time.Millisecond)
	}
	if ttl := mr.TTL("hl:rl:ep1"); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("bucket key must expire within 60s, ttl=%v", ttl)
	}
}

func TestRedisFallback(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1, DialTimeout: 100 * time.Millisecond})
	var fallbacks int
	r := NewRedis(rc, 4, func(err error) {
		if err == nil {
			t.Fatal("fallback without error")
		}
		fallbacks++
	})
	fixed := time.Unix(1000, 0)
	r.fallback.now = func() time.Time { return fixed } // dial retries take wall time
	mr.Close()                                         // Redis goes away
	// rate 40 burst 8 with divisor 4 => local burst 2: two takes pass, third waits.
	for i, wantZero := range []bool{true, true, false} {
		res, err := r.Take(context.Background(), "ep", 40, 8)
		if err != nil {
			t.Fatal(err)
		}
		if (res.Wait == 0) != wantZero {
			t.Fatalf("take %d: wait=%v", i, res.Wait)
		}
	}
	if fallbacks != 3 {
		t.Fatalf("want 3 fallback signals, got %d", fallbacks)
	}
}
