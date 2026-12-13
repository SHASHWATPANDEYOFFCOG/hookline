# Benchmarks

Every number here was measured on 2026-12-12 with the command shown; raw output is in [`raw/`](raw/). Nothing is extrapolated.

## Environment

| | |
|---|---|
| Machine | Laptop, AMD Ryzen 5 5500U (6 cores / 12 threads), 5.8 GB RAM, Windows 11 Home |
| Software | Go 1.27.5, PostgreSQL 18.7 (portable build, default config), k6 v2.4.0, Node 24.14 |
| Topology | **Everything on one machine**: PostgreSQL, api, workers, janitor, chaos receiver and k6 compete for the same 6 cores. No Redis (in-process limiter and breaker). |

This is a development laptop, not the 2 vCPU / 4 GB VM the spec targets. Treat absolute numbers as a lower-quality baseline, and comparisons within a run as the meaningful part.

## 1. Claim query: partial index vs alternatives (the optimisation story)

**Setup:** 2,000,000 `delivery_tasks` rows: 1,000,000 `succeeded` (history) and 1,000,000 `pending`, of which 10% are due now and 90% are scheduled retries. Query: the worker's claim CTE (`LIMIT 100 FOR UPDATE SKIP LOCKED` + lease update), run in a rolled-back transaction, twice per scenario (cold, warm). Raw plans: [`raw/claim-query-explain.txt`](raw/claim-query-explain.txt).

| Index on `delivery_tasks` | Index size | Claim time (cold / warm) | Buffers read by the scan |
|---|---:|---:|---:|
| **A. `(next_attempt_at) WHERE status = 'pending'` (shipped)** | **9.2 MB** | **18.3 ms / 4.0 ms** | **21** |
| B. `(next_attempt_at)`, no predicate | 14 MB | 739.7 ms / 486.8 ms | ~18,000 |
| C. none (sequential scan + sort) | — | 236.9 ms / 180.7 ms | ~17,400 + 4.5 MB temp sort |

**Interpretation.** With a full index, PostgreSQL walks the index in `next_attempt_at` order and must visit 1 M succeeded rows (they sort first) to find 100 pending ones: 18 k random heap reads, slower even than a sequential scan. The partial index contains only pending rows, so the first 100 entries are exactly the due tasks: **~120× faster than the full index warm (4.0 vs 486.8 ms) and ~850× fewer buffers**. This is why the spec keeps `delivery_tasks` unpartitioned and the due-work index partial.

Commands: `psql -d hookline_bench -f docs/benchmarks/raw/claim-seed.sql` then `psql -d hookline_bench -f docs/benchmarks/raw/claim-explain.sql`.

## 2. Signing

`go test -run=^$ -bench=BenchmarkSign -benchmem -count=5 ./internal/signing/` (≈1 KB payload):

```
BenchmarkSign-12  426234  2951 ns/op  720 B/op  14 allocs/op
BenchmarkSign-12  414487  2714 ns/op  720 B/op  14 allocs/op
BenchmarkSign-12  547644  3019 ns/op  720 B/op  14 allocs/op
BenchmarkSign-12  459831  2618 ns/op  720 B/op  14 allocs/op
BenchmarkSign-12  488312  2457 ns/op  720 B/op  14 allocs/op
```

≈2.5–3.0 µs per signature: signing is not a bottleneck at any realistic delivery rate.

## 3. Ingest throughput and latency

`scripts/bench.sh ingest 2` — k6 `ramping-arrival-rate` from 50 to 800 publishes/s over 100 s against one api replica (DB_MAX_CONNS=20), 3 endpoints per app (each publish = 3 tasks). Raw: [`raw/ingest-ramp.txt`](raw/ingest-ramp.txt).

| Requests | Avg rate | p50 | p95 | p99 | max | Errors |
|---:|---:|---:|---:|---:|---:|---:|
| 34,439 | 344 req/s | 15.1 ms | 72.4 ms | 167.0 ms | 732.7 ms | 0.00% |

59 iterations were dropped near the 800 req/s target, so the sustained ceiling on this machine is below 800 publishes/s (2,400 tasks/s). The two co-located workers could not keep up with that ingest rate: 53,522 tasks were still pending at the end, i.e. ingest outpaces delivery on a shared laptop.

## 4. End-to-end delivery lag by worker count

`scripts/bench.sh e2e <workers> 100 60s 3` — fixed 100 publishes/s (300 deliveries/s) for 60 s; lag = chaos-receiver receipt time − publish time (same clock). Raw: `raw/e2e-lag-100rps-{1,2,4}w.txt`.

| Workers | Delivered | Duplicates | Lag p50 | Lag p95 | Lag p99 |
|---:|---:|---:|---:|---:|---:|
| 1 | 17,997 / 17,997 | 0 | 8 ms | 14 ms | 821–872 ms |
| 2 | 18,003 / 18,003 | 0 | 9 ms | 16 ms | 605–652 ms |
| 4 | 18,003 / 18,003 | 0 | 14 ms | 284–461 ms | 1.6–2.3 s |

