// Package breaker implements a per-endpoint circuit breaker.
//
// closed    -> open:      >= MinAttempts in the window and >= 50% failed
// open      -> half_open: cool-off elapsed and this caller wins the single probe slot
// half_open -> closed:    probe succeeded (cool-off resets to the initial value)
// half_open -> open:      probe failed (cool-off doubles, capped)
//
// State lives in Redis (shared by all workers) via atomic Lua scripts; Local implements the
// same machine in-process for tests and for when Redis is unavailable (ADR-0005).
package breaker

import (
	"context"
	_ "embed"
	"strconv"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/redisgate"
)

type State string

const (
	Closed   State = "closed"
	Open     State = "open"
	HalfOpen State = "half_open"
	Unknown  State = "unknown"
)

// Settings are the spec defaults: 10 attempts / 60 s / 50%, cool-off 30 s doubling to 10 min.
type Settings struct {
	Window       time.Duration
	MinAttempts  int
	InitialCool  time.Duration
	MaxCool      time.Duration
	ProbeTimeout time.Duration // how long a probe slot is held before another may try
}

var Defaults = Settings{Window: 60 * time.Second, MinAttempts: 10, InitialCool: 30 * time.Second,
	MaxCool: 10 * time.Minute, ProbeTimeout: 30 * time.Second}

// Verdict is the answer to "may I send to this endpoint now?".
type Verdict struct {
	Allowed bool
	Probe   bool          // this send is the half-open probe; report its result with probe=true
	Wait    time.Duration // when not allowed: how long to defer
}

// Transition reports a state change caused by Record (for audit and metrics).
type Transition string

const (
	NoChange Transition = ""
	ToOpen   Transition = "opened"
	ToClosed Transition = "closed"
	ReOpened Transition = "reopened"
)

// Breaker is implemented by Redis and Local.
type Breaker interface {
	Allow(ctx context.Context, endpoint string) (Verdict, error)
	Record(ctx context.Context, endpoint string, success, probe bool) (Transition, error)
	State(ctx context.Context, endpoint string) (State, error)
}

// --- in-process implementation ----------------------------------------------------------

type localEP struct {
	state     State
	openUntil time.Time
	cool      time.Duration
	probeAt   time.Time        // zero = no probe in flight
	buckets   map[int64][2]int // unix second -> {total, failures}
}

// Local is a single-process breaker with exactly the Redis semantics.
type Local struct {
	mu  sync.Mutex
	s   Settings
	eps map[string]*localEP
	now func() time.Time
}

func NewLocal(s Settings) *Local { return &Local{s: s, eps: map[string]*localEP{}, now: time.Now} }

func (l *Local) ep(id string) *localEP {
	e, ok := l.eps[id]
	if !ok {
		e = &localEP{state: Closed, cool: l.s.InitialCool, buckets: map[int64][2]int{}}
		l.eps[id] = e
	}
	return e
}

func (l *Local) Allow(_ context.Context, id string) (Verdict, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e := l.ep(id)
	if e.state == Closed {
		return Verdict{Allowed: true}, nil
	}
	if now.Before(e.openUntil) {
		return Verdict{Wait: e.openUntil.Sub(now)}, nil
	}
	if !e.probeAt.IsZero() && now.Sub(e.probeAt) < l.s.ProbeTimeout {
		return Verdict{Wait: l.s.ProbeTimeout - now.Sub(e.probeAt)}, nil
	}
	e.state, e.probeAt = HalfOpen, now
	return Verdict{Allowed: true, Probe: true}, nil
}

func (l *Local) Record(_ context.Context, id string, success, probe bool) (Transition, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e := l.ep(id)
	if probe {
		e.probeAt = time.Time{}
		if success {
			e.state, e.cool, e.buckets = Closed, l.s.InitialCool, map[int64][2]int{}
			return ToClosed, nil
		}
		e.cool = min(e.cool*2, l.s.MaxCool)
		e.state, e.openUntil = Open, now.Add(e.cool)
		return ReOpened, nil
	}
	sec := now.Unix()
	b := e.buckets[sec]
	b[0]++
	if !success {
		b[1]++
	}
	e.buckets[sec] = b
	var total, fails int
	win := int64(l.s.Window / time.Second)
	for s, v := range e.buckets {
		if s <= sec-win {
			delete(e.buckets, s)
			continue
		}
		total += v[0]
		fails += v[1]
	}
	if e.state == Closed && total >= l.s.MinAttempts && fails*2 >= total {
		e.state, e.openUntil = Open, now.Add(e.cool)
		return ToOpen, nil
	}
	return NoChange, nil
}

