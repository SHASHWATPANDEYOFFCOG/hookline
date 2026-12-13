//go:build integration

package delivery_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/chaos"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/crypto"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/delivery"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/endpoints"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/janitor"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/messages"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ratelimit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/replay"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/testutil"
)

var masterKey = bytes.Repeat([]byte("m"), 32)

func quietLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type fixture struct {
	t       *testing.T
	pool    *pgxpool.Pool
	q       *store.Queries
	secrets *endpoints.Secrets
	tenant  uuid.UUID
	app     uuid.UUID
	chaos   *chaos.Receiver
	srv     *httptest.Server
	msgs    *messages.Service
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := testutil.NewDB(t)
	kek, _ := crypto.NewLocalKEK(map[int][]byte{1: masterKey}, 1)
	f := &fixture{t: t, pool: pool, q: store.New(pool), secrets: endpoints.NewSecrets(crypto.NewEnvelope(kek)),
		chaos: chaos.New(nil), msgs: messages.NewService(pool)}
	f.srv = httptest.NewServer(f.chaos.Handler())
	t.Cleanup(f.srv.Close)
	ctx := context.Background()
	tn, err := f.q.CreateTenant(ctx, "t")
	if err != nil {
		t.Fatal(err)
	}
	f.tenant = tn.ID
	app, err := f.q.CreateApp(ctx, store.CreateAppParams{TenantID: tn.ID, Name: "app"})
	if err != nil {
		t.Fatal(err)
	}
	f.app = app.ID
	if _, err := f.q.CreateEventType(ctx, store.CreateEventTypeParams{TenantID: tn.ID, Name: "invoice.paid"}); err != nil {
		t.Fatal(err)
	}
	return f
}

// endpoint creates an endpoint at chaos route `route`, registers its secret with the
// receiver (so signatures are verified) and applies the behaviour.
func (f *fixture) endpoint(route string, rate int32, b chaos.Behaviour) uuid.UUID {
	f.t.Helper()
	ctx := context.Background()
	ep, err := f.q.CreateEndpoint(ctx, store.CreateEndpointParams{TenantID: f.tenant, ApplicationID: f.app,
		Url: f.srv.URL + "/hooks/" + route, RateLimitPerSec: rate})
	if err != nil {
		f.t.Fatal(err)
	}
	secret, err := f.secrets.Create(ctx, f.q, ep.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	b.Secrets = []string{secret}
	f.control(route, b)
	return ep.ID
}

func (f *fixture) control(route string, b chaos.Behaviour) {
	f.t.Helper()
	body, _ := json.Marshal(b)
	req, _ := http.NewRequest("PUT", f.srv.URL+"/control/"+route, bytes.NewReader(body))
	r, err := http.DefaultClient.Do(req)
	if err != nil || r.StatusCode != 204 {
		f.t.Fatalf("control %s: %v %v", route, err, r)
	}
	_ = r.Body.Close()
}

func (f *fixture) publish(n int) {
	f.t.Helper()
	for i := 0; i < n; i++ {
		payload, _ := json.Marshal(map[string]any{"i": i, "sent_at_ms": time.Now().UnixMilli()})
		if _, err := f.msgs.Publish(context.Background(), messages.Request{TenantID: f.tenant, ApplicationID: f.app,
			EventType: "invoice.paid", Payload: payload}); err != nil {
			f.t.Fatal(err)
		}
	}
}

type workerOpt func(*delivery.Config)

func (f *fixture) worker(brk breaker.Breaker, opts ...workerOpt) *delivery.Worker {
	cfg := delivery.Config{Concurrency: 16, ClaimBatch: 50, EndpointCap: 10, LeaseSeconds: 30, PollInterval: 50 * time.Millisecond,
		Retry:       delivery.RetryPolicy{Base: 20 * time.Millisecond, Cap: 100 * time.Millisecond, MaxAttempts: 3},
		SendTimeout: 5 * time.Second, ShutdownGrace: 5 * time.Second,
		SSRF: ssrf.Policy{AllowHTTP: true, AllowPrivate: true, AllowAnyPort: true}}
	for _, o := range opts {
		o(&cfg)
	}
	if brk == nil {
		brk = breaker.NewLocal(breaker.Defaults)
	}
	return delivery.New(cfg, f.pool, f.secrets, ratelimit.NewLocal(), brk, nil, quietLogger())
}

func run(t *testing.T, ws ...*delivery.Worker) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	for _, w := range ws {
		wg.Add(1)
		go func(w *delivery.Worker) { defer wg.Done(); _ = w.Run(ctx) }(w)
	}
	var once sync.Once
	stop = func() { once.Do(func() { cancel(); wg.Wait() }) }
	t.Cleanup(stop)
	return stop
}

