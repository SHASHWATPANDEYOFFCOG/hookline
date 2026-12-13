// Command api serves the Hookline REST API.
//
//	api            serve HTTP (default)
//	api migrate    apply database migrations and exit
//	api seed       create clearly-labelled demo data for local use and exit
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/api"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/auth"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/bootstrap"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/breaker"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/config"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/crypto"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/endpoints"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/messages"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ratelimit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/redisgate"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/ssrf"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
)

func main() {
	logger := telemetry.NewLogger("api")
	cfg, err := config.Load("api")
	if err == nil {
		err = cfg.RequireDB()
	}
	if err != nil {
		bootstrap.Fatal(logger, "invalid configuration", err)
	}
	ctx, stop := bootstrap.SignalContext()
	defer stop()

	if len(os.Args) > 1 && os.Args[1] == "migrate" {
		if err := bootstrap.Migrate(ctx, cfg.DatabaseURL); err != nil {
			bootstrap.Fatal(logger, "migrate", err)
		}
		logger.Info("migrations applied")
		return
	}
	if err := errors.Join(cfg.RequireAuth(), cfg.RequireCrypto()); err != nil {
		bootstrap.Fatal(logger, "invalid configuration", err)
	}

	shutdownTracing, err := telemetry.InitTracing(ctx, cfg.OTelServiceName, cfg.OTelEndpoint)
	if err != nil {
		bootstrap.Fatal(logger, "tracing", err)
	}
	pool, err := bootstrap.OpenPool(ctx, cfg, cfg.DBMaxConns)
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
	secrets := endpoints.NewSecrets(crypto.NewEnvelope(kek))

	if len(os.Args) > 1 && os.Args[1] == "seed" {
		if err := seed(ctx, pool, secrets, logger); err != nil {
			bootstrap.Fatal(logger, "seed", err)
		}
		return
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
	// Without Redis the API cannot see the workers' in-process breaker state, so it reports
	// "unknown" (nil breaker) rather than guessing.
	var brk breaker.Breaker
	if rdb != nil {
		// API replicas each fall back to half the per-key rate if Redis is down.
		limiter = ratelimit.NewRedis(rdb, 2, fallback("api_ratelimit"))
		brk = breaker.NewRedis(rdb, breaker.Defaults, fallback("api_breaker"))
	} else {
		logger.Warn("REDIS_URL not set: API key limits are per process and breaker state is unknown to the API")
	}

	srv := api.New(api.Deps{
		Pool: pool, Signer: auth.NewSigner(cfg.JWTSigningKey), Secrets: secrets, Messages: messages.NewService(pool),
		Limiter: limiter, Breaker: brk, Redis: rdb, Cfg: cfg, Logger: logger, Metrics: metrics,
		SSRF: ssrf.Policy{AllowHTTP: cfg.AllowHTTP, AllowPrivate: cfg.AllowPrivateIP, AllowAnyPort: cfg.AllowPrivateIP},
	})
	httpSrv := &http.Server{
		Addr: cfg.HTTPAddr, Handler: srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 120 * time.Second,
	}
	var metricsSrv *http.Server
	if cfg.MetricsAddr != "" {
		metricsSrv = metrics.ServeMetrics(cfg.MetricsAddr, logger)
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("api listening", "addr", cfg.HTTPAddr, "env", cfg.Env, "redis", rdb != nil)
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			bootstrap.Fatal(logger, "http server", err)
		}
	}
	// Graceful shutdown: stop accepting, let in-flight requests finish, then exit.
	logger.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownGrace)
	defer cancel()
	if err := httpSrv.Shutdown(sctx); err != nil {
		logger.Error("http shutdown", "err", err)
	}
	if metricsSrv != nil {
		_ = metricsSrv.Shutdown(sctx)
	}
	_ = shutdownTracing(sctx)
	logger.Info("stopped")
}
