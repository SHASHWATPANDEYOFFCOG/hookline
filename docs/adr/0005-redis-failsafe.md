# ADR-0005: Redis holds only rebuildable state; fail-safe local fallback

**Status:** Accepted · 2026-12-12

## Context
Token buckets and breaker state must be shared by all workers, so they live in Redis (atomic Lua scripts). Redis is not durable here and may be unavailable.

## Decision
Redis is never the source of truth. On any Redis error the limiter falls back to an in-process bucket at `rate / N` (N = 4 for workers, 2 for API replicas) and the breaker falls back to an in-process breaker that behaves as closed with local tracking. Every fallback increments `hookline_redis_fallback_total{component}`.

After a Redis error each process presumes Redis down for 1 s (`internal/redisgate`): operations go straight to the local fallback instead of paying the dial timeout and retries on every call, and when the cooldown ends exactly one operation probes Redis; a success reopens it for everyone. Only real Redis errors are logged (about one per second per process during an outage); skipped operations still count in the metric.

## Alternatives considered
- Fail closed (stop delivering when Redis is down): protects receivers but turns a cache outage into a delivery outage.
- Fail open with no limit: risks retry storms on recovering receivers.

## Consequences
Deliveries continue during a Redis outage with conservative, per-process limits. Checked three ways (results in `docs/PROGRESS.md`): unit tests with a stopped miniredis (including that no command reaches Redis during the cooldown), the integration suite against a real Redis 8 in CI, and `scripts/chaos-compose.sh`, which stops Redis for 15 s while publishing and asserts from PostgreSQL that nothing is lost and deliveries keep pace.

The cooldown was added after the first chaos run: without it every operation spent its time in dial retries before falling back, and only 27 deliveries completed during the 15 s outage while the script kept publishing at up to 10 messages per second. A process may see Redis up to 1 s late after recovery, which only delays the return to shared limits.