func (f *fixture) count(sql string, args ...any) int64 {
	return testutil.Scalar[int64](f.t, f.pool, sql, args...)
}

func TestDeliverySignedAndRecorded(t *testing.T) {
	f := newFixture(t)
	ep := f.endpoint("ok", 100, chaos.Behaviour{})
	f.publish(3)
	run(t, f.worker(nil))
	testutil.Eventually(t, 10*time.Second, "3 tasks succeeded", func() bool {
		return f.count("SELECT count(*) FROM delivery_tasks WHERE status='succeeded'") == 3
	})
	s := f.chaos.Snapshot()["ok"]
	if s.Verified != 3 || s.BadSignature != 0 || s.Duplicates != 0 {
		t.Fatalf("receiver stats: %+v", s)
	}
	var hdrs map[string]string
	var raw []byte
	if err := f.pool.QueryRow(context.Background(), "SELECT request_headers FROM delivery_attempts WHERE endpoint_id=$1 LIMIT 1", ep).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(raw, &hdrs)
	if hdrs["webhook-signature"] == "" || hdrs["webhook-id"] == "" || hdrs["user-agent"] != "Hookline/1.0" {
		t.Fatalf("attempt must record the headers sent: %v", hdrs)
	}
	if n := f.count("SELECT count(*) FROM delivery_attempts WHERE outcome='success' AND status_code=204 AND attempt_no=1"); n != 3 {
		t.Fatalf("attempt rows: %d", n)
	}
}

func TestRetriesDeadLetterAndGone(t *testing.T) {
	f := newFixture(t)
	failing := f.endpoint("fail", 100, chaos.Behaviour{FailureRate: 1, Status: 500})
	gone := f.endpoint("gone", 100, chaos.Behaviour{FailureRate: 1, Status: 410})
	f.publish(1)
	run(t, f.worker(nil))
	testutil.Eventually(t, 10*time.Second, "both tasks dead", func() bool {
		return f.count("SELECT count(*) FROM delivery_tasks WHERE status='dead'") == 2
	})
	if n := f.count("SELECT attempt_count FROM delivery_tasks WHERE endpoint_id=$1", failing); n != 3 {
		t.Fatalf("500s must retry to RETRY_MAX_ATTEMPTS=3, got %d attempts", n)
	}
	if n := f.count("SELECT count(*) FROM delivery_attempts WHERE endpoint_id=$1 AND outcome='http_5xx'", failing); n != 3 {
		t.Fatalf("want 3 attempt rows, got %d", n)
	}
	if n := f.count("SELECT attempt_count FROM delivery_tasks WHERE endpoint_id=$1", gone); n != 1 {
		t.Fatalf("410 must dead-letter after one attempt, got %d", n)
	}
	if n := f.count("SELECT count(*) FROM endpoints WHERE id=$1 AND status='disabled' AND disabled_reason IS NOT NULL", gone); n != 1 {
		t.Fatal("410 must disable the endpoint")
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE action='endpoint.disabled_gone' AND target_id=$1 AND actor_type='system'", gone); n != 1 {
		t.Fatal("410 disable must be audited")
	}
}

