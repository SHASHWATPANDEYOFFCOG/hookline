# Runbook: Redis unavailable

**Signal:** `hookline_redis_fallback_total` increasing; `/readyz` shows `"redis":"degraded"`; each api/worker process logs `redis unavailable, using local fallback` about once per second (one probe per second; operations in between skip Redis without logging).

Impact (by design, ADR-0005): deliveries continue. Rate limits fall back to per-process buckets at 1/4 (workers) or 1/2 (api) of the configured rate; breakers track failures per process; the console shows breaker state "unknown". No data is lost.

1. `docker compose ps redis` / logs; restart: `docker compose restart redis`.
2. After recovery, each process returns to Redis within about 1 s (its next probe); buckets and breakers rebuild automatically (keys expire within 60 s). No action needed.
3. If the outage is long and receivers complain about bursts, temporarily lower affected endpoints' `rate_limit_per_sec`.
