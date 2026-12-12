package janitor

import (
	"io"
	"log/slog"
	"testing"
)

// A zero Config must not mean "retain nothing": that once deleted live tasks in a test.
func TestZeroConfigGetsSafeDefaults(t *testing.T) {
	j := New(Config{}, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if j.cfg.Retention != DefaultRetention || j.cfg.AutoDisableAfter != DefaultAutoDisableAfter {
		t.Fatalf("unsafe defaults: %+v", j.cfg)
	}
	if j.cfg.Interval <= 0 || j.cfg.ReplayChunks <= 0 || j.cfg.MaintenanceEvery <= 0 {
		t.Fatalf("missing defaults: %+v", j.cfg)
	}
}