func TestRetryAfterHonoured(t *testing.T) {
	f := newFixture(t)
	ep := f.endpoint("slowdown", 100, chaos.Behaviour{FailureRate: 1, Status: 429, RetryAfter: "30"})
	f.publish(1)
	stop := run(t, f.worker(nil, func(c *delivery.Config) { c.Retry.Cap = time.Hour }))
	testutil.Eventually(t, 10*time.Second, "first attempt recorded", func() bool {
		return f.count("SELECT attempt_count FROM delivery_tasks WHERE endpoint_id=$1", ep) == 1
	})
	stop()
	secs := testutil.Scalar[float64](t, f.pool, "SELECT extract(epoch FROM next_attempt_at - now()) FROM delivery_tasks WHERE endpoint_id=$1", ep)
	if secs < 25 || secs > 31 {
		t.Fatalf("Retry-After: 30 should push the next attempt ~30 s out, got %.1fs", secs)
	}
}

func TestRateLimitDefersWithoutCountingAttempts(t *testing.T) {
	f := newFixture(t)
	ep := f.endpoint("limited", 1, chaos.Behaviour{}) // 1 req/s, burst 1
	f.publish(5)
	stop := run(t, f.worker(nil))
	time.Sleep(1500 * time.Millisecond)
	stop()
	delivered := f.count("SELECT count(*) FROM delivery_tasks WHERE endpoint_id=$1 AND status='succeeded'", ep)
	if delivered < 1 || delivered > 3 {
		t.Fatalf("at 1 req/s about 2 deliveries fit in 1.5 s, got %d", delivered)
	}
	if n := f.count("SELECT count(*) FROM delivery_tasks WHERE endpoint_id=$1 AND status='pending' AND attempt_count > 0", ep); n != 0 {
		t.Fatalf("rate-limited tasks must not count attempts, %d did", n)
	}
	if n := f.count("SELECT count(*) FROM delivery_attempts WHERE endpoint_id=$1", ep); n != delivered {
		t.Fatalf("attempt rows (%d) must equal deliveries (%d)", n, delivered)
	}
}

func TestBreakerOpensAndDefers(t *testing.T) {
	f := newFixture(t)
	ep := f.endpoint("down", 1000, chaos.Behaviour{FailureRate: 1, Status: 503})
	f.publish(15)
	brk := breaker.NewLocal(breaker.Defaults)
	stop := run(t, f.worker(brk, func(c *delivery.Config) {
		c.Concurrency = 1 // deterministic ordering for the assertion
		c.Retry = delivery.RetryPolicy{Base: time.Hour, Cap: time.Hour, MaxAttempts: 10}
	}))
	testutil.Eventually(t, 10*time.Second, "breaker opened", func() bool {
		return f.count("SELECT count(*) FROM audit_log WHERE action='breaker.opened' AND target_id=$1", ep) == 1
	})
	time.Sleep(300 * time.Millisecond)
	stop()
	if n := f.count("SELECT count(*) FROM delivery_attempts WHERE endpoint_id=$1", ep); n != 10 {
		t.Fatalf("breaker should open after exactly 10 failed attempts, saw %d attempts", n)
	}
	if n := f.count("SELECT count(*) FROM delivery_tasks WHERE endpoint_id=$1 AND attempt_count=0 AND status='pending'", ep); n != 5 {
		t.Fatalf("the 5 tasks claimed after the breaker opened must be deferred without an attempt, got %d", n)
	}
	// Bulk deferral: every remaining task is pushed past the 30 s cool-off in one UPDATE,
	// so none is claimed (and re-deferred) again before the breaker can probe.
	if n := f.count("SELECT count(*) FROM delivery_tasks WHERE endpoint_id=$1 AND status='pending' AND attempt_count=0 AND next_attempt_at > now() + interval '25 seconds'", ep); n != 5 {
		t.Fatalf("all 5 remaining tasks must be deferred past the cool-off, got %d", n)
	}
	if st, _ := brk.State(context.Background(), ep.String()); st != breaker.Open {
		t.Fatalf("breaker state %s", st)
	}
}