func (l *Local) State(_ context.Context, id string) (State, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.ep(id)
	if e.state == Open && !l.now().Before(e.openUntil) {
		return HalfOpen, nil
	}
	return e.state, nil
}

// --- Redis implementation ---------------------------------------------------------------

//go:embed allow.lua
var allowLua string

//go:embed record.lua
var recordLua string

var (
	allowScript  = redis.NewScript(allowLua)
	recordScript = redis.NewScript(recordLua)
)

// Redis is the shared breaker. On Redis errors it falls back to Local (fail-safe: the
// breaker behaves as closed with local tracking, so deliveries continue). After an error,
// Redis is skipped for a short cooldown (redisgate) instead of being retried on every call.
type Redis struct {
	client redis.UniversalClient
	s      Settings
	// OnFallback is called (for a metric) for every call served by the fallback: with the
	// Redis error, or redisgate.ErrPresumedDown while Redis is skipped after a failure.
	OnFallback func(error)
	fallback   *Local
	now        func() time.Time
	gate       redisgate.Gate
}

func NewRedis(c redis.UniversalClient, s Settings, onFallback func(error)) *Redis {
	return &Redis{client: c, s: s, fallback: NewLocal(s), OnFallback: onFallback, now: time.Now}
}

func keys(id string) []string {
	return []string{"hl:br:" + id, "hl:br:" + id + ":w", "hl:br:" + id + ":probe"}
}

func (r *Redis) fail(err error) {
	if r.OnFallback != nil {
		r.OnFallback(err)
	}
}

// try reports whether a call starting now may use Redis, signalling the fallback if not.
func (r *Redis) try(now time.Time) bool {
	if r.gate.Try(now) {
		return true
	}
	r.fail(redisgate.ErrPresumedDown)
	return false
}

// result updates the gate after a Redis call and signals the fallback on error.
func (r *Redis) result(err error) error {
	if err != nil {
		r.gate.Failed(r.now())
		r.fail(err)
		return err
	}
	r.gate.Succeeded()
	return nil
}

func (r *Redis) Allow(ctx context.Context, id string) (Verdict, error) {
	now := r.now()
	if r.client == nil || !r.try(now) {
		return r.fallback.Allow(ctx, id)
	}
	res, err := allowScript.Run(ctx, r.client, keys(id), now.UnixMilli(), r.s.ProbeTimeout.Milliseconds()).Int64Slice()
	if r.result(err) != nil {
		return r.fallback.Allow(ctx, id)
	}
	// res = {allowed, probe, wait_ms}
	return Verdict{Allowed: res[0] == 1, Probe: res[1] == 1, Wait: time.Duration(res[2]) * time.Millisecond}, nil
}

func (r *Redis) Record(ctx context.Context, id string, success, probe bool) (Transition, error) {
	now := r.now()
	if r.client == nil || !r.try(now) {
		return r.fallback.Record(ctx, id, success, probe)
	}
	res, err := recordScript.Run(ctx, r.client, keys(id), now.UnixMilli(), b2i(success), b2i(probe),
		int64(r.s.Window/time.Second), r.s.MinAttempts, r.s.InitialCool.Milliseconds(), r.s.MaxCool.Milliseconds()).Text()
	if r.result(err) != nil {
		return r.fallback.Record(ctx, id, success, probe)
	}
	return Transition(res), nil
}

func (r *Redis) State(ctx context.Context, id string) (State, error) {
	if r.client == nil {
		return r.fallback.State(ctx, id)
	}
	if !r.gate.Try(r.now()) {
		return Unknown, redisgate.ErrPresumedDown
	}
	vals, err := r.client.HMGet(ctx, "hl:br:"+id, "state", "open_until").Result()
	if err != nil {
		r.gate.Failed(r.now())
		return Unknown, err
	}
	r.gate.Succeeded()
	st, _ := vals[0].(string)
	if st == "" {
		return Closed, nil
	}
	if State(st) == Open {
		if u, _ := vals[1].(string); u != "" {
			if until, _ := strconv.ParseInt(u, 10, 64); r.now().UnixMilli() >= until {
				return HalfOpen, nil
			}
		}
	}
	return State(st), nil
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
