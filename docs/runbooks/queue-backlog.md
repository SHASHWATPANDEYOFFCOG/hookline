# Runbook: queue backlog growing

**Signal:** `hookline_tasks_pending` rising for > 10 min; delivery lag p95 above SLO.

1. Is it receivers or capacity? Grafana "Attempt outcomes": if failures dominate for a few endpoints, it is receivers → step 4. If attempts/s is flat at a ceiling, it is capacity → step 2.
2. Capacity: check worker CPU and `hookline_pgx_pool_acquired_conns` vs max. Scale workers (`docker compose up -d --scale worker=4`) **only if the DB host has headroom** (benchmarks show co-located workers increase contention).
3. Database: `SELECT calls, mean_exec_time FROM pg_stat_statements ORDER BY total_exec_time DESC LIMIT 5;` and `n_dead_tup` on `delivery_tasks`. If dead tuples are high, `VACUUM (ANALYZE) delivery_tasks;`.
4. Receivers: open Overview → Needs attention. Breakers should already be deferring; pause clearly broken endpoints so their tasks stop being claimed.
5. Expired leases spiking (`hookline_leases_expired_total`) means workers are crashing or hanging: check worker logs and restarts.
