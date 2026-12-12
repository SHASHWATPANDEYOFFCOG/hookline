# Architecture

Four Go binaries from one module, PostgreSQL as source of truth **and** work queue, Redis for rebuildable shared state, and a Next.js console. See the ADRs in [`adr/`](adr/) for why.

## High-level

```mermaid
flowchart LR
  P[Producer app] -->|POST /v1/apps/id/messages| API[api]
  UI[Next.js console] -->|same-origin /v1 proxy, JWT| API
  API -->|one tx: message + tasks + NOTIFY| PG[(PostgreSQL 18)]
  API -->|API key token bucket| R[(Redis 8)]
  W[worker x N] -->|claim due tasks, SKIP LOCKED, leases| PG
  W -->|token bucket, breaker| R
  W -->|signed POST, dial-time SSRF check| E[Customer endpoints]
  J[janitor, advisory-lock leader] -->|lease recovery, health, replay, partitions| PG
  API & W & J -->|OTLP traces| OC[OTel Collector] --> JG[Jaeger]
  PR[Prometheus] -->|scrape :9090/metrics| API & W & J
  PR --> GF[Grafana]
```

## Delivery flow

```mermaid
sequenceDiagram
  participant P as Producer
  participant A as api
  participant DB as PostgreSQL
  participant W as worker
  participant R as Redis
  participant E as Endpoint
  P->>A: POST /messages + Idempotency-Key
  A->>DB: BEGIN; claim key (ON CONFLICT DO NOTHING); insert message; INSERT…SELECT tasks; pg_notify; COMMIT
  A-->>P: 202 {id, tasks_created}  (same key+body later: 200 Idempotent-Replayed)
  DB-->>W: NOTIFY delivery_ready (plus 500 ms poll)
  W->>DB: claim ≤ free slots, FOR UPDATE SKIP LOCKED, lease 60 s, commit
  W->>R: token available? breaker allows?
  alt allowed
    W->>E: POST signed payload (5 s connect / 15 s total, no redirects)
    E-->>W: 2xx / 4xx / 5xx / timeout
    W->>DB: batched tx: guarded UPDATE (lease_owner = me) then INSERT attempt
  else rate limited, breaker open or paused
    W->>DB: guarded defer (no attempt counted); open breaker/paused also bulk-defers the endpoint
  end
```

## Components

| Component | Responsibility | Internals | Scales by |
|---|---|---|---|
| `api` (`cmd/api`, `internal/api`) | Auth, RBAC, CRUD, idempotent ingest, queries, replay requests, `/readyz` | `net/http` ServeMux patterns; middleware: request id, access log, recover, security headers, otelhttp; RFC 9457 errors | Stateless replicas |
| `worker` (`internal/delivery`) | Claim → limit → sign → send → record → retry | 1 claimer goroutine → bounded channel (cap = concurrency) → sender pool (64) → result writer batching ≤100 results / 20 ms; per-endpoint in-flight cap 10; LISTEN + 500 ms poll; graceful drain 20 s | More processes (SKIP LOCKED) |
| `janitor` (`internal/janitor`) | Expired leases, failing/auto-disable, replay chunks, partitions, retention | Session advisory lock; standby instances wait | One active |
| `chaos-receiver` (`internal/chaos`) | Controllable endpoint for tests, demos, benchmarks | Per-route failure rate/status/latency/Retry-After, signature check, duplicate counter, lag percentiles | One |
| Console (`apps/web`) | Operator UI | Next.js 16 App Router, Cache Components shells, browser-only authed shell (ADR-0009), TanStack Query | One container |

## Layering

`internal/api` (handlers) → services (`messages`, `endpoints`, `delivery`, `replay`, `janitor`, `auth`, `tenancy`) → `internal/store` (sqlc). Pure logic packages (`signing`, `ssrf`, `ratelimit`, `breaker`, `crypto`, `delivery/retry.go`) have no database dependency and are unit-tested in isolation. Interfaces are defined where consumed (`ratelimit.Limiter`, `breaker.Breaker`, `crypto.KeyWrapper`).

## Task state machine

```mermaid
stateDiagram-v2
  [*] --> pending: fan-out / replay / test
  pending --> in_flight: claim (lease)
  in_flight --> succeeded: 2xx
  in_flight --> pending: retryable failure (backoff), deferral, lease expiry, shutdown release
  in_flight --> dead: max attempts or 410 Gone
  in_flight --> cancelled: endpoint disabled/deleted
  dead --> [*]: replay copies it as a new pending task
```

## Breaker state machine

closed → open (≥10 attempts in 60 s, ≥50 % failed) → half_open after cool-off (30 s doubling to 10 min) with exactly one probe (`SET NX PX`) → closed on success / open (cool-off doubled) on failure. Transitions are written to the audit log (endpoint timeline) and metrics.

## Observability

Traces: `otelhttp` server span per request; ingest stores the W3C `traceparent` on each task; the worker starts a `deliver` span with that parent and an `otelhttp` client span for the POST. Metrics: see `internal/telemetry` (all spec names). Logs: JSON `slog` with `request_id`, `tenant_id`, `trace_id`; payloads and secrets are never logged.
