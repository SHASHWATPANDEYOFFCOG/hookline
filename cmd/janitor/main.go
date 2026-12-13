// Command janitor runs singleton maintenance under a PostgreSQL advisory lock.
package main

import (
	"time"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/bootstrap"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/config"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/janitor"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
)

func main() {
	logger := telemetry.NewLogger("janitor")
	cfg, err := config.Load("janitor")
	if err == nil {
		err = cfg.RequireDB()
	}
	if err != nil {
		bootstrap.Fatal(logger, "invalid configuration", err)
	}
	ctx, stop := bootstrap.SignalContext()
	defer stop()
	pool, err := bootstrap.OpenPool(ctx, cfg, 4)
	if err != nil {
		bootstrap.Fatal(logger, "database", err)
	}
	defer pool.Close()
	metrics := telemetry.NewMetrics()
	metrics.RegisterPool(pool)
	if cfg.MetricsAddr != "" {
		ms := metrics.ServeMetrics(cfg.MetricsAddr, logger)
		defer func() { _ = ms.Close() }()
	}
	j := janitor.New(janitor.Config{
		Interval: cfg.JanitorInterval, AutoDisableAfter: cfg.AutoDisableAfter,
		Retention: time.Duration(cfg.RetentionDays) * 24 * time.Hour,
	}, pool, metrics, logger)
	logger.Info("janitor started", "interval", cfg.JanitorInterval, "auto_disable_after", cfg.AutoDisableAfter)
	_ = j.Run(ctx)
	logger.Info("janitor stopped")
}
