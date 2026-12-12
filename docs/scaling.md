# Scaling

| Stage | Load (assumption) | Changes | Status |
|---|---|---|---|
| 100 users | Tens of messages/s | One VM: 2 api, 2 workers, janitor, PostgreSQL, Redis (docker-compose.prod.yml) | **Implemented** (deploy not yet executed) |
| 100,000 users | Thousands of messages/s, millions of attempts/day | Dedicated DB host; PgBouncer (transaction mode) — note LISTEN needs a session connection, so workers keep one direct connection; more workers on separate hosts; monthly partition drops (implemented); read replica for dashboard queries; Kubernetes HPA on `hookline_tasks_pending` | Designed |
| 1,000,000 users | Tens of thousands/s | Shard by tenant (tenant → shard map); per-shard queues or Kafka partitioned by endpoint id with delay topics; egress proxy fleet with static IPs; per-region delivery; attempt history to object storage / ClickHouse | Designed only |

## First bottleneck we expect (and what we measured)

1. **Claim contention and WAL volume on `delivery_tasks`.** Every task is updated at least twice (claim, result), plus deferrals. The partial index keeps the claim itself cheap (4 ms over 2 M rows, see benchmarks), but each update writes WAL and creates dead tuples. On the benchmark laptop, **adding workers beyond what the CPU can run beside PostgreSQL made p95 lag worse** (1 worker: 14 ms, 4 workers: 284–461 ms), which is this contention plus CPU sharing.
2. **Ingest outpacing delivery.** The ingest ramp sustained ~344 publishes/s average with p95 72 ms while the co-located workers fell behind (≈54 k tasks pending at the end).

## How to detect it

- `hookline_tasks_pending` rising while `hookline_attempts_total` rate is flat → delivery capacity, not receivers.
- `pg_stat_statements`: mean time and calls of the claim CTE and `CompleteTask`; `pg_stat_user_tables.n_dead_tup` and autovacuum frequency on `delivery_tasks`; WAL generation rate (`pg_stat_wal`).
- `hookline_pgx_pool_acquire_wait_seconds_total` growing → pool too small.

## Order of changes

1. Run workers on their own CPUs; tune `WORKER_CLAIM_BATCH` and pool size; aggressive autovacuum on `delivery_tasks` (`autovacuum_vacuum_scale_factor=0.01`).
2. Move the database to a dedicated host; add a read replica for console queries.
3. Per-tenant fairness in the claim (round-robin across tenants) — today a single tenant's backlog can occupy claim batches (limited by per-endpoint caps and rate limits). Designed only.
4. Partition dispatch: tenant sharding or Kafka keyed by endpoint id, keeping PostgreSQL as the source of truth via an outbox.

## Strict per-endpoint ordering (designed only)

Claim at most one in-flight task per endpoint, ordered by message `created_at`, and block later tasks while one is retrying. Cost: one slow message delays everything behind it for that endpoint, and throughput per endpoint drops to 1 / latency. Offered as an opt-in endpoint mode in a future version.