// TestFailureIsolation: a slow endpoint (2 s responses) must not delay a healthy one,
// because the per-endpoint in-flight cap stops it occupying the sender pool.
func TestFailureIsolation(t *testing.T) {
	f := newFixture(t)
	slow := f.endpoint("slow", 1000, chaos.Behaviour{LatencyMS: 2000})
	healthy := f.endpoint("healthy", 1000, chaos.Behaviour{})
	f.publish(30) // 60 tasks
	start := time.Now()
	run(t, f.worker(nil, func(c *delivery.Config) { c.Concurrency = 8; c.EndpointCap = 2 }))
	testutil.Eventually(t, 10*time.Second, "healthy endpoint drained", func() bool {
		return f.count("SELECT count(*) FROM delivery_tasks WHERE endpoint_id=$1 AND status='succeeded'", healthy) == 30
	})
	elapsed := time.Since(start)
	slowDone := f.count("SELECT count(*) FROM delivery_tasks WHERE endpoint_id=$1 AND status='succeeded'", slow)
	t.Logf("healthy endpoint: 30 deliveries in %v while slow endpoint had finished %d/30", elapsed, slowDone)
	if elapsed > 3*time.Second {
		t.Fatalf("healthy deliveries took %v: the slow endpoint is starving the pool", elapsed)
	}
	if slowDone >= 30 {
		t.Fatal("test invalid: slow endpoint finished first")
	}
}

type claimLog struct {
	mu     sync.Mutex
	claims map[uuid.UUID][]string
}

func (c *claimLog) Claimed(id uuid.UUID, owner string, _ time.Time) {
	c.mu.Lock()
	c.claims[id] = append(c.claims[id], owner)
	c.mu.Unlock()
}
func (c *claimLog) Released(uuid.UUID, string, time.Time) {}

// TestConcurrentClaimNoDoubleLease: 8 workers race over 10,000 tasks. Every task must be
// claimed exactly once (all deliveries succeed, so any second claim would be a double
// lease) and the receiver must see no duplicate webhook-id.
func TestConcurrentClaimNoDoubleLease(t *testing.T) {
	f := newFixture(t)
	const endpointsN, messagesN = 20, 500
	for i := 0; i < endpointsN; i++ {
		f.endpoint(fmt.Sprintf("ep%02d", i), 1000, chaos.Behaviour{})
	}
	f.publish(messagesN)
	if n := f.count("SELECT count(*) FROM delivery_tasks"); n != endpointsN*messagesN {
		t.Fatalf("setup: %d tasks", n)
	}
	log := &claimLog{claims: map[uuid.UUID][]string{}}
	var ws []*delivery.Worker
	for i := 0; i < 8; i++ {
		w := f.worker(nil, func(c *delivery.Config) { c.Concurrency = 32; c.ClaimBatch = 100; c.EndpointCap = 1000 })
		w.Observer = log
		ws = append(ws, w)
	}
	start := time.Now()
	stop := run(t, ws...)
	testutil.Eventually(t, 120*time.Second, "10,000 tasks succeeded", func() bool {
		return f.count("SELECT count(*) FROM delivery_tasks WHERE status='succeeded'") == endpointsN*messagesN
	})
	elapsed := time.Since(start)
	stop()
	owners := map[string]int{}
	for id, cs := range log.claims {
		if len(cs) != 1 {
			t.Fatalf("task %s claimed %d times by %v", id, len(cs), cs)
		}
		owners[cs[0]]++
	}
	if len(log.claims) != endpointsN*messagesN {
		t.Fatalf("observed %d claimed tasks", len(log.claims))
	}
	dups := int64(0)
	for _, s := range f.chaos.Snapshot() {
		dups += s.Duplicates
		if s.BadSignature != 0 {
			t.Fatalf("bad signatures: %+v", s)
		}
	}
	if dups != 0 {
		t.Fatalf("receiver saw %d duplicate deliveries", dups)
	}
	if n := f.count("SELECT count(*) FROM delivery_attempts"); n != endpointsN*messagesN {
		t.Fatalf("attempt rows %d", n)
	}
	t.Logf("10,000 tasks, 8 workers, %v; claims per worker: %v", elapsed, owners)
	if len(owners) < 4 {
		t.Fatalf("work was not spread across workers: %v", owners)
	}
}

