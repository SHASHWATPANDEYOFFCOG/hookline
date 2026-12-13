//go:build integration

package breaker

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/testutil"
)

// The integration build runs every table-driven breaker scenario against a real Redis 8 as
// well, because miniredis is an emulation of the Lua runtime, not the one production uses.
func init() {
	harnessFactories["redis8"] = func(t *testing.T) harness {
		rb := NewRedis(testutil.NewRedis(t), Defaults, func(err error) { t.Fatalf("unexpected fallback: %v", err) })
		return harness{rb, func(n time.Time) { rb.now = func() time.Time { return n } }}
	}
}

// TestRealRedisSingleProbe opens a breaker, then lets many workers (separate breakers on the
// same Redis, as separate processes would be) ask at the same instant after the cool-off.
// Exactly one may send the half-open probe; the rest must wait.
func TestRealRedisSingleProbe(t *testing.T) {
	rc := testutil.NewRedis(t)
	ctx := context.Background()
	t0 := time.Unix(1_800_000_000, 0)
	opener := NewRedis(rc, Defaults, func(err error) { t.Fatalf("unexpected fallback: %v", err) })
	opener.now = func() time.Time { return t0 }
	for i := 0; i < Defaults.MinAttempts; i++ {
		if _, err := opener.Record(ctx, "ep", false, false); err != nil {
			t.Fatal(err)
		}
	}
	if st, _ := opener.State(ctx, "ep"); st != Open {
		t.Fatalf("state %s, want open", st)
	}

	later := t0.Add(Defaults.InitialCool + time.Second)
	var probes, denied atomic.Int64
	var wg sync.WaitGroup
	for w := 0; w < 16; w++ {
		rb := NewRedis(rc, Defaults, func(err error) { t.Errorf("unexpected fallback: %v", err) })
		rb.now = func() time.Time { return later }
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := rb.Allow(ctx, "ep")
			switch {
			case err != nil:
				t.Error(err)
			case v.Probe:
				probes.Add(1)
			case !v.Allowed && v.Wait > 0:
				denied.Add(1)
			}
		}()
	}
	wg.Wait()
	if probes.Load() != 1 || denied.Load() != 15 {
		t.Fatalf("probes=%d denied=%d, want exactly 1 probe and 15 waits", probes.Load(), denied.Load())
	}
}
