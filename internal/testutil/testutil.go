// Package testutil provides real PostgreSQL and Redis for integration tests.
//
// PostgreSQL: if TEST_DATABASE_URL is set (CI service container or a local server), each
// call creates a fresh, migrated database and drops it afterwards. Otherwise a
// postgres:18 container is started with testcontainers-go (requires Docker).
//
// Redis: TEST_REDIS_URL, else a redis:8 container; tests that need Redis skip with a
// clear message when neither is available, or fail when TEST_REQUIRE_SERVICES is set (CI).
package testutil

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	tcredis "github.com/testcontainers/testcontainers-go/modules/redis"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/bootstrap"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
)

var (
	containerOnce sync.Once
	containerURL  string
	containerErr  error
)

func baseURL(t testing.TB) string {
	if u := os.Getenv("TEST_DATABASE_URL"); u != "" {
		return u
	}
	containerOnce.Do(func() {
		ctx := context.Background()
		c, err := tcpostgres.Run(ctx, "postgres:18",
			tcpostgres.WithDatabase("hookline"), tcpostgres.WithUsername("hookline"), tcpostgres.WithPassword("hookline"),
			testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(60*time.Second)))
		if err != nil {
			containerErr = err
			return
		}
		containerURL, containerErr = c.ConnectionString(ctx, "sslmode=disable")
	})
	if containerErr != nil {
		t.Fatalf("no TEST_DATABASE_URL and testcontainers failed (is Docker running?): %v", containerErr)
	}
	return containerURL
}

// NewDB returns a pool on a fresh, fully migrated database dropped at test cleanup.
func NewDB(t testing.TB) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	base := baseURL(t)
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	name := "hl_test_" + strings.ReplaceAll(uuid.NewString()[:13], "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create database: %v", err)
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	if err := bootstrap.Migrate(ctx, dbURL); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	pc, err := pgxpool.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	pc.MaxConns = 40
	store.ConfigurePool(pc)
	pool, err := pgxpool.NewWithConfig(ctx, pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	return pool
}

// DatabaseURL returns the URL of the pool's database (for spawning worker processes).
func DatabaseURL(pool *pgxpool.Pool) string { return pool.Config().ConnString() }

var (
	redisOnce sync.Once
	redisURL  string
	redisErr  error
)

// unavailable skips a test whose Redis is missing, except when the run requires real services
// (CI sets TEST_REQUIRE_SERVICES=1): there a skip would silently leave code untested.
func unavailable(t testing.TB, format string, args ...any) {
	t.Helper()
	msg := fmt.Sprintf(format, args...)
	if os.Getenv("TEST_REQUIRE_SERVICES") != "" {
		t.Fatal("required service unavailable: " + msg)
	}
	t.Skip("SKIPPED (blocked): " + msg)
}

// NewRedis returns a client on a flushed Redis DB, or skips the test if none is available.
func NewRedis(t testing.TB) redis.UniversalClient {
	t.Helper()
	u := os.Getenv("TEST_REDIS_URL")
	if u == "" {
		redisOnce.Do(func() {
			ctx := context.Background()
			c, err := tcredis.Run(ctx, "redis:8")
			if err != nil {
				redisErr = err
				return
			}
			redisURL, redisErr = c.ConnectionString(ctx)
		})
		if redisErr != nil {
			unavailable(t, "needs real Redis 8 via TEST_REDIS_URL or Docker: %v", redisErr)
		}
		u = redisURL
	}
	opt, err := redis.ParseURL(u)
	if err != nil {
		t.Fatal(err)
	}
	c := redis.NewClient(opt)
	if err := c.FlushDB(context.Background()).Err(); err != nil {
		unavailable(t, "Redis at %s unreachable: %v", u, err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// Eventually polls cond until it returns true or the timeout elapses.
func Eventually(t testing.TB, timeout time.Duration, msg string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for: %s", timeout, msg)
}

// MustExec runs SQL in tests.
func MustExec(t testing.TB, pool *pgxpool.Pool, sql string, args ...any) {
	t.Helper()
	if _, err := pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

// Scalar queries one value.
func Scalar[T any](t testing.TB, pool *pgxpool.Pool, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("query %q: %v", sql, err)
	}
	return v
}
