// Package janitor runs Hookline's singleton maintenance jobs: expired-lease recovery,
// endpoint health and auto-disable, replay jobs, partition creation and retention.
// Only one janitor is active at a time: it holds a PostgreSQL session advisory lock, and
// standby instances wait until the lock frees up (e.g. the active one crashes).
package janitor

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/audit"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/replay"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/store"
	"github.com/SHASHWATPANDEYOFFCOG/hookline/internal/telemetry"
)

// lockKey is the advisory lock id ("hookline" in ASCII, fits in int64).
const lockKey int64 = 0x686f6f6b6c696e65

const (
	DefaultRetention        = 30 * 24 * time.Hour
	DefaultAutoDisableAfter = 72 * time.Hour
)

type Config struct {
	Interval         time.Duration
	AutoDisableAfter time.Duration
	Retention        time.Duration
	MaintenanceEvery time.Duration // partitions and retention
	ReplayChunks     int           // chunks per tick
}

type Janitor struct {
	cfg     Config
	pool    *pgxpool.Pool
	q       *store.Queries
	metrics *telemetry.Metrics
	logger  *slog.Logger
	now     func() time.Time

	lastMaintenance time.Time
}

func New(cfg Config, pool *pgxpool.Pool, metrics *telemetry.Metrics, logger *slog.Logger) *Janitor {
	if cfg.Interval <= 0 {
		cfg.Interval = 10 * time.Second
	}
	if cfg.MaintenanceEvery <= 0 {
		cfg.MaintenanceEvery = time.Hour
	}
	if cfg.ReplayChunks <= 0 {
		cfg.ReplayChunks = 10
	}
	// Safe defaults: a zero value must never mean "retain nothing" or "disable at once".
	if cfg.Retention <= 0 {
		cfg.Retention = DefaultRetention
	}
	if cfg.AutoDisableAfter <= 0 {
		cfg.AutoDisableAfter = DefaultAutoDisableAfter
	}
	return &Janitor{cfg: cfg, pool: pool, q: store.New(pool), metrics: metrics, logger: logger, now: time.Now}
}

// Run acquires leadership and runs ticks until ctx is cancelled.
func (j *Janitor) Run(ctx context.Context) error {
	for ctx.Err() == nil {
		conn, err := j.pool.Acquire(ctx)
		if err != nil {
			sleep(ctx, 2*time.Second)
			continue
		}
		var got bool
		if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", lockKey).Scan(&got); err != nil || !got {
			conn.Release()
			if err == nil {
				j.logger.Debug("another janitor is active; standing by")
			}
			sleep(ctx, j.cfg.Interval)
			continue
		}
		j.logger.Info("janitor lock acquired; active")
		j.lead(ctx, conn)
		// The lock is session-scoped: closing the connection releases it.
		_ = conn.Conn().Close(context.Background())
		conn.Release()
	}
	return nil
}

