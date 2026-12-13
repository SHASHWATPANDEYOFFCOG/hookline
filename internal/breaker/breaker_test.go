package breaker

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// harness lets the same scenario drive every implementation with a controllable clock.
type harness struct {
	b   Breaker
	set func(time.Time)
}

// harnessFactories build each implementation inside its own subtest, so one that is not
// available (real Redis, added by the integration build) skips without hiding the others.
var harnessFactories = map[string]func(t *testing.T) harness{
	"local": func(*testing.T) harness {
		l := NewLocal(Defaults)
		return harness{l, func(n time.Time) { l.now = func() time.Time { return n } }}
	},
	"miniredis": func(t *testing.T) harness {
		mr := miniredis.RunT(t)
		rb := NewRedis(redis.NewClient(&redis.Options{Addr: mr.Addr()}), Defaults,
			func(err error) { t.Fatalf("unexpected fallback: %v", err) })
		return harness{rb, func(n time.Time) { rb.now = func() time.Time { return n }; mr.SetTime(n) }}
	},
}

func eachHarness(t *testing.T, fn func(t *testing.T, h harness)) {
	names := make([]string, 0, len(harnessFactories))
	for name := range harnessFactories {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name, func(t *testing.T) { fn(t, harnessFactories[name](t)) })
	}
}

// TestBreakerTransitions walks the full state machine as a table of steps.
func TestBreakerTransitions(t *testing.T) {
	type step struct {
		at        time.Duration // offset from t0
		op        string        // "allow" or "record"
		success   bool
		probe     bool
		wantAllow bool
		wantProbe bool
		wantTrans Transition
		wantState State
	}
	steps := []step{
		{at: 0, op: "allow", wantAllow: true, wantState: Closed},
		// 9 failures: not enough attempts yet.
		{at: 0, op: "record9fail", wantState: Closed},
		// 10th failure opens it (10 attempts, 100% failure).
		{at: time.Second, op: "record", success: false, wantTrans: ToOpen, wantState: Open},
		{at: 2 * time.Second, op: "allow", wantAllow: false, wantState: Open},
		// After the 30 s cool-off exactly one probe is allowed.
		{at: 32 * time.Second, op: "allow", wantAllow: true, wantProbe: true, wantState: HalfOpen},
		{at: 32 * time.Second, op: "allow", wantAllow: false, wantState: HalfOpen},
		// Probe fails: reopen with cool-off doubled to 60 s.
		{at: 33 * time.Second, op: "record", success: false, probe: true, wantTrans: ReOpened, wantState: Open},
		{at: 63 * time.Second, op: "allow", wantAllow: false, wantState: Open},
		{at: 94 * time.Second, op: "allow", wantAllow: true, wantProbe: true, wantState: HalfOpen},
		// Probe succeeds: closed, cool-off reset.
		{at: 95 * time.Second, op: "record", success: true, probe: true, wantTrans: ToClosed, wantState: Closed},
		{at: 96 * time.Second, op: "allow", wantAllow: true, wantState: Closed},
	}
	eachHarness(t, func(t *testing.T, h harness) {
		ctx := context.Background()
		t0 := time.Unix(1_800_000_000, 0)
		for i, s := range steps {
			h.set(t0.Add(s.at))
			switch s.op {
			case "allow":
				v, err := h.b.Allow(ctx, "ep")
				if err != nil {
					t.Fatal(err)
				}
				if v.Allowed != s.wantAllow || v.Probe != s.wantProbe {
					t.Fatalf("step %d allow: got %+v", i, v)
				}
			case "record9fail":
				for j := 0; j < 9; j++ {
					if tr, _ := h.b.Record(ctx, "ep", false, false); tr != NoChange {
						t.Fatalf("step %d: early transition %q", i, tr)
					}
				}
			case "record":
				tr, err := h.b.Record(ctx, "ep", s.success, s.probe)
				if err != nil {
					t.Fatal(err)
				}
				if tr != s.wantTrans {
					t.Fatalf("step %d record: transition %q want %q", i, tr, s.wantTrans)
				}
			}
			if st, _ := h.b.State(ctx, "ep"); st != s.wantState {
				t.Fatalf("step %d: state %s want %s", i, st, s.wantState)
			}
		}
	})
}

func TestBreakerNeedsHalfFailures(t *testing.T) {
	eachHarness(t, func(t *testing.T, h harness) {
		ctx := context.Background()
		h.set(time.Unix(1_800_000_000, 0))
		// 6 successes + 5 failures = 45% failure over 11 attempts: stays closed.
		for i := 0; i < 6; i++ {
			_, _ = h.b.Record(ctx, "ep2", true, false)
		}
		for i := 0; i < 5; i++ {
			if tr, _ := h.b.Record(ctx, "ep2", false, false); tr != NoChange {
				t.Fatalf("opened below threshold")
			}
		}
		// One more failure: 6/12 = 50% -> opens.
		if tr, _ := h.b.Record(ctx, "ep2", false, false); tr != ToOpen {
			t.Fatalf("expected open at 50%%, got %q", tr)
		}
	})
}

func TestBreakerWindowExpires(t *testing.T) {
	eachHarness(t, func(t *testing.T, h harness) {
		ctx := context.Background()
		t0 := time.Unix(1_800_000_000, 0)
		h.set(t0)
		for i := 0; i < 9; i++ {
			_, _ = h.b.Record(ctx, "ep3", false, false)
		}
		// 61 s later the old failures have left the window: one more failure is 1/1 < 10 attempts.
		h.set(t0.Add(61 * time.Second))
		if tr, _ := h.b.Record(ctx, "ep3", false, false); tr != NoChange {
			t.Fatalf("stale failures counted: %q", tr)
		}
	})
}

func TestBreakerCoolOffCaps(t *testing.T) {
	l := NewLocal(Defaults)
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	l.now = func() time.Time { return now }
	for i := 0; i < 10; i++ {
		_, _ = l.Record(ctx, "ep", false, false)
	}
	for i := 0; i < 8; i++ { // 30s -> 60 -> 120 -> 240 -> 480 -> 600 (cap) ...
		now = now.Add(11 * time.Minute)
		v, _ := l.Allow(ctx, "ep")
		if !v.Probe {
			t.Fatalf("round %d: expected probe", i)
		}
		_, _ = l.Record(ctx, "ep", false, true)
	}
	if got := l.eps["ep"].cool; got != Defaults.MaxCool {
		t.Fatalf("cool-off %v, want cap %v", got, Defaults.MaxCool)
	}
}

func TestRedisBreakerFallsBackWhenDown(t *testing.T) {
	mr := miniredis.RunT(t)
	rc := redis.NewClient(&redis.Options{Addr: mr.Addr(), MaxRetries: -1, DialTimeout: 100 * time.Millisecond})
	fallbacks := 0
	rb := NewRedis(rc, Defaults, func(error) { fallbacks++ })
	mr.Close()
	v, err := rb.Allow(context.Background(), "ep")
	if err != nil || !v.Allowed {
		t.Fatalf("Redis down must fail open (closed breaker): %+v %v", v, err)
	}
	if fallbacks == 0 {
		t.Fatal("fallback not signalled")
	}
}
