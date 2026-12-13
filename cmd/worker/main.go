// Command worker claims due delivery tasks and delivers signed webhooks. Run as many
// replicas as needed: FOR UPDATE SKIP LOCKED keeps their claims disjoint.
package main

import (
	"errors"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/bootstrap"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/config"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/crypto"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/delivery"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/endpoints"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ratelimit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/redisgate"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
)

func main() {
	logger := telemetry.NewLogger("worker")
	cfg, err := config.Load("worker")
	if err == nil {
		err = errors.Join(cfg.RequireDB(), cfg.RequireCrypto())
	}
	if err != nil {
		bootstrap.Fatal(logger, "invalid configuration", err)
	}
	ctx, stop := bootstrap.SignalContext()
	defer stop()

	shutdownTracing, err := telemetry.InitTracing(ctx, cfg.OTelServiceName, cfg.OTelEndpoint)
	if err != nil {
		bootstrap.Fatal(logger, "tracing", err)
	}
	// Connections: claimer + listener + result writer + headroom (senders never hold one).
	pool, err := bootstrap.OpenPool(ctx, cfg, max(cfg.DBMaxConns, 8))
	if err != nil {
		bootstrap.Fatal(logger, "database", err)
	}
	defer pool.Close()
	rdb, err := bootstrap.OpenRedis(cfg)
	if err != nil {
		bootstrap.Fatal(logger, "redis", err)
	}
	kek, err := crypto.NewLocalKEK(cfg.MasterKeys, cfg.MasterKeyVer)
	if err != nil {
		bootstrap.Fatal(logger, "master key", err)
	}
	metrics := telemetry.NewMetrics()
	metrics.RegisterPool(pool)
	fallback := func(component string) func(error) {
		return func(err error) {
			metrics.RedisFallbacks.WithLabelValues(component).Inc()
			// While Redis is presumed down, operations skip it without a new error: count
			// them, but log only real failures (about one probe per second per process).
			if !errors.Is(err, redisgate.ErrPresumedDown) {
				logger.Warn("redis unavailable, using local fallback", "component", component, "err", err)
			}
		}
	}
	var limiter ratelimit.Limiter = ratelimit.NewLocal()
	var brk breaker.Breaker = breaker.NewLocal(breaker.Defaults)
	if rdb != nil {
		// With Redis down each worker enforces a quarter of the endpoint rate locally (ADR-0005).
		limiter = ratelimit.NewRedis(rdb, 4, fallback("ratelimit"))
		brk = breaker.NewRedis(rdb, breaker.Defaults, fallback("breaker"))
	} else {
		logger.Warn("REDIS_URL not set: rate limits and breakers are per worker process")
	}
	if cfg.MetricsAddr != "" {
		ms := metrics.ServeMetrics(cfg.MetricsAddr, logger)
		defer func() { _ = ms.Close() }()
	}

	w := delivery.New(delivery.Config{
		Concurrency: cfg.WorkerConcurrency, ClaimBatch: cfg.WorkerClaimBatch, EndpointCap: cfg.WorkerEndpointCap,
		LeaseSeconds: cfg.LeaseSeconds, ShutdownGrace: cfg.ShutdownGrace,
		Retry: delivery.RetryPolicy{Base: cfg.RetryBase, Cap: cfg.RetryCap, MaxAttempts: cfg.RetryMaxAttempts},
		SSRF:  ssrf.Policy{AllowHTTP: cfg.AllowHTTP, AllowPrivate: cfg.AllowPrivateIP, AllowAnyPort: cfg.AllowPrivateIP},
	}, pool, endpoints.NewSecrets(crypto.NewEnvelope(kek)), limiter, brk, metrics, logger)
	logger.Info("worker started", "owner", w.Owner(), "concurrency", cfg.WorkerConcurrency, "redis", rdb != nil)
	_ = w.Run(ctx)

	tctx, cancel := contextWithTimeout(5 * time.Second)
	defer cancel()
	_ = shutdownTracing(tctx)
}