func TestLeaseExpiryAndGuardedWrites(t *testing.T) {
	f := newFixture(t)
	f.endpoint("x", 100, chaos.Behaviour{})
	f.publish(1)
	ctx := context.Background()
	a, b := "worker-a", "worker-b"
	claimed, err := f.q.ClaimTasks(ctx, store.ClaimTasksParams{Owner: &a, LeaseSeconds: 1, Batch: 10})
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim A: %v %d", err, len(claimed))
	}
	id := claimed[0].ID
	// A second claim while the lease is live gets nothing.
	if again, _ := f.q.ClaimTasks(ctx, store.ClaimTasksParams{Owner: &b, LeaseSeconds: 30, Batch: 10}); len(again) != 0 {
		t.Fatal("leased task was claimed twice")
	}
	time.Sleep(1200 * time.Millisecond)
	janitor.New(janitor.Config{MaintenanceEvery: time.Hour * 1000}, f.pool, nil, quietLogger()).Tick(ctx)
	if st := testutil.Scalar[string](t, f.pool, "SELECT status::text FROM delivery_tasks WHERE id=$1", id); st != "pending" {
		t.Fatalf("janitor must return expired leases to pending, status=%s", st)
	}
	claimedB, _ := f.q.ClaimTasks(ctx, store.ClaimTasksParams{Owner: &b, LeaseSeconds: 30, Batch: 10})
	if len(claimedB) != 1 {
		t.Fatal("B could not reclaim the recovered task")
	}
	oc := store.AttemptOutcomeSuccess
	params := store.CompleteTaskParams{Status: store.TaskStatusSucceeded, NextAttemptAt: time.Now(), LastOutcome: &oc, ID: id, Owner: &a}
	if n, _ := f.q.CompleteTask(ctx, params); n != 0 {
		t.Fatal("stale owner A must not be able to write a result")
	}
	params.Owner = &b
	if n, _ := f.q.CompleteTask(ctx, params); n != 1 {
		t.Fatal("current owner B must be able to write")
	}
}

func TestGracefulShutdownFinishesInFlight(t *testing.T) {
	f := newFixture(t)
	f.endpoint("slowish", 1000, chaos.Behaviour{LatencyMS: 700})
	f.publish(5)
	w := f.worker(nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = w.Run(ctx); close(done) }()
	testutil.Eventually(t, 5*time.Second, "requests in flight", func() bool {
		return f.chaos.Snapshot()["slowish"].Received >= 1
	})
	cancel() // SIGTERM
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not stop")
	}
	if n := f.count("SELECT count(*) FROM delivery_tasks WHERE status='in_flight'"); n != 0 {
		t.Fatalf("%d leases left behind after shutdown", n)
	}
	inflight := f.chaos.Snapshot()["slowish"].Received
	if n := f.count("SELECT count(*) FROM delivery_tasks WHERE status='succeeded'"); n != inflight {
		t.Fatalf("sends in flight at SIGTERM (%d) must finish and be recorded, %d recorded", inflight, n)
	}
}

