package redisgate

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGateLifecycle(t *testing.T) {
	var g Gate
	t0 := time.Unix(1_800_000_000, 0)
	if !g.Try(t0) {
		t.Fatal("a new gate must let calls through")
	}
	g.Failed(t0)
	if g.Try(t0.Add(999 * time.Millisecond)) {
		t.Fatal("Redis must be skipped during the cooldown")
	}
	// Cooldown over: one probe goes through, the next caller keeps skipping.
	if !g.Try(t0.Add(time.Second)) {
		t.Fatal("expected a probe after the cooldown")
	}
	if g.Try(t0.Add(time.Second)) {
		t.Fatal("only one probe per cooldown")
	}
	// Probe failed: another full cooldown.
	g.Failed(t0.Add(time.Second))
	if g.Try(t0.Add(1999 * time.Millisecond)) {
		t.Fatal("a failed probe must restart the cooldown")
	}
	if !g.Try(t0.Add(2 * time.Second)) {
		t.Fatal("expected the next probe")
	}
	// Probe succeeded: everyone uses Redis again.
	g.Succeeded()
	for i := 0; i < 3; i++ {
		if !g.Try(t0.Add(2 * time.Second)) {
			t.Fatal("a successful probe must reopen the gate")
		}
	}
}

func TestGateCustomCooldown(t *testing.T) {
	g := Gate{Cooldown: 5 * time.Second}
	t0 := time.Unix(1_800_000_000, 0)
	g.Failed(t0)
	if g.Try(t0.Add(4 * time.Second)) {
		t.Fatal("custom cooldown ignored")
	}
	if !g.Try(t0.Add(5 * time.Second)) {
		t.Fatal("expected a probe after the custom cooldown")
	}
}

// TestGateSingleProbe: when the cooldown ends with many goroutines calling at once, exactly
// one of them probes Redis.
func TestGateSingleProbe(t *testing.T) {
	var g Gate
	t0 := time.Unix(1_800_000_000, 0)
	g.Failed(t0)
	later := t0.Add(DefaultCooldown)
	var probes atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if g.Try(later) {
				probes.Add(1)
			}
		}()
	}
	wg.Wait()
	if probes.Load() != 1 {
		t.Fatalf("%d probes, want exactly 1", probes.Load())
	}
}
