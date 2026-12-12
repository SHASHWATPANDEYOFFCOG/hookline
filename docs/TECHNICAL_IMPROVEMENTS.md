# Technical improvements evaluated

| Proposal | Decision | Reason |
|---|---|---|
| Partial index for the claim query | **Adopted** (spec) and measured | 4.0 ms vs 486.8 ms on 2 M rows (benchmarks) |
| Bulk deferral for open-breaker / paused endpoints | **Adopted** | Stops re-claiming tasks of a tripped endpoint before cool-off; tested. No latency gain claimed (noise > effect on laptop) |
| Tenant-aware composite FKs | **Adopted** | DB-level guarantee endpoints belong to their tenant's app |
| Enum type registration in pgx | **Adopted** (bug fix) | `task_status[]` could not be encoded |
| Safe janitor defaults | **Adopted** (bug fix) | Zero retention deleted live tasks |
| PostgreSQL Row-Level Security | Not adopted | Every query already filters by principal tenant and is integration-tested; RLS adds per-connection `SET` with pooled connections (and PgBouncer later) for little extra assurance here. Revisit if raw SQL access is ever granted to tenants |
| OpenAPI-generated TypeScript client | Not adopted yet | The console uses ~25 calls; hand-written types + server-side contract tests catch drift. Generation (openapi-typescript) is a small follow-up |
| SSE for live views | Deferred | 10 s polling meets the spec; SSE needs Caddy/Next proxy flush config and connection limits per tenant |
| Sentry | Not adopted | External service needs an account and data-processing review; server errors are logged with `request_id`, which the UI shows |
| Tenant quotas | Designed | Per-tenant publish token bucket keyed by tenant id (reuse `ratelimit`) |
| Object storage for attempt archives | Designed | Export monthly attempt partitions to Parquet before dropping |
| Motion / R3F / Drei | Not adopted | ADR-0010 |
