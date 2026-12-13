// Package chaos is a controllable fake webhook receiver for tests, benchmarks and demos.
// Each route (/hooks/<name>) can be told to fail, slow down or send Retry-After. It
// verifies Standard Webhooks signatures, counts duplicate webhook-ids and records
// end-to-end lag when payloads carry "sent_at_ms".
package chaos

import (
	"encoding/json"
	"io"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/signing"
)

// Behaviour is what a route does with the next request.
type Behaviour struct {
	Status      int      `json:"status"`       // response status on failure (default 503)
	FailureRate float64  `json:"failure_rate"` // 0..1
	LatencyMS   int      `json:"latency_ms"`
	RetryAfter  string   `json:"retry_after"`
	Secrets     []string `json:"secrets"` // whsec_ secrets used to verify this route
}

type routeStats struct {
	Received     int64 `json:"received"`
	Succeeded    int64 `json:"succeeded"`
	Failed       int64 `json:"failed"`
	Verified     int64 `json:"verified"`
	BadSignature int64 `json:"bad_signature"`
	Unverified   int64 `json:"unverified"`
	Duplicates   int64 `json:"duplicates"`
	ids          map[string]int
	lagsMS       []float64
	LagMS        map[string]float64 `json:"lag_ms,omitempty"`
}

// Receiver is an http.Handler.
type Receiver struct {
	mu       sync.Mutex
	behave   map[string]Behaviour
	stats    map[string]*routeStats
	defaults []string // secrets from CHAOS_SIGNING_SECRETS
	now      func() time.Time
}

func New(defaultSecrets []string) *Receiver {
	return &Receiver{behave: map[string]Behaviour{}, stats: map[string]*routeStats{}, defaults: defaultSecrets, now: time.Now}
}

func (rc *Receiver) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /hooks/{name...}", rc.hook)
	mux.HandleFunc("PUT /control/{name...}", rc.control)
	mux.HandleFunc("GET /stats", rc.statsHandler)
	mux.HandleFunc("POST /reset", rc.reset)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	return mux
}

func (rc *Receiver) route(name string) (Behaviour, *routeStats) {
	b, ok := rc.behave[name]
	if !ok {
		b = rc.behave["*"]
	}
	s := rc.stats[name]
	if s == nil {
		s = &routeStats{ids: map[string]int{}}
		rc.stats[name] = s
	}
	return b, s
}

func (rc *Receiver) hook(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	now := rc.now()
	rc.mu.Lock()
	b, s := rc.route(name)
	s.Received++
	id := r.Header.Get(signing.HeaderID)
	s.ids[id]++
	if s.ids[id] > 1 {
		s.Duplicates++
	}
	secrets := b.Secrets
	if len(secrets) == 0 {
		secrets = rc.defaults
	}
	verdict := "unverified"
	if len(secrets) > 0 {
		verdict = "bad"
		for _, sec := range secrets {
			key, err := signing.DecodeSecret(sec)
			if err == nil && signing.Verify(key, id, r.Header.Get(signing.HeaderTimestamp), r.Header.Get(signing.HeaderSignature),
				body, now, signing.DefaultTolerance) == nil {
				verdict = "ok"
				break
			}
		}
	}
	switch verdict {
	case "ok":
		s.Verified++
	case "bad":
		s.BadSignature++
	default:
		s.Unverified++
	}
	var p struct {
		SentAtMS int64 `json:"sent_at_ms"`
	}
	if json.Unmarshal(body, &p) == nil && p.SentAtMS > 0 && s.ids[id] == 1 {
		s.lagsMS = append(s.lagsMS, float64(now.UnixMilli()-p.SentAtMS))
	}
	fail := b.FailureRate > 0 && rand.Float64() < b.FailureRate //nolint:gosec // G404: test failure injection, not security
	if fail {
		s.Failed++
	} else {
		s.Succeeded++
	}
	rc.mu.Unlock()

	if b.LatencyMS > 0 {
		select {
		case <-time.After(time.Duration(b.LatencyMS) * time.Millisecond):
		case <-r.Context().Done():
			return
		}
	}
	if verdict == "bad" {
		http.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}
	if fail {
		if b.RetryAfter != "" {
			w.Header().Set("Retry-After", b.RetryAfter)
		}
		st := b.Status
		if st == 0 {
			st = http.StatusServiceUnavailable
		}
		http.Error(w, "chaos: injected failure", st)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (rc *Receiver) control(w http.ResponseWriter, r *http.Request) {
	var b Behaviour
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&b); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if b.FailureRate < 0 || b.FailureRate > 1 {
		http.Error(w, "failure_rate must be in [0,1]", http.StatusBadRequest)
		return
	}
	rc.mu.Lock()
	rc.behave[r.PathValue("name")] = b
	rc.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(p*float64(len(sorted)-1) + 0.5)
	return sorted[idx]
}

// Snapshot returns per-route statistics (also served at GET /stats).
func (rc *Receiver) Snapshot() map[string]routeStats {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	out := map[string]routeStats{}
	for name, s := range rc.stats {
		c := *s
		c.ids = nil
		if len(s.lagsMS) > 0 {
			l := append([]float64(nil), s.lagsMS...)
			sort.Float64s(l)
			c.LagMS = map[string]float64{"p50": percentile(l, .5), "p95": percentile(l, .95), "p99": percentile(l, .99),
				"count": float64(len(l))}
		}
		c.lagsMS = nil
		out[name] = c
	}
	return out
}

// Distinct returns how many distinct webhook-ids a route (prefix match) received.
func (rc *Receiver) Distinct(prefix string) int {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	n := 0
	for name, s := range rc.stats {
		if strings.HasPrefix(name, prefix) {
			n += len(s.ids)
		}
	}
	return n
}

func (rc *Receiver) statsHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(rc.Snapshot())
}

func (rc *Receiver) reset(w http.ResponseWriter, _ *http.Request) {
	rc.mu.Lock()
	rc.stats = map[string]*routeStats{}
	rc.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
