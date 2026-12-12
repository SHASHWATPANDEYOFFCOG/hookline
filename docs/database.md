# Database

PostgreSQL 18, migrations in [`db/migrations`](../db/migrations) (goose, forward-only), queries in [`db/queries`](../db/queries) (sqlc → `internal/store`). Schema additions to the spec are listed in [ADR-0006](adr/0006-schema-additions.md).

## Tables (15)

| Area | Tables |
|---|---|
| Tenancy & auth | `tenants`, `users` (citext email), `memberships` (role enum), `refresh_tokens` (SHA-256 hash, family, tenant), `api_keys` (prefix + SHA-256 hash, scopes) |
| Configuration | `applications`, `event_types`, `endpoints` (tenant-aware composite FK to applications), `endpoint_secrets` (AES-GCM ciphertext, nonce, wrapped DEK, key version, expiry) |
| Pipeline | `idempotency_keys` (tenant, key → message, request hash), `messages` (**range-partitioned by month**), `delivery_tasks` (unpartitioned queue), `delivery_attempts` (**range-partitioned by month**) |
| Operations | `replay_jobs` (resume cursor), `audit_log` |

## Indexes

| Index | Serves |
|---|---|
| `delivery_tasks (next_attempt_at) WHERE status='pending'` | Claim query: a time-ordered priority queue of due work only |
| `delivery_tasks (lease_expires_at) WHERE status='in_flight'` | Janitor lease recovery |
| `delivery_tasks (endpoint_id, status, next_attempt_at)` | Endpoint stats, bulk deferral, replay selection |
| `delivery_tasks (message_id)` | Fan-out timeline |
| `messages (tenant_id, application_id, created_at DESC, id DESC)` and `(tenant_id, created_at DESC, id DESC)` | Keyset message search per app / per tenant |
| `delivery_attempts (task_id, attempt_no)`, `(endpoint_id, started_at DESC)`, `(tenant_id, started_at DESC)` | Attempt history, endpoint health, overview |

Every tenant-scoped query filters by `tenant_id` from the authenticated principal.

## Partitions and retention

`hookline_ensure_partitions(parent, start_month, months)` creates `<table>_yYYYYmMM` partitions idempotently; migrations bootstrap the previous, current and next two months, and the janitor keeps four months ahead. `hookline_drop_partitions_before(parent, cutoff)` drops whole months past retention (default 30 days). The janitor also deletes idempotency keys older than 24 h and finished tasks older than retention. Tested in `TestPartitionMaintenanceAndAutoDisable`.

## Claim query plan (2 M rows, 1 M pending)

From [`benchmarks/raw/claim-query-explain.txt`](benchmarks/raw/claim-query-explain.txt), warm run:

```
LockRows -> Limit -> Index Scan using delivery_tasks_due_idx on delivery_tasks
            (actual time=0.034..0.194 rows=100) Buffers: shared hit=21
Execution Time: 4.035 ms
```

The same query on a full `(next_attempt_at)` index: `Buffers: shared read=18102`, **486.8 ms**. Analysis in [benchmarks](benchmarks/README.md#1-claim-query-partial-index-vs-alternatives-the-optimisation-story).

## Integrity

CHECK constraints bound names, URL length and rate limits; enums constrain statuses; the composite FK pins endpoints to their tenant's application; replay windows require `since < until`. Result writes are guarded (`lease_owner`, `status`) so a stale worker cannot overwrite a newer claim.
