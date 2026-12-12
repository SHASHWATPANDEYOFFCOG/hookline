// Package config loads and validates process configuration from environment variables.
// Every binary calls Load at startup and exits on error (fail fast on bad config).
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds every setting used by any Hookline binary. Each binary validates only the
// fields it needs via the Require* helpers so the chaos receiver does not demand a database.
type Config struct {
	Env            string // "development" or "production"
	HTTPAddr       string
	DatabaseURL    string
	DBMaxConns     int32
	RedisURL       string
	JWTSigningKey  []byte
	MasterKeys     map[int][]byte // key_version -> 32-byte AES key
	MasterKeyVer   int            // version used for new encryptions
	AllowHTTP      bool           // ALLOW_HTTP_ENDPOINTS: dev-only, permits http:// receivers
	AllowPrivateIP bool           // SSRF_ALLOW_PRIVATE: dev/test only, permits loopback receivers
	CookieSecure   bool
	PublicBaseURL  string

	WorkerConcurrency   int
	WorkerClaimBatch    int
	WorkerEndpointCap   int
	LeaseSeconds        int
	RetryBase           time.Duration
	RetryCap            time.Duration
	RetryMaxAttempts    int
	ShutdownGrace       time.Duration
	AutoDisableAfter    time.Duration
	RetentionDays       int
	JanitorInterval     time.Duration
	APIKeyRatePerSec    int
	APIKeyBurst         int
	ChaosSigningSecrets []string

	OTelEndpoint    string
	OTelServiceName string
	MetricsAddr     string
}

// Load reads the environment. It returns every validation problem at once so an operator
// can fix a broken .env in one pass.
func Load(service string) (*Config, error) {
	var errs []error
	c := &Config{
		Env:                 getenv("HOOKLINE_ENV", "development"),
		HTTPAddr:            getenv("HTTP_ADDR", ":8080"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		RedisURL:            os.Getenv("REDIS_URL"),
		PublicBaseURL:       getenv("PUBLIC_BASE_URL", "http://localhost:3000"),
		OTelEndpoint:        os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"),
		OTelServiceName:     getenv("OTEL_SERVICE_NAME", "hookline-"+service),
		MetricsAddr:         getenv("METRICS_ADDR", ""),
		MasterKeys:          map[int][]byte{},
		ChaosSigningSecrets: splitNonEmpty(os.Getenv("CHAOS_SIGNING_SECRETS")),
	}
	c.DBMaxConns = int32(intVar("DB_MAX_CONNS", 10, 1, 500, &errs))
	c.AllowHTTP = boolVar("ALLOW_HTTP_ENDPOINTS", false, &errs)
	c.AllowPrivateIP = boolVar("SSRF_ALLOW_PRIVATE", false, &errs)
	c.CookieSecure = boolVar("COOKIE_SECURE", c.Env == "production", &errs)
	c.WorkerConcurrency = intVar("WORKER_CONCURRENCY", 64, 1, 4096, &errs)
	c.WorkerClaimBatch = intVar("WORKER_CLAIM_BATCH", 100, 1, 1000, &errs)
	c.WorkerEndpointCap = intVar("WORKER_ENDPOINT_INFLIGHT_CAP", 10, 1, 1000, &errs)
	c.LeaseSeconds = intVar("LEASE_SECONDS", 60, 5, 3600, &errs)
	c.RetryBase = durVar("RETRY_BASE", 5*time.Second, &errs)
	c.RetryCap = durVar("RETRY_CAP", 4*time.Hour, &errs)
	c.RetryMaxAttempts = intVar("RETRY_MAX_ATTEMPTS", 10, 1, 100, &errs)
	c.ShutdownGrace = durVar("SHUTDOWN_GRACE", 20*time.Second, &errs)
	c.AutoDisableAfter = durVar("AUTO_DISABLE_AFTER", 72*time.Hour, &errs)
	c.RetentionDays = intVar("RETENTION_DAYS", 30, 1, 3650, &errs)
	c.JanitorInterval = durVar("JANITOR_INTERVAL", 10*time.Second, &errs)
	c.APIKeyRatePerSec = intVar("API_KEY_RATE_PER_SEC", 50, 1, 100000, &errs)
	c.APIKeyBurst = intVar("API_KEY_BURST", 100, 1, 100000, &errs)

	if c.Env != "development" && c.Env != "production" && c.Env != "test" {
		errs = append(errs, fmt.Errorf("HOOKLINE_ENV must be development, test or production, got %q", c.Env))
	}
	if c.RetryBase > c.RetryCap {
		errs = append(errs, errors.New("RETRY_BASE must not exceed RETRY_CAP"))
	}
	if c.Env == "production" && (c.AllowHTTP || c.AllowPrivateIP) {
		errs = append(errs, errors.New("ALLOW_HTTP_ENDPOINTS and SSRF_ALLOW_PRIVATE are not allowed in production"))
	}

	if v := os.Getenv("JWT_SIGNING_KEY"); v != "" {
		k, err := base64.StdEncoding.DecodeString(v)
		switch {
		case err != nil:
			errs = append(errs, fmt.Errorf("JWT_SIGNING_KEY: not valid base64: %w", err))
		case len(k) < 32:
			errs = append(errs, errors.New("JWT_SIGNING_KEY must decode to at least 32 bytes"))
		default:
			c.JWTSigningKey = k
		}
	}
	// MASTER_ENCRYPTION_KEY is version 1. Rotation adds MASTER_ENCRYPTION_KEY_V2 ... and sets
	// MASTER_ENCRYPTION_KEY_VERSION; old versions stay configured until data is re-wrapped.
	c.MasterKeyVer = intVar("MASTER_ENCRYPTION_KEY_VERSION", 1, 1, 1000, &errs)
	for ver := 1; ver <= 1000; ver++ {
		name := "MASTER_ENCRYPTION_KEY"
		if ver > 1 {
			name = fmt.Sprintf("MASTER_ENCRYPTION_KEY_V%d", ver)
		}
		v := os.Getenv(name)
		if v == "" {
			if ver > c.MasterKeyVer {
				break
			}
			continue
		}
		k, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(k) != 32 {
			errs = append(errs, fmt.Errorf("%s must be 32 bytes, base64-encoded", name))
			continue
		}
		c.MasterKeys[ver] = k
	}
	return c, errors.Join(errs...)
}

// RequireDB, RequireAuth and RequireCrypto let each binary declare its own needs.
func (c *Config) RequireDB() error {
	if c.DatabaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	return nil
}

func (c *Config) RequireAuth() error {
	if len(c.JWTSigningKey) == 0 {
		return errors.New("JWT_SIGNING_KEY is required (32+ bytes, base64)")
	}
	return nil
}

func (c *Config) RequireCrypto() error {
	if _, ok := c.MasterKeys[c.MasterKeyVer]; !ok {
		return fmt.Errorf("master encryption key version %d is not configured", c.MasterKeyVer)
	}
	return nil
}

func getenv(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func splitNonEmpty(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func intVar(k string, def, lo, hi int, errs *[]error) int {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < lo || n > hi {
		*errs = append(*errs, fmt.Errorf("%s must be an integer in [%d, %d], got %q", k, lo, hi, v))
		return def
	}
	return n
}

func boolVar(k string, def bool, errs *[]error) bool {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be a boolean, got %q", k, v))
		return def
	}
	return b
}

func durVar(k string, def time.Duration, errs *[]error) time.Duration {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s must be a positive Go duration like 5s or 4h, got %q", k, v))
		return def
	}
	return d
}
