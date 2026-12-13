// Package bootstrap holds start-up code shared by the binaries: signal handling,
// database and Redis connections, and migrations.
package bootstrap

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/redis/go-redis/v9"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/db"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/config"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

// SignalContext is cancelled on SIGINT or SIGTERM.
func SignalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// Fatal logs and exits; used only during start-up.
func Fatal(logger *slog.Logger, msg string, err error) {
	logger.Error(msg, "err", err)
	os.Exit(1)
}

// OpenPool connects to PostgreSQL, retrying for up to 30 s so containers can start in any order.
func OpenPool(ctx context.Context, cfg *config.Config, maxConns int32) (*pgxpool.Pool, error) {
	pc, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	pc.MaxConns = maxConns
	pc.MaxConnIdleTime = 5 * time.Minute
	pc.HealthCheckPeriod = 15 * time.Second
	pc.ConnConfig.RuntimeParams["application_name"] = cfg.OTelServiceName
	store.ConfigurePool(pc)
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err = pool.Ping(pctx)
		cancel()
		if err == nil {
			return pool, nil
		}
		if time.Now().After(deadline) || ctx.Err() != nil {
			pool.Close()
			return nil, fmt.Errorf("postgres not reachable: %w", err)
		}
		time.Sleep(time.Second)
	}
}

// OpenRedis returns nil when REDIS_URL is unset (local mode).
func OpenRedis(cfg *config.Config) (redis.UniversalClient, error) {
	if cfg.RedisURL == "" {
		return nil, nil
	}
	opt, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return nil, fmt.Errorf("parse REDIS_URL: %w", err)
	}
	opt.DialTimeout = 500 * time.Millisecond
	opt.ReadTimeout = 300 * time.Millisecond
	opt.WriteTimeout = 300 * time.Millisecond
	opt.MaxRetries = 1
	return redis.NewClient(opt), nil
}

// Migrate applies embedded migrations with goose.
func Migrate(ctx context.Context, databaseURL string) error {
	pc, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return err
	}
	sqlDB := stdlib.OpenDB(*pc.ConnConfig)
	defer func(d *sql.DB) { _ = d.Close() }(sqlDB)
	goose.SetBaseFS(db.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return goose.UpContext(ctx, sqlDB, "migrations")
}
