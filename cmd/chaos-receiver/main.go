// Command chaos-receiver is a controllable webhook endpoint for tests and demos.
//
//	PUT  /control/<route>  {"failure_rate":1,"status":503,"latency_ms":0,"retry_after":"","secrets":["whsec_..."]}
//	POST /hooks/<route>    receives webhooks
//	GET  /stats            per-route counters, duplicate count and lag percentiles
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/bootstrap"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/chaos"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/config"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
)

func main() {
	logger := telemetry.NewLogger("chaos-receiver")
	cfg, err := config.Load("chaos-receiver")
	if err != nil {
		bootstrap.Fatal(logger, "invalid configuration", err)
	}
	addr := os.Getenv("CHAOS_ADDR")
	if addr == "" {
		addr = ":9000"
	}
	ctx, stop := bootstrap.SignalContext()
	defer stop()
	srv := &http.Server{Addr: addr, Handler: chaos.New(cfg.ChaosSigningSecrets).Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		logger.Info("chaos receiver listening", "addr", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			bootstrap.Fatal(logger, "listen", err)
		}
	}()
	<-ctx.Done()
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
}
