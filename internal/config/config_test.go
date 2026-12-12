package config

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"
)

func key(n int) string { return base64.StdEncoding.EncodeToString(make([]byte, n)) }

func TestLoadDefaults(t *testing.T) {
	t.Setenv("HOOKLINE_ENV", "development")
	c, err := Load("api")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if c.RetryBase != 5*time.Second || c.RetryCap != 4*time.Hour || c.RetryMaxAttempts != 10 {
		t.Fatalf("retry defaults wrong: %+v", c)
	}
	if c.LeaseSeconds != 60 || c.WorkerConcurrency != 64 || c.WorkerEndpointCap != 10 {
		t.Fatalf("worker defaults wrong: %+v", c)
	}
}

func TestLoadReportsAllErrors(t *testing.T) {
	t.Setenv("LEASE_SECONDS", "abc")
	t.Setenv("RETRY_BASE", "-1s")
	t.Setenv("JWT_SIGNING_KEY", key(8))
	t.Setenv("MASTER_ENCRYPTION_KEY", key(16))
	_, err := Load("api")
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"LEASE_SECONDS", "RETRY_BASE", "JWT_SIGNING_KEY", "MASTER_ENCRYPTION_KEY"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %s", err, want)
		}
	}
}

func TestProductionRejectsDevFlags(t *testing.T) {
	t.Setenv("HOOKLINE_ENV", "production")
	t.Setenv("ALLOW_HTTP_ENDPOINTS", "true")
	if _, err := Load("api"); err == nil || !strings.Contains(err.Error(), "not allowed in production") {
		t.Fatalf("expected production guard, got %v", err)
	}
}

func TestMasterKeyVersions(t *testing.T) {
	t.Setenv("MASTER_ENCRYPTION_KEY", key(32))
	t.Setenv("MASTER_ENCRYPTION_KEY_V2", key(32))
	t.Setenv("MASTER_ENCRYPTION_KEY_VERSION", "2")
	c, err := Load("api")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.MasterKeys) != 2 || c.RequireCrypto() != nil {
		t.Fatalf("expected two usable key versions, got %d", len(c.MasterKeys))
	}
}