// TestKill9Recovery runs the real worker binary, kills it hard mid-delivery, and checks
// that the janitor and a second worker finish every message: zero lost.
func TestKill9Recovery(t *testing.T) {
	f := newFixture(t)
	f.endpoint("k9", 1000, chaos.Behaviour{LatencyMS: 1500})
	f.publish(30)

	bin := filepath.Join(t.TempDir(), "worker")
	if os.PathSeparator == '\\' {
		bin += ".exe"
	}
	build := exec.Command("go", "build", "-o", bin, "github.com/SHASHWATPANDEYOFFCOG/hookline/cmd/worker")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build worker: %v\n%s", err, out)
	}
	cmd := exec.Command(bin)
	cmd.Env = append(os.Environ(), "HOOKLINE_ENV=test", "DATABASE_URL="+testutil.DatabaseURL(f.pool),
		"MASTER_ENCRYPTION_KEY=bW1tbW1tbW1tbW1tbW1tbW1tbW1tbW1tbW1tbW1tbW0=", "LEASE_SECONDS=5",
		"ALLOW_HTTP_ENDPOINTS=true", "SSRF_ALLOW_PRIVATE=true", "WORKER_CONCURRENCY=16", "REDIS_URL=", "METRICS_ADDR=")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	testutil.Eventually(t, 15*time.Second, "worker mid-delivery", func() bool {
		return f.count("SELECT count(*) FROM delivery_tasks WHERE status='in_flight'") >= 5
	})
	if err := cmd.Process.Kill(); err != nil { // SIGKILL on Unix, TerminateProcess on Windows
		t.Fatal(err)
	}
	_ = cmd.Wait()
	orphaned := f.count("SELECT count(*) FROM delivery_tasks WHERE status='in_flight'")
	t.Logf("killed worker with %d tasks leased", orphaned)
	if orphaned == 0 {
		t.Fatal("test invalid: nothing was in flight at the kill")
	}

	f.control("k9", chaos.Behaviour{}) // drop the 1.5 s latency so recovery is quick
	jan := janitor.New(janitor.Config{Interval: 200 * time.Millisecond, MaintenanceEvery: 1000 * time.Hour}, f.pool, nil, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})))
	jctx, jcancel := context.WithCancel(context.Background())
	defer jcancel()
	go func() { _ = jan.Run(jctx) }()
	run(t, f.worker(nil))
	deadline := time.Now().Add(30 * time.Second)
	for f.count("SELECT count(*) FROM delivery_tasks WHERE status='succeeded'") != 30 {
		if time.Now().After(deadline) {
			rows, err := f.pool.Query(context.Background(), "SELECT status::text, attempt_count, coalesce(lease_owner,''), coalesce(last_outcome::text,''), extract(epoch from next_attempt_at - now())::float8, coalesce(extract(epoch from lease_expires_at - now())::float8, -1) FROM delivery_tasks WHERE status <> 'succeeded'")
			if err != nil {
				t.Logf("diag query: %v", err)
			}
			for rows != nil && rows.Next() {
				var st, owner, oc string
				var n int32
				var d, le float64
				if err := rows.Scan(&st, &n, &owner, &oc, &d, &le); err != nil {
					t.Logf("scan: %v", err)
				}
				t.Logf("stuck task: status=%s attempts=%d owner=%q last=%s next_in=%.1fs lease_in=%.1fs", st, n, owner, oc, d, le)
			}
			t.Logf("total tasks=%d succeeded=%d", f.count("SELECT count(*) FROM delivery_tasks"), f.count("SELECT count(*) FROM delivery_tasks WHERE status='succeeded'"))
			t.Fatalf("not all tasks succeeded after recovery; receiver: %+v", f.chaos.Snapshot()["k9"])
		}
		time.Sleep(100 * time.Millisecond)
	}
	if n := f.count("SELECT count(*) FROM delivery_tasks"); n != 30 {
		t.Fatalf("task count changed: %d", n)
	}
	if d := f.chaos.Distinct("k9"); d != 30 {
		t.Fatalf("receiver saw %d distinct webhook-ids, want all 30 (zero lost)", d)
	}
	t.Logf("duplicates delivered (at-least-once, deduped by webhook-id): %d", f.chaos.Snapshot()["k9"].Duplicates)
}

