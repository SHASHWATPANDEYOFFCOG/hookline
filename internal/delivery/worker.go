package delivery

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	mrand "math/rand/v2"
	"net/http"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/audit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/endpoints"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ratelimit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/signing"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
)

const (
	MaxResponseSnippet = 2048
	UserAgent          = "Hookline/1.0"
)

// Config tunes one worker process.
type Config struct {
	Owner         string // lease owner; unique per process
	Concurrency   int    // sender goroutines (default 64)
	ClaimBatch    int
	EndpointCap   int // per-endpoint in-flight cap inside this worker (default 10)
	LeaseSeconds  int
	Retry         RetryPolicy
	PollInterval  time.Duration // fallback poll when no NOTIFY arrives (500 ms)
	ShutdownGrace time.Duration // how long in-flight sends may finish on SIGTERM (20 s)
	SendTimeout   time.Duration // total per-attempt timeout (15 s)
	PausedDefer   time.Duration
	SSRF          ssrf.Policy
}

func (c *Config) defaults() {
	if c.Owner == "" {
		c.Owner = NewOwnerID()
	}
	if c.Concurrency <= 0 {
		c.Concurrency = 64
	}
	if c.ClaimBatch <= 0 {
		c.ClaimBatch = 100
	}
	if c.EndpointCap <= 0 {
		c.EndpointCap = 10
	}
	if c.LeaseSeconds <= 0 {
		c.LeaseSeconds = 60
	}
	if c.PollInterval <= 0 {
		c.PollInterval = 500 * time.Millisecond
	}
	if c.ShutdownGrace <= 0 {
		c.ShutdownGrace = 20 * time.Second
	}
	if c.SendTimeout <= 0 {
		c.SendTimeout = 15 * time.Second
	}
	if c.PausedDefer <= 0 {
		c.PausedDefer = 10 * time.Second
	}
	if c.Retry.MaxAttempts == 0 {
		c.Retry = RetryPolicy{Base: 5 * time.Second, Cap: 4 * time.Hour, MaxAttempts: 10}
	}
}

// NewOwnerID returns hostname-pid-random, unique per worker process.
func NewOwnerID() string {
	h, _ := os.Hostname()
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%d-%s", h, os.Getpid(), hex.EncodeToString(b))
}

// ClaimObserver is a test hook called for every claimed and finished task.
type ClaimObserver interface {
	Claimed(taskID uuid.UUID, owner string, at time.Time)
	Released(taskID uuid.UUID, owner string, at time.Time)
}

// Worker delivers webhooks.
type Worker struct {
	cfg      Config
	pool     *pgxpool.Pool
	q        *store.Queries
	secrets  *endpoints.Secrets
	limiter  ratelimit.Limiter
	breaker  breaker.Breaker
	client   *http.Client
	metrics  *telemetry.Metrics
	logger   *slog.Logger
	Observer ClaimObserver

	rndMu sync.Mutex
	rnd   *mrand.Rand

	mu       sync.Mutex
	inflight map[uuid.UUID]int
	busy     atomic.Int64

	keyCache sync.Map // endpoint id -> cachedKeys

	bulkMu   sync.Mutex
	lastBulk map[uuid.UUID]time.Time
}

type cachedKeys struct {
	keys [][]byte
	at   time.Time
}

