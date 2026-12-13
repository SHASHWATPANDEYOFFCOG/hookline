// Package redisgate keeps callers from paying Redis's failure cost on every operation during
// an outage. After a Redis error the gate presumes Redis down for a cooldown, so callers go
// straight to their local fallback (ADR-0005); when the cooldown ends exactly one caller is
// let through to probe Redis, and a successful call reopens it for everyone.
//
// Without it, the Redis-stop chaos test showed each operation spending its time in dial
// retries before falling back: deliveries crawled while Redis was down.
package redisgate

import (
	"errors"
	"sync/atomic"
	"time"
)

// ErrPresumedDown is given to fallback hooks for operations that skipped Redis because it
// failed recently: count them as fallbacks, but there is no new error to log.
var ErrPresumedDown = errors.New("redis presumed down after a recent failure")

// DefaultCooldown is how long Redis is skipped after a failure before the next probe.
const DefaultCooldown = time.Second

// Gate is safe for concurrent use. The zero value is ready: healthy, DefaultCooldown.
type Gate struct {
	Cooldown  time.Duration
	downUntil atomic.Int64 // unix ns until which Redis is skipped; 0 = healthy
}

// Try reports whether an operation starting now may use Redis.
func (g *Gate) Try(now time.Time) bool {
	until := g.downUntil.Load()
	if until == 0 {
		return true
	}
	if now.UnixNano() < until {
		return false
	}
	// Cooldown over: the one caller that moves the deadline forward probes Redis; the
	// others keep using the fallback until the probe's outcome is known.
	return g.downUntil.CompareAndSwap(until, now.Add(g.cooldown()).UnixNano())
}

// Failed records a Redis error at now: skip Redis until the cooldown has passed.
func (g *Gate) Failed(now time.Time) { g.downUntil.Store(now.Add(g.cooldown()).UnixNano()) }

// Succeeded records a working Redis call and reopens the gate for every caller.
func (g *Gate) Succeeded() {
	if g.downUntil.Load() != 0 {
		g.downUntil.Store(0)
	}
}

func (g *Gate) cooldown() time.Duration {
	if g.Cooldown > 0 {
		return g.Cooldown
	}
	return DefaultCooldown
}