func (j *Janitor) lead(ctx context.Context, lockConn *pgxpool.Conn) {
	ticker := time.NewTicker(j.cfg.Interval)
	defer ticker.Stop()
	for {
		if err := lockConn.Ping(ctx); err != nil { // lost the session => lost the lock
			j.logger.Warn("lost janitor lock connection", "err", err)
			return
		}
		j.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Tick runs one round of every job. Exported for tests; each job logs its own errors so
// one failing job never stops the others.
func (j *Janitor) Tick(ctx context.Context) {
	j.recoverLeases(ctx)
	j.health(ctx)
	j.replays(ctx)
	if j.now().Sub(j.lastMaintenance) >= j.cfg.MaintenanceEvery {
		if err := j.Maintenance(ctx); err != nil {
			j.logger.Error("maintenance", "err", err)
		} else {
			j.lastMaintenance = j.now()
		}
	}
	if j.metrics != nil {
		if n, err := j.q.CountPendingTasks(ctx); err == nil {
			j.metrics.TasksPending.Set(float64(n))
		}
	}
}

func (j *Janitor) recoverLeases(ctx context.Context) {
	n, err := j.q.RecoverExpiredLeases(ctx)
	if err != nil {
		j.logger.Error("recover leases", "err", err)
		return
	}
	if n > 0 {
		j.logger.Warn("recovered expired leases", "count", n)
		if j.metrics != nil {
			j.metrics.LeasesExpired.Add(float64(n))
		}
		_ = j.q.NotifyDeliveryReady(ctx)
	}
}

// health marks endpoints failing (same rule as the breaker), clears recovered ones, and
// auto-disables endpoints with no success since failing_since + AutoDisableAfter.
func (j *Janitor) health(ctx context.Context) {
	err := store.InTx(ctx, j.pool, func(q *store.Queries, _ pgx.Tx) error {
		failing, err := q.MarkFailingEndpoints(ctx)
		if err != nil {
			return err
		}
		for _, f := range failing {
			if err := audit.System(ctx, q, f.TenantID, audit.Entry{Action: "endpoint.failing", TargetType: "endpoint", TargetID: f.ID}); err != nil {
				return err
			}
		}
		if _, err := q.ClearRecoveredEndpoints(ctx); err != nil {
			return err
		}
		reason := fmt.Sprintf("Automatically disabled: failing continuously for %s", j.cfg.AutoDisableAfter)
		disabled, err := q.AutoDisableEndpoints(ctx, store.AutoDisableEndpointsParams{Reason: &reason,
			ThresholdSeconds: int32(j.cfg.AutoDisableAfter.Seconds())})
		if err != nil {
			return err
		}
		for _, d := range disabled {
			j.logger.Warn("auto-disabled endpoint", "endpoint_id", d.ID, "tenant_id", d.TenantID)
			if err := audit.System(ctx, q, d.TenantID, audit.Entry{Action: "endpoint.auto_disabled", TargetType: "endpoint", TargetID: d.ID,
				Metadata: map[string]any{"failing_since": d.FailingSince, "threshold": j.cfg.AutoDisableAfter.String()}}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		j.logger.Error("endpoint health", "err", err)
	}
}

func (j *Janitor) replays(ctx context.Context) {
	for i := 0; i < j.cfg.ReplayChunks; i++ {
		worked, id, err := replay.ProcessChunk(ctx, j.pool, replay.ChunkSize)
		if err != nil {
			j.logger.Error("replay chunk", "err", err, "job_id", id)
			return
		}
		if !worked {
			return
		}
	}
}

// Maintenance creates partitions ahead of time and enforces retention.
func (j *Janitor) Maintenance(ctx context.Context) error {
	now := j.now().UTC()
	start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
	for _, parent := range []string{"messages", "delivery_attempts"} {
		n, err := j.q.EnsurePartitions(ctx, store.EnsurePartitionsParams{Parent: parent,
			StartMonth: pgtype.Date{Time: start, Valid: true}, Months: 4})
		if err != nil {
			return fmt.Errorf("ensure partitions %s: %w", parent, err)
		}
		if n > 0 {
			j.logger.Info("created partitions", "table", parent, "count", n)
		}
		dropped, err := j.q.DropPartitionsBefore(ctx, store.DropPartitionsBeforeParams{Parent: parent, Cutoff: now.Add(-j.cfg.Retention)})
		if err != nil {
			return fmt.Errorf("drop partitions %s: %w", parent, err)
		}
		if len(dropped) > 0 {
			j.logger.Info("dropped partitions past retention", "table", parent, "partitions", dropped)
		}
	}
	if n, err := j.q.DeleteOldIdempotencyKeys(ctx, now.Add(-24*time.Hour)); err != nil {
		return err
	} else if n > 0 {
		j.logger.Info("deleted expired idempotency keys", "count", n)
	}
	for {
		n, err := j.q.DeleteFinishedTasksBefore(ctx, now.Add(-j.cfg.Retention))
		if err != nil || n == 0 {
			return err
		}
	}
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}