func New(cfg Config, pool *pgxpool.Pool, secrets *endpoints.Secrets, limiter ratelimit.Limiter, brk breaker.Breaker,
	metrics *telemetry.Metrics, logger *slog.Logger) *Worker {
	cfg.defaults()
	transport := &http.Transport{
		Proxy:                 nil, // never route through an env proxy: it would bypass the dial-time SSRF check
		DialContext:           cfg.SSRF.Dialer().DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: cfg.SendTimeout,
		MaxIdleConns:          512,
		MaxIdleConnsPerHost:   cfg.EndpointCap,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	client := &http.Client{
		Transport: otelhttp.NewTransport(transport),
		// Never follow redirects: a 3xx could point at an internal address.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Worker{cfg: cfg, pool: pool, q: store.New(pool), secrets: secrets, limiter: limiter, breaker: brk,
		client: client, metrics: metrics, logger: logger.With("worker", cfg.Owner),
		// Jitter only spreads retries; it is not security-sensitive, so math/rand is right here.
		rnd:      mrand.New(mrand.NewPCG(uint64(time.Now().UnixNano()), 7)), //nolint:gosec // G404: non-cryptographic jitter
		inflight: map[uuid.UUID]int{},
		lastBulk: map[uuid.UUID]time.Time{}}
}

func (w *Worker) Owner() string { return w.cfg.Owner }

// job is one claimed task with everything needed to deliver it.
type job struct {
	task store.DeliveryTask
	ctx  store.LoadTaskContextsRow
}

// result is what the sender hands to the result writer.
type result struct {
	kind       string // "complete", "defer", "cancel"
	taskID     uuid.UUID
	endpointID uuid.UUID
	tenantID   uuid.UUID
	nextAt     time.Time
	decision   Decision
	attempt    *store.InsertAttemptParams
	audits     []audit.Entry
	disable    bool
	// bulkUntil, when set, also defers every other pending task of the endpoint (breaker
	// open or endpoint paused) so they are not claimed and re-deferred one at a time.
	bulkUntil time.Time
}

// Run blocks until ctx is cancelled, then drains gracefully.
func (w *Worker) Run(ctx context.Context) error {
	jobs := make(chan job, w.cfg.Concurrency) // bounded: back-pressure on the claimer
	results := make(chan result, w.cfg.Concurrency*2)
	wake := make(chan struct{}, 1)

	// Sends get their own context so SIGTERM does not abort them immediately; it is
	// cancelled only when the shutdown grace period runs out.
	sendCtx, cancelSends := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelSends()

	go w.listen(ctx, wake)

	var senders sync.WaitGroup
	for i := 0; i < w.cfg.Concurrency; i++ {
		senders.Add(1)
		go func() {
			defer senders.Done()
			for j := range jobs {
				w.busy.Add(1)
				results <- w.process(sendCtx, j)
				w.busy.Add(-1)
				w.done(j)
			}
		}()
	}
	writerDone := make(chan struct{})
	go func() { w.writeResults(results); close(writerDone) }()

	w.claimLoop(ctx, jobs, wake)

	// Shutdown: claiming has stopped. Let in-flight and queued sends finish within the grace
	// period, then cancel whatever is left.
	close(jobs)
	drained := make(chan struct{})
	go func() { senders.Wait(); close(drained) }()
	select {
	case <-drained:
	case <-time.After(w.cfg.ShutdownGrace):
		w.logger.Warn("shutdown grace elapsed; cancelling in-flight sends")
		cancelSends()
		<-drained
	}
	close(results)
	<-writerDone
	// Give back anything still leased to this process (e.g. results that failed to write).
	rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n, err := w.q.ReleaseLeases(rctx, &w.cfg.Owner)
	w.logger.Info("worker stopped", "released_leases", n, "err", err)
	return nil
}

// listen wakes the claimer on NOTIFY delivery_ready. A missed notification only costs the
// poll interval, so errors here are logged and retried, never fatal.
func (w *Worker) listen(ctx context.Context, wake chan<- struct{}) {
	for ctx.Err() == nil {
		conn, err := w.pool.Acquire(ctx)
		if err != nil {
			sleepCtx(ctx, time.Second)
			continue
		}
		if _, err := conn.Exec(ctx, "LISTEN delivery_ready"); err != nil {
			conn.Release()
			sleepCtx(ctx, time.Second)
			continue
		}
		for {
			if _, err := conn.Conn().WaitForNotification(ctx); err != nil {
				break
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		}
		// Discard the connection: it is still LISTENing.
		_ = conn.Conn().Close(context.WithoutCancel(ctx))
		conn.Release()
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (w *Worker) claimLoop(ctx context.Context, jobs chan<- job, wake <-chan struct{}) {
	ticker := time.NewTicker(w.cfg.PollInterval)
	defer ticker.Stop()
	backoff := time.Duration(0)
	for {
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-ticker.C:
		}
		for ctx.Err() == nil {
			free := w.cfg.Concurrency - int(w.busy.Load()) - len(jobs)
			if free <= 0 {
				break
			}
			n, err := w.claim(ctx, jobs, min(free, w.cfg.ClaimBatch))
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				// PostgreSQL unavailable: back off (pgxpool reconnects by itself).
				backoff = min(max(backoff*2, 250*time.Millisecond), 10*time.Second)
				w.logger.Warn("claim failed; backing off", "err", err, "backoff", backoff)
				sleepCtx(ctx, backoff)
				break
			}
			backoff = 0
			if n < min(free, w.cfg.ClaimBatch) {
				break // queue drained
			}
		}
	}
}

// claim leases up to n due tasks and dispatches them. Tasks whose endpoint is already at
// the per-endpoint in-flight cap are handed straight back (deferred, no attempt counted)
// so one slow endpoint cannot occupy the whole sender pool.
func (w *Worker) claim(ctx context.Context, jobs chan<- job, n int) (int, error) {
	tasks, err := w.q.ClaimTasks(ctx, store.ClaimTasksParams{Owner: &w.cfg.Owner, LeaseSeconds: int32(w.cfg.LeaseSeconds), Batch: int32(n)})
	if err != nil || len(tasks) == 0 {
		return 0, err
	}
	now := time.Now()
	ids := make([]uuid.UUID, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
		if w.Observer != nil {
			w.Observer.Claimed(t.ID, w.cfg.Owner, now)
		}
	}
	rows, err := w.q.LoadTaskContexts(ctx, ids)
	if err != nil {
		return 0, err
	}
	byID := make(map[uuid.UUID]store.LoadTaskContextsRow, len(rows))
	for _, r := range rows {
		byID[r.TaskID] = r
	}
	for _, t := range tasks {
		c, ok := byID[t.ID]
		if !ok { // message partition dropped by retention or endpoint deleted mid-flight
			w.cancelNow(ctx, t.ID)
			continue
		}
		if !w.reserve(t.EndpointID) {
			w.deferNow(ctx, t.ID, now.Add(w.jitter(250*time.Millisecond, time.Second)))
			continue
		}
		jobs <- job{task: t, ctx: c}
	}
	return len(tasks), nil
}

func (w *Worker) reserve(ep uuid.UUID) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.inflight[ep] >= w.cfg.EndpointCap {
		return false
	}
	w.inflight[ep]++
	return true
}

func (w *Worker) done(j job) {
	w.mu.Lock()
	if w.inflight[j.task.EndpointID]--; w.inflight[j.task.EndpointID] <= 0 {
		delete(w.inflight, j.task.EndpointID)
	}
	w.mu.Unlock()
	if w.Observer != nil {
		w.Observer.Released(j.task.ID, w.cfg.Owner, time.Now())
	}
}

func (w *Worker) jitter(lo, hi time.Duration) time.Duration {
	w.rndMu.Lock()
	defer w.rndMu.Unlock()
	return lo + time.Duration(w.rnd.Int64N(int64(hi-lo)+1))
}

func (w *Worker) deferNow(ctx context.Context, id uuid.UUID, at time.Time) {
	if _, err := w.q.DeferTask(ctx, store.DeferTaskParams{NextAttemptAt: at, ID: id, Owner: &w.cfg.Owner}); err != nil {
		w.logger.Warn("defer failed; lease will expire", "task_id", id, "err", err)
	}
	if w.Observer != nil {
		w.Observer.Released(id, w.cfg.Owner, time.Now())
	}
}

func (w *Worker) cancelNow(ctx context.Context, id uuid.UUID) {
	_, _ = w.q.CancelTask(ctx, store.CancelTaskParams{ID: id, Owner: &w.cfg.Owner})
	if w.Observer != nil {
		w.Observer.Released(id, w.cfg.Owner, time.Now())
	}
}

// process decides and, if allowed, performs one delivery attempt.
func (w *Worker) process(ctx context.Context, j job) result {
	t, c := j.task, j.ctx
	base := result{taskID: t.ID, endpointID: t.EndpointID, tenantID: t.TenantID}
	now := time.Now()
	switch c.EndpointStatus {
	case store.EndpointStatusDisabled:
		base.kind = "cancel"
		return base
	case store.EndpointStatusPaused:
		base.kind, base.nextAt = "defer", now.Add(w.cfg.PausedDefer)
		base.bulkUntil = base.nextAt
		return base
	}
	epKey := t.EndpointID.String()

	// Rate limit first, so a breaker probe slot is never taken and then wasted on a deferral.
	if rl, err := w.limiter.Take(ctx, epKey, float64(c.RateLimitPerSec), int(c.RateLimitPerSec)); err == nil && rl.Wait > 0 {
		if w.metrics != nil {
			w.metrics.RateLimitDeferrals.Inc()
		}
		base.kind, base.nextAt = "defer", now.Add(rl.Wait)
		return base
	}
	verdict, err := w.breaker.Allow(ctx, epKey)
	if err == nil && !verdict.Allowed {
		base.kind, base.nextAt = "defer", now.Add(verdict.Wait+w.jitter(0, time.Second))
		base.bulkUntil = now.Add(verdict.Wait)
		return base
	}

	attemptNo := int(t.AttemptCount) + 1
	sctx := telemetry.ExtractTraceparent(ctx, deref(t.Traceparent))
	sctx, span := otel.Tracer("hookline/worker").Start(sctx, "deliver")
	span.SetAttributes(attribute.String("hookline.task_id", t.ID.String()), attribute.String("hookline.endpoint_id", epKey),
		attribute.Int("hookline.attempt", attemptNo))
	defer span.End()

	started := time.Now()
	code, snippet, headers, retryAfter, sendErr := w.send(sctx, c)
	dur := time.Since(started)
	outcome := Classify(code, sendErr)
	success := outcome == store.AttemptOutcomeSuccess
	if !success {
		span.SetStatus(codes.Error, string(outcome))
	}
	if tr, err := w.breaker.Record(ctx, epKey, success, verdict.Probe); err == nil && tr != breaker.NoChange {
		base.audits = append(base.audits, audit.Entry{Action: "breaker." + string(tr), TargetType: "endpoint", TargetID: t.EndpointID})
		if w.metrics != nil {
			w.metrics.BreakerTransitions.WithLabelValues(string(tr)).Inc()
			w.metrics.SetBreakerOpen(epKey, tr != breaker.ToClosed)
		}
		w.logger.Info("breaker transition", "endpoint_id", epKey, "transition", tr)
	}
	w.rndMu.Lock()
	dec := Decide(w.cfg.Retry, outcome, code, retryAfter, attemptNo, time.Now(), w.rnd)
	w.rndMu.Unlock()

	if w.metrics != nil {
		w.metrics.Attempts.WithLabelValues(string(outcome)).Inc()
		w.metrics.AttemptDuration.Observe(dur.Seconds())
		if attemptNo == 1 && t.ReplayOf == nil {
			w.metrics.DeliveryLag.Observe(started.Sub(c.MessageCreatedAt).Seconds())
		}
	}
	att := &store.InsertAttemptParams{TaskID: t.ID, TenantID: t.TenantID, EndpointID: t.EndpointID, AttemptNo: int32(attemptNo),
		StartedAt: started, DurationMs: ptr(int32(dur.Milliseconds())), Outcome: outcome, RequestHeaders: headers}
	if code > 0 {
		att.StatusCode = ptr(int32(code))
	}
	if snippet != "" {
		att.ResponseSnippet = &snippet
	}
	if sendErr != nil {
		att.ErrorDetail = ptr(truncate(sendErr.Error(), 500))
	}
	base.kind, base.decision, base.attempt, base.disable = "complete", dec, att, dec.DisableEndpoint
	if dec.DisableEndpoint {
		base.audits = append(base.audits, audit.Entry{Action: "endpoint.disabled_gone", TargetType: "endpoint", TargetID: t.EndpointID,
			Metadata: map[string]any{"status_code": code}})
	}
	return base
}

// send performs the signed POST. It returns the status code, the first 2 KB of the body,
// the signature headers sent (for the attempt detail view) and Retry-After.
func (w *Worker) send(ctx context.Context, c store.LoadTaskContextsRow) (int, string, json.RawMessage, string, error) {
	keys, err := w.signingKeys(ctx, c.EndpointID)
	if err != nil {
		return 0, "", nil, "", fmt.Errorf("load signing keys: %w", err)
	}
	msgID := "msg_" + c.MessageID.String()
	ts := time.Now()
	sig := signing.SignAll(keys, msgID, ts, c.Payload)
	hdrs := map[string]string{signing.HeaderID: msgID, signing.HeaderTimestamp: strconv.FormatInt(ts.Unix(), 10),
		signing.HeaderSignature: sig, "content-type": "application/json", "user-agent": UserAgent}
	hb, _ := json.Marshal(hdrs)

	ctx, cancel := context.WithTimeout(ctx, w.cfg.SendTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Url, bytes.NewReader(c.Payload))
	if err != nil {
		return 0, "", hb, "", err
	}
	for k, v := range hdrs {
		req.Header.Set(k, v)
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return 0, "", hb, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, MaxResponseSnippet))
	_, _ = io.CopyN(io.Discard, resp.Body, 64*1024) // drain a little so the connection can be reused
	return resp.StatusCode, toUTF8(body), hb, resp.Header.Get("Retry-After"), nil
}