func TestReplayChunkingAndResume(t *testing.T) {
	f := newFixture(t)
	ep := f.endpoint("replay", 1000, chaos.Behaviour{})
	f.publish(1)
	ctx := context.Background()
	// 2,500 dead tasks for the same message (synthetic history).
	testutil.MustExec(t, f.pool, `INSERT INTO delivery_tasks (tenant_id, message_id, message_created_at, endpoint_id, status, attempt_count, created_at)
		SELECT t.tenant_id, t.message_id, t.message_created_at, t.endpoint_id, 'dead', 10, now() - interval '1 hour'
		FROM delivery_tasks t, generate_series(1, 2500) LIMIT 2500`)
	testutil.MustExec(t, f.pool, "DELETE FROM delivery_tasks WHERE status='pending'")
	job, err := f.q.CreateReplayJob(ctx, store.CreateReplayJobParams{TenantID: f.tenant, EndpointID: ep,
		Since: time.Now().Add(-2 * time.Hour), Until: time.Now().Add(time.Hour), Statuses: []store.TaskStatus{store.TaskStatusDead}})
	if err != nil {
		t.Fatal(err)
	}
	// One chunk, then "crash".
	if worked, _, err := replay.ProcessChunk(ctx, f.pool, replay.ChunkSize); err != nil || !worked {
		t.Fatalf("chunk 1: %v %v", worked, err)
	}
	j, _ := f.q.GetReplayJob(ctx, store.GetReplayJobParams{TenantID: f.tenant, ID: job.ID})
	if j.TasksCreated != 1000 || j.State != store.ReplayStateRunning {
		t.Fatalf("after one chunk: %+v", j)
	}
	// A fresh process resumes from the cursor.
	for i := 0; i < 10; i++ {
		worked, _, err := replay.ProcessChunk(ctx, f.pool, replay.ChunkSize)
		if err != nil {
			t.Fatal(err)
		}
		if !worked {
			break
		}
	}
	j, _ = f.q.GetReplayJob(ctx, store.GetReplayJobParams{TenantID: f.tenant, ID: job.ID})
	if j.TasksCreated != 2500 || j.State != store.ReplayStateCompleted {
		t.Fatalf("final job: %+v", j)
	}
	if n := f.count("SELECT count(DISTINCT replay_of) FROM delivery_tasks WHERE replay_of IS NOT NULL"); n != 2500 {
		t.Fatalf("each source task must be replayed exactly once, distinct=%d", n)
	}
	if n := f.count("SELECT count(*) FROM delivery_tasks WHERE replay_of IS NOT NULL AND status='pending'"); n != 2500 {
		t.Fatalf("replayed tasks must be pending, got %d", n)
	}
}

func TestPartitionMaintenanceAndAutoDisable(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	testutil.MustExec(t, f.pool, "SELECT hookline_ensure_partitions('messages', '2025-01-01', 1)")
	j := janitor.New(janitor.Config{Retention: 30 * 24 * time.Hour, AutoDisableAfter: 72 * time.Hour, MaintenanceEvery: time.Nanosecond},
		f.pool, nil, quietLogger())
	if err := j.Maintenance(ctx); err != nil {
		t.Fatal(err)
	}
	if n := f.count("SELECT count(*) FROM pg_class WHERE relname = 'messages_y2025m01'"); n != 0 {
		t.Fatal("partition past retention not dropped")
	}
	next := time.Now().UTC().AddDate(0, 2, 0)
	name := fmt.Sprintf("delivery_attempts_y%04dm%02d", next.Year(), int(next.Month()))
	if n := f.count("SELECT count(*) FROM pg_class WHERE relname = $1", name); n != 1 {
		t.Fatalf("future partition %s missing", name)
	}

	ep := f.endpoint("dying", 100, chaos.Behaviour{})
	testutil.MustExec(t, f.pool, "UPDATE endpoints SET failing_since = now() - interval '4 days' WHERE id=$1", ep)
	j.Tick(ctx)
	if n := f.count("SELECT count(*) FROM endpoints WHERE id=$1 AND status='disabled'", ep); n != 1 {
		t.Fatal("endpoint failing for 4 days (threshold 72h) must be auto-disabled")
	}
	if n := f.count("SELECT count(*) FROM audit_log WHERE action='endpoint.auto_disabled' AND target_id=$1", ep); n != 1 {
		t.Fatal("auto-disable must be audited")
	}
	_ = pgx.ErrNoRows
}