**Interpretation.** At this load one worker is enough. Adding workers *on the same 6-core box* made the tail worse: more claimers mean more CPU contention with PostgreSQL and more claim-query contention, the first bottleneck predicted in docs/scaling.md. Scaling workers horizontally only helps when they run on separate CPUs from the database.

## 5. Failure isolation

`scripts/bench.sh e2e|failure 1 50 60s 10` — 10 endpoints, 50 publishes/s (500 deliveries/s), 1 worker; in `failure` one endpoint returns 503 for every request. Runs were interleaved to control for machine drift. Raw: `raw/isolation-*`.

| Run | Healthy endpoints | p50 | p95 | p99 | Failing endpoint attempts |
|---|---|---:|---:|---:|---:|
| baseline #1 | 10 | 8 ms | 15 ms | 508–570 ms | — |
| failing #1 | 9 | 13 ms | 98–113 ms | 941–1,052 ms | 13 |
| failing #2 (bulk deferral) | 9 | 14 ms | 159–169 ms | 722–875 ms | 12 |
| baseline #2 | 10 | 9 ms | 35–42 ms | 472–550 ms | — |
| failing #3 | 9 | 8 ms | 228–279 ms | 1,133–1,345 ms | 13 |
| baseline #3 | 10 | 13 ms | 161–171 ms | 709–809 ms | — |
| failing #4 | 9 | 8 ms | 22–23 ms | 474–558 ms | 12 |

**What we can and cannot claim.**
- The breaker works: of ~3,000 deliveries owed to the failing endpoint, only 12–13 were attempted (10 to trip it, then single probes); the rest were deferred, and every healthy delivery arrived exactly once.
- **Median lag for healthy endpoints is unchanged (8–14 ms) with or without a failing endpoint.**
- p95/p99 vary by an order of magnitude *between identical baseline runs* (15–171 ms p95) on this shared laptop, so the measurement noise is larger than any effect of the failing endpoint. We **do not claim** p95 is unaffected; that needs a dedicated VM. The deterministic integration test `TestFailureIsolation` shows that a slow endpoint (2 s responses) does not delay a healthy one (30 deliveries in 2.0 s while the slow endpoint completed 0).
- Bulk deferral (commit `e06b832`) is kept because it provably stops a tripped endpoint's tasks from being claimed again before the cool-off (tested); it showed no measurable latency effect here and none is claimed.

## What limited throughput, and what changed

1. **Claim query** — the partial index is the decisive optimisation (section 1).
2. **Co-location** — PostgreSQL, k6 and workers share 6 cores; extra workers increase contention (section 4). Next step is measuring on a VM with the database separate.
3. **Delivery capacity vs ingest** — ingest outpaces delivery above ~300 publishes/s × 3 endpoints here; the k6 run shows the backlog growing, which is exactly what `hookline_tasks_pending` and the runbook alert on.

## 6. Chaos: PostgreSQL restart under load

`scripts/chaos-pg-restart.sh` — publishes at 50 msg/s for 40 s and restarts PostgreSQL (`pg_ctl restart -m fast`, ~13 s outage) after 12 s. Raw: [`raw/chaos-pg-restart.txt`](raw/chaos-pg-restart.txt).

| Accepted (202) | 503 during outage | of which with Retry-After | Other statuses (incl. 500) | Accepted found in DB | Delivered | Duplicates |
|---:|---:|---:|---:|---:|---:|---:|
| 1,414 | 366 | 366 | 0 | 1,414 | 1,414 | 1 |

The worker logged 6 claim back-offs and 9 result-write retries and recovered without restart. Matches the spec: "API returns 503 with Retry-After; workers back off and reconnect via pgx pool; no data loss after commit".

## 7. Backup and restore

`pg_dump -Fc` of the chaos database (0.7 s, 355,853 bytes) restored with `pg_restore` into a new database (1.6 s): every table's row count matches and all 40 partitions are recreated. Raw: [`raw/backup-restore.txt`](raw/backup-restore.txt). (The scheduled Compose `backup` service uses the same command but has not run yet: no Docker.)

## 8. End-to-end tracing

`scripts/trace-check.sh` against Jaeger 2.23 (native binary): a producer-supplied W3C `traceparent` yields one trace containing `hookline-api` server span `POST /v1/apps/{app_id}/messages` → `hookline-worker` `deliver` → client `POST` to the receiver. Found and fixed on the way: server spans were named with raw paths (one name per app id).

## 9. Observability stack

`scripts/observability-check.sh` with Prometheus 3.17 and Grafana 13.4 (native binaries) against the real api/worker/janitor under traffic that includes a failing endpoint: all three targets `up`; 11 of 12 dashboard panel queries return series (the Redis-fallback panel is empty because no Redis is configured, so nothing falls back); Grafana loads the provisioned dashboard (8 panels, folder "Hookline") and its datasource query returns live data. Raw: [`raw/observability-check.txt`](raw/observability-check.txt).

## Frontend

See [frontend.md](frontend.md): Lighthouse before/after (endpoint detail mobile 56 → 79–88, desktop 100), bundle composition, and axe/responsive results.