const keyCacheTTL = 10 * time.Second

func (w *Worker) signingKeys(ctx context.Context, ep uuid.UUID) ([][]byte, error) {
	if v, ok := w.keyCache.Load(ep); ok {
		if ck := v.(cachedKeys); time.Since(ck.at) < keyCacheTTL {
			return ck.keys, nil
		}
	}
	keys, err := w.secrets.SigningKeys(ctx, w.q, ep)
	if err != nil {
		return nil, err
	}
	w.keyCache.Store(ep, cachedKeys{keys: keys, at: time.Now()})
	return keys, nil
}

// writeResults batches results into short transactions. Every task update is guarded by
// lease_owner and status; if the guard matches zero rows the lease was lost (expired and
// reclaimed) and the result, including its attempt row, is discarded.
func (w *Worker) writeResults(in <-chan result) {
	const maxBatch = 100
	batch := make([]result, 0, maxBatch)
	flush := func() {
		if len(batch) == 0 {
			return
		}
		for attempt := 0; ; attempt++ {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := w.writeBatch(ctx, batch)
			cancel()
			if err == nil {
				break
			}
			if attempt >= 20 {
				w.logger.Error("dropping result batch after retries; leases will expire and tasks will be redelivered", "n", len(batch), "err", err)
				break
			}
			w.logger.Warn("result write failed; retrying", "err", err, "attempt", attempt)
			time.Sleep(min(time.Duration(attempt+1)*250*time.Millisecond, 3*time.Second))
		}
		batch = batch[:0]
	}
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	for {
		select {
		case r, ok := <-in:
			if !ok {
				flush()
				return
			}
			batch = append(batch, r)
			if len(batch) == 1 {
				timer.Reset(20 * time.Millisecond)
			}
			if len(batch) >= maxBatch {
				timer.Stop()
				flush()
			}
		case <-timer.C:
			flush()
		}
	}
}

