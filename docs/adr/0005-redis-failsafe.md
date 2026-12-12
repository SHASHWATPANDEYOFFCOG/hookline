# ADR-0005: Redis holds only rebuildable state; fail-safe local fallback

**Status:** Accepted · 2026-12-12

## Context
Token buckets and breaker state must be shared by all workers, so they live in Redis (atomic Lua scripts). Redis is not durable here and may be unavailable.

## Decision
Redis is never the source of truth. On any Redis error the limiter falls back to an in-process bucket at `rate / N` (N = 4 for workers, 2 for API replicas) and the breaker falls back to an in-process breaker that behaves as closed with local tracking. Every fallback increments `hookline_redis_fallback_total{component}`.

## Alternatives considered
- Fail closed (stop delivering when Redis is down): protects receivers but turns a cache outage into a delivery outage.
- Fail open with no limit: risks retry storms on recovering receivers.

## Consequences
Deliveries continue during a Redis outage with conservative, per-process limits. Unit-tested with miniredis (stopped server). Real-Redis verification is pending Docker (see PROGRESS blockers).