func (w *Worker) writeBatch(ctx context.Context, batch []result) error {
	lost := 0
	err := store.InTx(ctx, w.pool, func(q *store.Queries, _ pgx.Tx) error {
		lost = 0
		for _, r := range batch {
			var n int64
			var err error
			switch r.kind {
			case "defer":
				n, err = q.DeferTask(ctx, store.DeferTaskParams{NextAttemptAt: r.nextAt, ID: r.taskID, Owner: &w.cfg.Owner})
				if err == nil && !r.bulkUntil.IsZero() && w.shouldBulkDefer(r.endpointID) {
					_, err = q.DeferEndpointTasks(ctx, store.DeferEndpointTasksParams{Until: r.bulkUntil, JitterSeconds: 2, EndpointID: r.endpointID})
				}
			case "cancel":
				n, err = q.CancelTask(ctx, store.CancelTaskParams{ID: r.taskID, Owner: &w.cfg.Owner})
			case "complete":
				oc := r.attempt.Outcome
				n, err = q.CompleteTask(ctx, store.CompleteTaskParams{Status: r.decision.Status, NextAttemptAt: r.decision.NextAttemptAt,
					LastOutcome: &oc, LastStatusCode: r.attempt.StatusCode, ID: r.taskID, Owner: &w.cfg.Owner})
				if err == nil && n == 1 {
					err = q.InsertAttempt(ctx, *r.attempt)
				}
			}
			if err != nil {
				return err
			}
			if n == 0 {
				lost++
				continue
			}
			if r.disable {
				reason := "Endpoint returned 410 Gone"
				if _, err := q.DisableEndpointGone(ctx, store.DisableEndpointGoneParams{Reason: &reason, ID: r.endpointID}); err != nil {
					return err
				}
			}
			for _, a := range r.audits {
				if err := audit.System(ctx, q, r.tenantID, a); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err == nil && lost > 0 {
		w.logger.Warn("discarded results for lost leases", "count", lost)
	}
	return err
}

// shouldBulkDefer rate-limits bulk deferral to once per second per endpoint.
func (w *Worker) shouldBulkDefer(ep uuid.UUID) bool {
	w.bulkMu.Lock()
	defer w.bulkMu.Unlock()
	if time.Since(w.lastBulk[ep]) < time.Second {
		return false
	}
	w.lastBulk[ep] = time.Now()
	return true
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func ptr[T any](v T) *T { return &v }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// toUTF8 keeps the snippet valid UTF-8 for PostgreSQL text (binary bodies are replaced).
func toUTF8(b []byte) string {
	return string(bytes.ToValidUTF8(bytes.ReplaceAll(b, []byte{0}, nil), []byte("�")))
}
