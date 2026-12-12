# 01 · Hookline — reliable webhook delivery platform (build prompt)

Dec 12, 2026 · Shashwat Pandey

## How to use this prompt

This doc is a build prompt for an AI coding agent; everything from **Role, mission and rules** to the end is the prompt. Plan for 8 weeks at 25-30 hours a week.

1. Download this doc as Markdown and save it as `docs/PROMPT.md` in an empty Git repo named `hookline`.
2. Send your agent: *Read docs/PROMPT.md in full. Create docs/PROGRESS.md from the 8-week plan. Start Phase 0. Stop at every phase gate and show me the evidence.*
3. At each gate, rerun the tests yourself, read every diff, and write the ADR for that phase in your own words.
4. Learn these first (about 1 week): the Tour of Go, PostgreSQL transactions and row locking (`SELECT ... FOR UPDATE SKIP LOCKED`), HTTP status codes and timeouts, and HMAC signatures.

## Role, mission and rules

You are a staff software engineer pairing with a final-year B.Tech CS student ("the developer") to build **Hookline**, a multi-tenant webhook delivery platform, from an empty repo to a deployed, load-tested, documented system. The developer knows C++, Python, JavaScript/TypeScript, MERN, Next.js, FastAPI, PostgreSQL, MongoDB and Redis. Go is new to them, so explain Go idioms the first time you use them.

The finished repo must prove that the developer can design, build, debug, test, measure and operate production-style software, and can defend every decision in an SDE-1 interview.

### Non-negotiable rules

1. Follow this document. If a requirement is wrong or contradicts another, stop and propose the change as an ADR in `docs/adr/` before deviating.
2. Work phase by phase from the 8-week plan. At each gate run lint, unit tests, integration tests and the build; paste the real output into `docs/PROGRESS.md`; then stop for review.
3. Never claim a test passed, a build succeeded or a benchmark result unless you ran it in this session and show the output.
4. Never invent metrics, users, customers or traffic. Benchmarks live in `docs/benchmarks/` with hardware, versions, the exact command and raw output.
5. In the README, label every feature **Implemented and tested**, **Implemented** or **Designed only**.
6. Add no technology outside the stack section without an ADR that justifies it.
7. No fake data in the UI. Every number comes from the API, with an empty state when there is none. A seed script may create demo data, clearly labelled, for local use only.
8. Ask before destructive actions: dropping data, rewriting applied migrations, force-pushing.
9. Small commits using Conventional Commits; every behaviour change ships with tests.
10. Prefer boring, readable code. One Go module with several binaries; no microservices for their own sake.

### Engineering standards

- Layering: HTTP handlers, then services, then stores. Dependencies point inward; define interfaces where they are consumed.
- Every outbound call has a timeout and takes a `context.Context`. Every binary shuts down gracefully on SIGTERM: stop accepting work, drain in-flight work, exit.
- Structured JSON logs via `log/slog` carrying `request_id`, `tenant_id` and `trace_id`.
- Configuration from environment variables, validated at startup; fail fast on bad config.
- Errors as RFC 9457 `application/problem+json`. Forward-only SQL migrations.

### UI and design standards

- Design language: a calm **operations console**. Dense, readable, status-driven; it should feel like a tool an on-call engineer trusts, not a marketing template.
- One tokens file defines colour, type scale, 4 px spacing grid, radii, shadows, motion durations and z-index. No arbitrary values in components.
- Typography: one UI sans-serif (for example Inter or Geist) and one monospace (Geist Mono or JetBrains Mono) for IDs, payloads and timestamps. Use tabular numerals for metrics. Headings stay modest.
- Status colours carry fixed meaning: success, retrying, failing, disabled. Never use colour alone; pair it with an icon or label.
- Lucide icons only, one size and stroke weight. No emoji in the product UI.
- Every data view has loading (skeleton), empty, error and success states.
- Motion only signals state change (150-250 ms, ease-out) and is disabled under `prefers-reduced-motion`. No 3D, parallax, glassmorphism or decorative gradients.
- Accessibility: semantic HTML, full keyboard navigation, visible focus rings, labelled inputs, WCAG AA contrast; run axe checks in Playwright.
- Responsive by design: desktop-first for operators, with tables collapsing into stacked rows on mobile and no horizontal page overflow.

## Product brief

Hookline lets any SaaS product send webhooks reliably with one API call: it stores the event, fans it out to every subscribed endpoint, signs each request, retries failures with backoff, protects struggling receivers, and lets operators inspect and replay every delivery.

### Problem

Every B2B product that emits events (payments, CI, e-commerce, CRM) ends up rebuilding the same fragile subsystem. Receivers time out, return 500s, go down for hours, or get hammered by retry storms. Without signatures, receivers cannot trust payloads. Without delivery logs, support teams cannot answer "did you send it?". Exactly-once delivery over HTTP is impossible, so the system must deliver at least once and give receivers what they need to deduplicate.

### Users

| User | Needs |
| --- | --- |
| Producer developer (a SaaS team integrating Hookline) | One API to publish events; idempotent publishing; SDKs to verify signatures |
| Producer operator / support engineer | Find any message, see every attempt and response, replay failures, pause bad endpoints |
| Consumer (the producer's customer) | Signed, retried deliveries; stable `webhook-id` for deduplication; secret rotation without downtime |

### Real-world scenario

An invoicing SaaS publishes `invoice.paid`. Hookline delivers it to 3 customer endpoints. One endpoint returns 503 for 40 minutes during a deploy. Hookline retries with exponential backoff and jitter, opens a circuit breaker so it stops hammering that endpoint, keeps delivering to the other two, then recovers automatically when the endpoint is healthy. Support later filters the failed window and replays it with one click.

### Scope

| In v1 | Out of v1 (documented as future) |
| --- | --- |
| Multi-tenant API with RBAC and API keys | Customer-facing embeddable portal (stretch, week 8) |
| Applications, endpoints, event types, filters | Payload transformations with user scripts |
| Idempotent message ingest, transactional fan-out | Strict per-endpoint FIFO ordering (designed only) |
| At-least-once delivery with leases, retries, dead-letter | Static egress IPs and multi-region delivery |
| Standard Webhooks signing with secret rotation | Inbound webhook gateway |
| Per-endpoint rate limits and circuit breakers, auto-disable | Billing and usage-based pricing |
| SSRF protection, encrypted secrets, audit log |  |
| Replay jobs, delivery logs, health stats, OpenTelemetry |  |

### Hiring signal

Hookline maps directly to Stripe (webhooks and idempotency are core to its API), Amazon and Uber (async, multi-tier systems), Atlassian and Salesforce (platform events for integrations), and any SaaS startup. It proves you understand delivery guarantees, failure isolation and secure multi-tenancy.

### Success criteria (measure these, never assume them)

- Zero lost messages when a worker is killed with `kill -9` mid-delivery (integration test).
- No message is claimed by two workers at once under 8 concurrent workers (integration test).
- Ingest p95 latency and end-to-end delivery lag p95 at a stated request rate, recorded in `docs/benchmarks/`.
- A failing endpoint never delays deliveries to healthy endpoints (test with the chaos receiver).

## Tech stack (mandatory)

Go, PostgreSQL and Redis carry the whole backend; PostgreSQL is both the source of truth and the work queue. Use the latest stable version of each tool on the day you start and record versions in the README.

| Layer | Choice | Why | Rejected alternative |
| --- | --- | --- | --- |
| Backend language | Go 1.26+ | Goroutines make thousands of concurrent outbound HTTP calls cheap; `net/http`, `context`, `crypto` and `log/slog` cover most needs; static binaries | Node.js: you already have Node projects; Go adds range and fits infra roles |
| HTTP routing | Standard `net/http` `ServeMux` with method and path patterns, plus small middleware | No framework needed since Go 1.22 routing patterns | Gin, Echo: extra dependency for little gain |
| SQL access | `pgx/v5` + `sqlc` (SQL-first, generated type-safe Go) | You write and tune real SQL; no hidden queries | GORM: hides SQL, makes indexing and locking hard to reason about |
| Migrations | `goose`, SQL files | Plain, reviewable, forward-only | Auto-migrations from models |
| Database and queue | PostgreSQL 18+ | Transactional enqueue with the event (no dual-write), `FOR UPDATE SKIP LOCKED` claiming, per-task `next_attempt_at` scheduling, partitioning, `uuidv7()` | Kafka or RabbitMQ: delayed per-message retries and per-endpoint state are awkward, and an extra system creates a dual-write problem. Documented as the scale-out path |
| Rate limits and breaker state | Redis 8 with Lua scripts | Atomic token buckets and shared breaker state across workers. Redis is never the source of truth | In-process only: limits break when you run more than one worker |
| Auth | argon2id (`golang.org/x/crypto/argon2`), `golang-jwt/jwt/v5`, rotating refresh tokens | Current password-hashing guidance; short-lived access tokens | bcrypt: acceptable, but argon2id is the modern default |
| Secret encryption | AES-256-GCM envelope encryption with a master key from env (KMS-ready interface) | Endpoint signing secrets must be recoverable for signing, so hash-only is impossible | Plaintext secrets in the database |
| API contract | Hand-written `openapi.yaml` (spec-first), contract tests with `kin-openapi`, docs rendered with Scalar | The spec is the product for API users | Generating the spec from code annotations after the fact |
| Frontend | Next.js 16, React 19, TypeScript, Tailwind CSS v4, shadcn/ui, TanStack Query, TanStack Table, Recharts, react-hook-form + zod, Lucide | Fast to build a dense, accessible console; owned components | Material UI: heavy and recognisably templated |
| Observability | OpenTelemetry Go SDK with `otelhttp`, OTel Collector, Prometheus, Grafana, Jaeger | Trace one message from ingest through worker to the receiver | Logs only |
| Testing | `go test -race`, testcontainers-go (real PostgreSQL and Redis), Vitest, Playwright + axe, k6 | Real dependencies catch locking bugs that mocks hide | Mocked database tests for queue logic |
| Delivery | Multi-stage Docker builds to distroless images, Docker Compose, Caddy (automatic TLS), GitHub Actions, GHCR | One VM is honest and cheap for a portfolio | Kubernetes for the MVP |

### Deliberately not used

Kafka, RabbitMQ, MongoDB, GraphQL, Kubernetes in the MVP, and splitting into microservices. One Go module builds four binaries: `api`, `worker`, `janitor` and `chaos-receiver`. Write ADR-001 explaining why PostgreSQL is the queue and when you would move to Kafka.

## Architecture

Four Go binaries share one codebase: `api` accepts events and writes the message plus its delivery tasks in one transaction; `worker` replicas claim due tasks with `SKIP LOCKED`, deliver them and schedule retries; `janitor` handles health, auto-disable, replays and retention; `chaos-receiver` is a controllable fake endpoint for tests and demos. Produce these diagrams in `docs/architecture.md`.

### High-level

```mermaid
flowchart LR
  P[Producer app] -->|POST /v1/apps/id/messages| API[api]
  UI[Next.js console] -->|REST + JWT| API
  API -->|one tx: message + tasks| PG[(PostgreSQL)]
  API -->|API key rate limit| R[(Redis)]
  W[worker x N] -->|claim due tasks, SKIP LOCKED| PG
  W -->|token bucket, breaker| R
  W -->|signed POST| E[Customer endpoints]
  J[janitor] -->|health, replay, retention| PG
  API --> OC[OTel Collector]
  W --> OC
  J --> OC
  OC --> PR[Prometheus]
  OC --> JG[Jaeger]
  PR --> GF[Grafana]
```

### Delivery flow

```mermaid
sequenceDiagram
  participant P as Producer
  participant A as api
  participant DB as PostgreSQL
  participant W as worker
  participant R as Redis
  participant E as Endpoint
  P->>A: POST /messages + Idempotency-Key
  A->>DB: BEGIN, claim idempotency key, insert message, insert one task per matching endpoint, COMMIT
  A->>DB: NOTIFY delivery_ready
  A-->>P: 202 with message id and task count
  W->>DB: claim due tasks FOR UPDATE SKIP LOCKED, set lease
  W->>R: breaker closed? token available?
  alt allowed
    W->>E: POST signed payload, 15 s timeout
    E-->>W: 2xx, 4xx, 5xx or timeout
    W->>DB: insert attempt, then succeed, schedule retry, or dead-letter
  else rate limited or breaker open
    W->>DB: release lease, push next_attempt_at forward, no attempt counted
  end
```

### Components

| Component | Responsibility | Scales by | State |
| --- | --- | --- | --- |
| `api` | Auth, tenancy, CRUD, idempotent ingest, transactional fan-out, queries, replay requests | Stateless replicas behind Caddy | None |
| `worker` | Claim, rate-limit, sign, send, record, retry. Internals: one claimer goroutine feeds a bounded channel, a sender pool (default 64 per process) delivers, a result writer batches updates | Add processes; `SKIP LOCKED` keeps claims disjoint | Leases in PostgreSQL |
| `janitor` | Recover expired leases, evaluate endpoint health, auto-disable, run replay jobs, drop old partitions. Runs singleton jobs under a PostgreSQL advisory lock | One active instance; others wait on the lock | None |
| `chaos-receiver` | Endpoint that fails on command: status code, latency, failure rate, `Retry-After`; verifies signatures and counts duplicates | One instance | In-memory counters |
| PostgreSQL | Source of truth and work queue | Vertical, then read replica and partitioning | All durable state |
| Redis | Token buckets, breaker state, endpoint config cache | Single node; loss is tolerable | Rebuildable |
| Next.js console | Operator UI | Static and server components on one container | None |

### Key decisions to record as ADRs

1. PostgreSQL as the queue instead of Kafka (ADR-001).
2. At-least-once delivery with stable `webhook-id` instead of exactly-once claims (ADR-002).
3. Leases with a visibility timeout instead of holding row locks during HTTP calls (ADR-003). Never keep a transaction open across a network call.

## Database schema

Thirteen PostgreSQL tables: tenancy and auth, configuration (applications, event types, endpoints, secrets), the delivery pipeline (idempotency keys, messages, tasks, attempts), and operations (replay jobs, audit log). `messages` and `delivery_attempts` are range-partitioned by month because they grow without bound; `delivery_tasks` stays unpartitioned so its partial index for due work stays small. Write these as `goose` migrations in `db/migrations/` and document them in `docs/database.md`.

### ER diagram

```mermaid
erDiagram
  TENANTS ||--o{ MEMBERSHIPS : has
  USERS ||--o{ MEMBERSHIPS : has
  USERS ||--o{ REFRESH_TOKENS : owns
  TENANTS ||--o{ API_KEYS : issues
  TENANTS ||--o{ APPLICATIONS : owns
  TENANTS ||--o{ EVENT_TYPES : defines
  APPLICATIONS ||--o{ ENDPOINTS : has
  ENDPOINTS ||--o{ ENDPOINT_SECRETS : rotates
  APPLICATIONS ||--o{ MESSAGES : receives
  TENANTS ||--o{ IDEMPOTENCY_KEYS : dedupes
  MESSAGES ||--o{ DELIVERY_TASKS : fans_out
  ENDPOINTS ||--o{ DELIVERY_TASKS : targets
  DELIVERY_TASKS ||--o{ DELIVERY_ATTEMPTS : records
  ENDPOINTS ||--o{ REPLAY_JOBS : replays
  TENANTS ||--o{ AUDIT_LOG : logs
```

### Core DDL

```sql
CREATE EXTENSION IF NOT EXISTS citext;
CREATE TYPE member_role     AS ENUM ('owner','admin','developer','viewer');
CREATE TYPE endpoint_status AS ENUM ('active','paused','disabled');
CREATE TYPE task_status     AS ENUM ('pending','in_flight','succeeded','dead','cancelled');
CREATE TYPE attempt_outcome AS ENUM ('success','http_4xx','http_5xx','timeout',
  'connection_error','dns_error','tls_error','ssrf_blocked');

CREATE TABLE tenants (id uuid PRIMARY KEY DEFAULT uuidv7(), name text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE users (id uuid PRIMARY KEY DEFAULT uuidv7(), email citext UNIQUE NOT NULL,
  password_hash text NOT NULL, created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE memberships (tenant_id uuid REFERENCES tenants ON DELETE CASCADE,
  user_id uuid REFERENCES users ON DELETE CASCADE, role member_role NOT NULL,
  PRIMARY KEY (tenant_id, user_id));
CREATE TABLE refresh_tokens (id uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id uuid NOT NULL REFERENCES users ON DELETE CASCADE,
  token_hash bytea UNIQUE NOT NULL, family_id uuid NOT NULL,
  expires_at timestamptz NOT NULL, revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE api_keys (id uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id uuid NOT NULL REFERENCES tenants ON DELETE CASCADE, name text NOT NULL,
  prefix text UNIQUE NOT NULL, key_hash bytea NOT NULL, scopes text[] NOT NULL,
  last_used_at timestamptz, revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now());

CREATE TABLE applications (id uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id uuid NOT NULL REFERENCES tenants ON DELETE CASCADE, name text NOT NULL,
  external_uid text, created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, external_uid));
CREATE TABLE event_types (id uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id uuid NOT NULL REFERENCES tenants ON DELETE CASCADE, name text NOT NULL,
  description text, archived_at timestamptz, UNIQUE (tenant_id, name));
CREATE TABLE endpoints (id uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id uuid NOT NULL, application_id uuid NOT NULL REFERENCES applications ON DELETE CASCADE,
  url text NOT NULL, description text,
  event_type_filter text[],                     -- NULL means all event types
  rate_limit_per_sec int NOT NULL DEFAULT 20 CHECK (rate_limit_per_sec BETWEEN 1 AND 1000),
  status endpoint_status NOT NULL DEFAULT 'active', disabled_reason text,
  failing_since timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE endpoint_secrets (id uuid PRIMARY KEY DEFAULT uuidv7(),
  endpoint_id uuid NOT NULL REFERENCES endpoints ON DELETE CASCADE,
  ciphertext bytea NOT NULL, nonce bytea NOT NULL, key_version int NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz);                      -- set on rotation: old secret valid 24 h

CREATE TABLE idempotency_keys (tenant_id uuid NOT NULL, key text NOT NULL,
  message_id uuid NOT NULL, request_hash bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (tenant_id, key));

CREATE TABLE messages (id uuid NOT NULL DEFAULT uuidv7(), tenant_id uuid NOT NULL,
  application_id uuid NOT NULL, event_type text NOT NULL, payload jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);

CREATE TABLE delivery_tasks (id uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id uuid NOT NULL, message_id uuid NOT NULL, message_created_at timestamptz NOT NULL,
  endpoint_id uuid NOT NULL REFERENCES endpoints ON DELETE CASCADE,
  status task_status NOT NULL DEFAULT 'pending', attempt_count int NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  lease_owner text, lease_expires_at timestamptz,
  last_outcome attempt_outcome, last_status_code int, replay_of uuid,
  created_at timestamptz NOT NULL DEFAULT now(), updated_at timestamptz NOT NULL DEFAULT now());

CREATE TABLE delivery_attempts (id uuid NOT NULL DEFAULT uuidv7(), task_id uuid NOT NULL,
  tenant_id uuid NOT NULL, endpoint_id uuid NOT NULL, attempt_no int NOT NULL,
  started_at timestamptz NOT NULL, duration_ms int, outcome attempt_outcome NOT NULL,
  status_code int, response_snippet text,      -- first 2 KB only
  error_detail text, PRIMARY KEY (id, started_at)
) PARTITION BY RANGE (started_at);
```

`replay_jobs` (id, tenant\_id, endpoint\_id, requested\_by, since, until, statuses, state, tasks\_created, timestamps) and `audit_log` (id, tenant\_id, actor\_type, actor\_id, action, target\_type, target\_id, metadata jsonb, created\_at) complete the schema.

### Indexes and why

| Index | Serves |
| --- | --- |
| `delivery_tasks (next_attempt_at) WHERE status = 'pending'` | The claim query; partial, so it only contains due-or-future work |
| `delivery_tasks (lease_expires_at) WHERE status = 'in_flight'` | Janitor's expired-lease recovery |
| `delivery_tasks (endpoint_id, status, next_attempt_at)` | Endpoint detail page, breaker deferrals, replay selection |
| `delivery_tasks (message_id)` | Message fan-out timeline |
| `messages (tenant_id, application_id, created_at DESC)` per partition | Message list with keyset pagination |
| `delivery_attempts (task_id, attempt_no)` and `(endpoint_id, started_at DESC)` | Attempt history and endpoint health |

Rules: every tenant-scoped query filters by `tenant_id` first; verify each hot query with `EXPLAIN (ANALYZE, BUFFERS)` and save the plans in `docs/database.md`. The janitor creates next month's partitions ahead of time, drops partitions past retention (default 30 days), and deletes idempotency keys older than 24 hours.

## API contract

All endpoints live under `/v1`, accept and return JSON, authenticate with either a dashboard JWT (`Authorization: Bearer <jwt>`) or a tenant API key (`Authorization: Bearer hl_live_<prefix>_<secret>`), and return RFC 9457 problem details on error. Write the full contract in `docs/api/openapi.yaml` first, then implement against it.

### Endpoints

| Method | Path | Purpose | Minimum role or scope |
| --- | --- | --- | --- |
| POST | `/v1/auth/signup`, `/v1/auth/login` | Create account and tenant; log in | Public, rate-limited |
| POST | `/v1/auth/refresh`, `/v1/auth/logout` | Rotate refresh token; revoke family | Refresh cookie |
| GET | `/v1/me` | Current user, tenants, roles | Any |
| GET, POST, DELETE | `/v1/api-keys`, `/v1/api-keys/{id}` | Manage API keys (secret shown once) | admin |
| GET, POST, PATCH, DELETE | `/v1/members`, `/v1/members/{user_id}` | Invite, change role, remove | owner |
| GET, POST | `/v1/event-types` | List and define event types | developer |
| GET, POST | `/v1/apps` | List and create applications | developer |
| GET, PATCH, DELETE | `/v1/apps/{app_id}` | Read, update, delete an application | developer |
| GET, POST | `/v1/apps/{app_id}/endpoints` | List and create endpoints (URL validated, SSRF-checked) | developer |
| GET, PATCH, DELETE | `/v1/apps/{app_id}/endpoints/{ep_id}` | Read, update, delete an endpoint | developer |
| POST | `/v1/apps/{app_id}/endpoints/{ep_id}/rotate-secret` | New secret; old one valid 24 h | admin |
| GET | `/v1/apps/{app_id}/endpoints/{ep_id}/secret` | Reveal current secret (audited) | admin |
| POST | `/v1/apps/{app_id}/endpoints/{ep_id}/pause`, `/resume` | Stop or resume deliveries | developer |
| POST | `/v1/apps/{app_id}/endpoints/{ep_id}/test` | Send a test event | developer |
| GET | `/v1/apps/{app_id}/endpoints/{ep_id}/stats?window=24h` | Success rate, latency percentiles, breaker state | viewer |
| POST | `/v1/apps/{app_id}/messages` | Publish an event (`Idempotency-Key` header) | scope `messages:write` |
| GET | `/v1/apps/{app_id}/messages?event_type=&after=&before=&cursor=` | Search messages | viewer |
| GET | `/v1/messages/{msg_id}` | Message with its tasks across endpoints | viewer |
| GET | `/v1/messages/{msg_id}/attempts` | Every attempt for a message | viewer |
| GET | `/v1/endpoints/{ep_id}/attempts?outcome=&cursor=` | Endpoint attempt log | viewer |
| POST | `/v1/apps/{app_id}/endpoints/{ep_id}/replay` | Replay by time range and status | developer |
| GET | `/v1/replay-jobs/{id}` | Replay progress | viewer |
| GET | `/v1/audit-log?cursor=` | Tenant audit log | admin |
| GET | `/healthz`, `/readyz` | Liveness; readiness checks PostgreSQL and Redis | Public |
| GET | `/metrics` | Prometheus metrics, internal network only | Internal |

### Publish a message

```http
POST /v1/apps/app_01J.../messages
Authorization: Bearer hl_live_3f9a_...
Idempotency-Key: order-7781-paid
Content-Type: application/json

{"event_type": "invoice.paid", "payload": {"invoice_id": "inv_123", "amount": 4999, "currency": "INR"}}
```

```http
HTTP/1.1 202 Accepted
Content-Type: application/json

{"id": "msg_01J...", "event_type": "invoice.paid", "tasks_created": 3, "created_at": "2026-12-12T06:01:22Z"}
```

Rules: the same `Idempotency-Key` with the same body returns the original response with `200` and header `Idempotent-Replayed: true`; the same key with a different body returns `422`. Payloads over 256 KB return `413`. Unknown event types return `422`.

### What each delivery looks like (Standard Webhooks)

```http
POST https://customer.example.com/webhooks
Content-Type: application/json
webhook-id: msg_01J...
webhook-timestamp: 1765519282
webhook-signature: v1,K5oZfzN95Z9UVu1EsfQmfVNQhnkZ2pj9o9NDN/H/pI4= v1,<old-secret-signature-during-rotation>
user-agent: Hookline/1.0
```

### Cross-cutting conventions

- **Pagination:** keyset cursors over `uuidv7` IDs; responses return `next_cursor` and never use `OFFSET`.
- **Rate limits:** per API key, token bucket in Redis; responses carry `RateLimit-Limit`, `RateLimit-Remaining`, `RateLimit-Reset`, and `429` includes `Retry-After`.
- **Errors:** `{"type", "title", "status", "detail", "instance", "request_id"}` with stable `type` URIs such as `https://hookline.dev/errors/idempotency-conflict`.
- **Versioning:** breaking changes go to `/v2`; additive fields are allowed in `/v1`. Record the policy in an ADR.
- **Validation:** reject unknown JSON fields on write endpoints; validate URLs, enums and lengths at the handler boundary.

## Core algorithms and signature features

Four features carry the engineering story: a crash-safe PostgreSQL work queue with leases, a retry scheduler with jittered backoff, per-endpoint protection (token bucket plus circuit breaker), and secure delivery (Standard Webhooks signing, secret rotation, SSRF defence). Each needs unit tests for its pure logic and integration tests against real PostgreSQL and Redis.

### 1. Idempotent ingest with transactional fan-out

In one transaction: insert into `idempotency_keys` with `ON CONFLICT DO NOTHING RETURNING message_id`. If nothing returns, load the existing row: same `request_hash` (SHA-256 of the canonical body) means replay the original response; a different hash means `422`. Otherwise insert the message, then create every task with one `INSERT ... SELECT` over endpoints of the application whose status is not `disabled` and whose `event_type_filter` is NULL or contains the event type. Commit, then `NOTIFY delivery_ready`. Because the message and its tasks commit together, there is no dual-write gap where an event exists without deliveries.

### 2. Crash-safe claiming with leases

```sql
WITH due AS (
  SELECT id FROM delivery_tasks
  WHERE status = 'pending' AND next_attempt_at <= now()
  ORDER BY next_attempt_at
  LIMIT $1
  FOR UPDATE SKIP LOCKED
)
UPDATE delivery_tasks t
SET status = 'in_flight', lease_owner = $2,
    lease_expires_at = now() + interval '60 seconds', updated_at = now()
FROM due WHERE t.id = due.id
RETURNING t.*;
```

- The transaction commits immediately; no lock is held during the HTTP call.
- Every result write is guarded: `WHERE id = $1 AND lease_owner = $me AND status = 'in_flight'`. If zero rows change, the lease was lost and the worker discards its result. This is a lightweight fencing check.
- The janitor returns rows with expired leases to `pending`. The receiver may have already got that request, which is exactly why delivery is at-least-once and receivers dedupe on `webhook-id`.
- Workers wake on `LISTEN delivery_ready` and also poll every 500 ms, so a missed notification only adds latency.
- Per-endpoint in-flight cap (default 10) inside each worker stops one endpoint from occupying the whole sender pool.

### 3. Retry schedule

```go
// Full jitter: spreads retries so failing endpoints are not hit in synchronized waves.
func nextDelay(attempt int, base, cap time.Duration, rnd *rand.Rand) time.Duration {
    ceiling := min(cap, base<<min(attempt, 20))   // bounded exponential
    return time.Duration(rnd.Int64N(int64(ceiling)) + 1)
}
```

Defaults: base 5 s, cap 4 h, 10 attempts. Outcome rules: 2xx succeeds; `410 Gone` disables the endpoint; `429` and `503` honour `Retry-After` up to the cap; every other non-2xx, timeout, DNS, TLS or connection error retries. After the last attempt the task becomes `dead` and is replayable. Timeouts: 5 s connect, 15 s total; read at most 2 KB of response body.

### 4. Token bucket in Redis (atomic Lua)

```lua
-- KEYS[1] bucket key; ARGV: rate per sec, burst, now_ms
local b = redis.call('HMGET', KEYS[1], 'tokens', 'ts')
local rate, burst, now = tonumber(ARGV[1]), tonumber(ARGV[2]), tonumber(ARGV[3])
local tokens = tonumber(b[1]) or burst
local ts = tonumber(b[2]) or now
tokens = math.min(burst, tokens + (now - ts) * rate / 1000)
if tokens < 1 then
  redis.call('HSET', KEYS[1], 'tokens', tokens, 'ts', now)
  redis.call('PEXPIRE', KEYS[1], 60000)
  return math.ceil((1 - tokens) * 1000 / rate)  -- ms until a token is available
end
redis.call('HSET', KEYS[1], 'tokens', tokens - 1, 'ts', now)
redis.call('PEXPIRE', KEYS[1], 60000)
return 0
```

A non-zero result releases the lease and moves `next_attempt_at` forward by that delay without counting an attempt. If Redis is unreachable, workers fall back to a conservative in-process limiter and emit a metric; document this fail-safe choice in an ADR.

### 5. Circuit breaker per endpoint

States `closed`, `open`, `half_open`, stored in Redis so all workers agree. Open when at least 10 attempts in the last 60 s and at least 50% failed. Stay open for a cool-off that doubles from 30 s to 10 min; then allow exactly one probe (`SET probe NX PX`). Probe success closes the breaker and resets cool-off; failure re-opens it. While open, tasks are deferred, not failed. The janitor sets `failing_since` when the breaker first opens and auto-disables an endpoint failing continuously for 3 days (configurable down to minutes for demos), writing an audit entry and a dashboard banner.

### 6. Standard Webhooks signing and secret rotation

Signed content is `{webhook-id}.{webhook-timestamp}.{raw body}`; the signature is `v1,` plus base64 HMAC-SHA256 using the secret bytes (base64-decoded after the `whsec_` prefix). During the 24 h rotation window, sign with both secrets and send both signatures space-separated. Verify your implementation against the test vectors in the [Standard Webhooks repo](https://github.com/standard-webhooks/standard-webhooks), and ship `sdk/verify-ts` and `sdk/verify-go` that check the signature with constant-time comparison and reject timestamps more than 5 minutes off.

### 7. SSRF defence

Check at endpoint creation and again at connect time, because DNS can change (rebinding). Use a custom `net.Dialer` with a `Control` function that rejects any resolved IP inside loopback, private, link-local (including `169.254.169.254`), CGNAT `100.64.0.0/10`, `0.0.0.0/8`, IPv6 `::1`, `fc00::/7` and `fe80::/10`, using `netip.Prefix.Contains`. Allow only `https` (plus `http` behind a dev flag) on ports 443 and 80, and never follow redirects. Blocked attempts are recorded with outcome `ssrf_blocked`.

### 8. Replay jobs

A replay request creates a `replay_jobs` row. The janitor processes it in chunks of 1,000: `INSERT ... SELECT` new pending tasks (with `replay_of` set) for matching tasks in the time range and statuses, updating `tasks_created` after each chunk so the UI shows progress and a crash resumes from the last chunk.

### DSA concepts you must be able to explain

Hash-based idempotency and HMAC; a B-tree partial index acting as a time-ordered priority queue; token bucket; finite-state machines (task and breaker); exponential backoff with jitter; CIDR prefix matching; keyset pagination; producer-consumer with bounded channels.

## Reliability, security and observability

Every failure below must have a defined behaviour and, where marked, an automated test. Security controls are part of the MVP, not polish.

### Failure handling

| Failure | Behaviour | Test |
| --- | --- | --- |
| Worker killed mid-delivery | Lease expires after 60 s; janitor returns task to `pending`; redelivered with the same `webhook-id` | Integration: `kill -9` a worker container, assert every task ends `succeeded` exactly once in final state |
| Two workers race for one task | `SKIP LOCKED` gives disjoint claims; guarded result writes reject stale leases | Integration: 8 workers, 10,000 tasks, assert no task has two concurrent `in_flight` leases (log claim events) |
| Receiver down for hours | Backoff spreads retries; breaker opens; other endpoints unaffected; auto-disable after threshold | Chaos receiver at 100% failure for one endpoint while others stay healthy; assert their delivery lag is unchanged |
| Receiver slow (20 s responses) | 15 s timeout; per-endpoint in-flight cap stops it consuming the pool | Chaos receiver latency mode |
| PostgreSQL restarts | API returns `503` with `Retry-After`; workers back off and reconnect via pgx pool; no data loss after commit | Restart the container during a k6 run |
| Redis unavailable | Rate limiter falls back to conservative local limits; breaker state treated as closed with local tracking; alert metric | Stop Redis during delivery |
| Duplicate publish | Idempotency key returns the original message | Unit and integration |
| Poison payload or huge response | Payload capped at 256 KB on ingest; response read capped at 2 KB | Unit |
| Deploy | SIGTERM: API stops accepting and drains; worker stops claiming, finishes in-flight sends up to 20 s, releases remaining leases | Integration with signal |

### Security

| Threat | Control |
| --- | --- |
| SSRF to internal services or cloud metadata | Dial-time IP checks, scheme and port allow-list, no redirects (see core algorithms) |
| Forged webhooks | Standard Webhooks HMAC signatures, timestamp tolerance, receiver SDKs |
| Leaked endpoint secrets | AES-256-GCM envelope encryption; reveal requires admin and is audited; rotation with overlap |
| Leaked API keys | Stored as SHA-256 hashes; shown once; prefixed (`hl_live_`) so secret scanners can detect them; revocable |
| Cross-tenant access | Every query filters by `tenant_id` from the authenticated principal, never from the request body; integration tests try to read another tenant's resources and expect `404` |
| Broken auth | argon2id; 15-minute access JWT; rotating refresh tokens in `HttpOnly`, `Secure`, `SameSite=Strict` cookies; reuse of a revoked refresh token revokes its whole family; login rate limiting |
| Injection | sqlc parameterized queries only; JSON schema validation; no string-built SQL |
| CSRF and XSS in the console | SameSite cookies plus CSRF token on mutating requests; React escaping; strict Content-Security-Policy; payload viewer renders JSON as text |
| Supply chain | Dependabot, `govulncheck`, `npm audit`, Trivy image scan, gitleaks in CI; distroless images run as non-root |

Write `docs/security.md` as a short threat model (STRIDE table) and list known gaps honestly.

### Observability

- **Traces:** one trace per message: `POST /messages` span, then for each attempt a `deliver` span with a child HTTP client span (`otelhttp`). Trace context is propagated through the task row (store `traceparent` on the task) so the worker continues the trace.
- **Metrics (Prometheus):** `hookline_messages_ingested_total`, `hookline_tasks_pending`, `hookline_delivery_lag_seconds` (histogram: message created to first attempt start), `hookline_attempts_total{outcome}`, `hookline_attempt_duration_seconds`, `hookline_breaker_state{endpoint}` (bounded: top-N failing endpoints only), `hookline_ratelimit_deferrals_total`, `hookline_leases_expired_total`, plus Go runtime and pgx pool metrics.
- **Logs:** JSON via `slog` with `trace_id`; never log payload bodies or secrets.
- **Dashboards:** commit a Grafana dashboard JSON with ingest rate, queue depth, delivery lag p50/p95/p99, outcome mix, breaker openings and lease expiries.
- **SLOs to define and measure (not claim):** delivery lag p95 under a stated value for healthy endpoints at a stated load; API availability measured by a synthetic check. Write `docs/runbooks/` for queue backlog growth, Redis outage and PostgreSQL disk pressure.

## Frontend and UI specification

The console answers three operator questions within one click: is delivery healthy right now, what happened to this message, and why is this endpoint failing. Build it in `apps/web` with the App Router; server components fetch initial data, TanStack Query handles client refreshes every 10 s on live views.

### Routes

| Route | Purpose | Key content |
| --- | --- | --- |
| `/login`, `/signup` | Auth | Email and password, clear errors, no marketing hero |
| `/` (Overview) | Health at a glance | KPI strip: messages (24 h), success rate, delivery lag p95, pending tasks, open breakers. Below: outcome-over-time chart, a "Needs attention" list of failing or disabled endpoints with reasons |
| `/apps` | Applications | Table with endpoint count, 24 h success rate, last activity |
| `/apps/[appId]` | One application | Endpoints table: URL, status badge, breaker state, success rate sparkline, rate limit; "Add endpoint" sheet with live URL validation |
| `/apps/[appId]/endpoints/[epId]` | Endpoint detail | Header with status, pause/resume, test event; tabs: Overview (success rate and latency charts, breaker timeline), Attempts (virtualized table with filters), Secret (reveal, copy, rotate with 24 h overlap explained), Replay (form: time range, statuses, preview count, confirm) |
| `/messages` | Search | Filters: app, event type, time range, ID; keyset-paginated table |
| `/messages/[msgId]` | Message detail | Payload (read-only JSON viewer with copy), fan-out timeline: one lane per endpoint showing each attempt as a marker coloured by outcome, click opens attempt detail (status, duration, response snippet, signature headers) |
| `/event-types` | Catalogue | Names, descriptions, archived state |
| `/settings/api-keys`, `/settings/members`, `/settings/audit-log` | Admin | Create key dialog shows the secret once with copy; role selector; audit table |
| `/docs` | API reference | OpenAPI rendered with Scalar |

### Design tokens (starting point, refine in Phase 4)

```ts
export const tokens = {
  font: { sans: 'Geist, Inter, system-ui, sans-serif', mono: 'Geist Mono, JetBrains Mono, monospace' },
  size: { xs: 12, sm: 13, base: 14, md: 16, lg: 20, xl: 24 },          // px; console density
  space: [0, 4, 8, 12, 16, 24, 32, 48],
  radius: { sm: 4, md: 6, lg: 10 },
  motion: { fast: 120, base: 180, slow: 240, easing: 'cubic-bezier(0.2, 0, 0, 1)' },
  status: { success: 'green-600', retrying: 'amber-600', failing: 'red-600', disabled: 'zinc-500', paused: 'sky-600' },
} as const;
```

Neutral zinc surfaces in light and dark themes, a single restrained accent for primary actions, status colours reserved for status only. Define them as CSS variables via Tailwind v4 `@theme` so both themes switch from one place.

### Components to build once and reuse

`StatusBadge` (icon + label + colour), `KpiCard` (value, unit, delta vs previous period, loading skeleton), `TimeRangePicker`, `DataTable` (TanStack Table: sorting, column visibility, keyset pagination, empty and error rows, row virtualization), `JsonViewer` (monospace, collapsible, copy), `AttemptTimeline`, `Sparkline`, `ConfirmDialog` (destructive actions require typing the endpoint name), `CopyField`, `EmptyState` (icon, one sentence, primary action), `ErrorState` (message, request ID, retry).

### Interaction and quality rules

- Keyboard: `/` focuses search, `g a` goes to apps, `g m` to messages, `?` opens a shortcut sheet; every row action reachable by keyboard.
- Motion: new attempt markers fade in on the timeline; KPI values animate only when they change; nothing animates on first paint except skeleton shimmer, and all of it respects `prefers-reduced-motion`.
- Every page has loading, empty, error and success states, checked in Playwright screenshots at 1440 px, 768 px and 390 px widths.
- Accessibility: run axe in Playwright on every route; charts have a visually hidden summary and a "view as table" toggle.
- Performance: measure Lighthouse on Overview and Endpoint detail and record the actual scores in `docs/benchmarks/frontend.md`; target 90 or above for performance and accessibility.

## Repository structure

One monorepo: a Go module for all backend binaries, a Next.js app, two small verification SDKs, and everything needed to run, test, deploy and explain the system.

```text
hookline/
├── README.md                  # pitch, demo GIF, architecture image, quick start, feature status table, benchmarks, limitations
├── Makefile                   # up, down, migrate, sqlc, test, test-integration, lint, loadtest, seed
├── .env.example
├── go.mod
├── cmd/
│   ├── api/main.go
│   ├── worker/main.go
│   ├── janitor/main.go
│   └── chaos-receiver/main.go
├── internal/
│   ├── config/                # env parsing and validation
│   ├── httpx/                 # router, middleware (request ID, auth, rate limit, recover, problem+json)
│   ├── auth/                  # argon2id, JWT, refresh rotation, API keys
│   ├── tenancy/               # tenants, members, RBAC policy
│   ├── apps/  endpoints/  eventtypes/
│   ├── messages/              # ingest, idempotency, fan-out
│   ├── delivery/              # claimer, sender pool, result writer, retry policy
│   ├── ratelimit/             # Redis token bucket + local fallback
│   ├── breaker/               # circuit breaker state machine
│   ├── signing/               # Standard Webhooks sign and verify
│   ├── ssrf/                  # dialer control, IP classification
│   ├── crypto/                # envelope encryption
│   ├── replay/  janitor/  audit/
│   ├── store/                 # sqlc-generated code + transaction helpers
│   └── telemetry/             # OTel setup, metrics registry
├── db/
│   ├── migrations/            # goose SQL files
│   ├── queries/               # sqlc .sql files
│   └── sqlc.yaml
├── apps/web/                  # Next.js 16 console
│   ├── app/  components/  lib/api/  lib/tokens.ts  styles/
│   └── e2e/                   # Playwright + axe
├── sdk/
│   ├── verify-ts/             # npm package: verifyWebhook()
│   └── verify-go/
├── deploy/
│   ├── compose/               # docker-compose.yml, docker-compose.prod.yml, Caddyfile
│   ├── docker/                # Dockerfiles (multi-stage, distroless)
│   ├── observability/         # otel-collector.yaml, prometheus.yml, grafana/dashboards/*.json
│   └── k8s/                   # optional, week 8: kustomize base + HPA
├── loadtest/k6/               # ingest.js, e2e-lag.js, failure-mix.js
├── docs/
│   ├── PROMPT.md  PROGRESS.md
│   ├── architecture.md  database.md  security.md  scaling.md
│   ├── api/openapi.yaml
│   ├── adr/                   # 0001-postgres-as-queue.md, 0002-at-least-once.md, ...
│   ├── benchmarks/            # results with hardware, versions, commands, raw output
│   └── runbooks/
└── .github/
    ├── workflows/ci.yml  release.yml  loadtest.yml (manual)
    └── dependabot.yml
```

ADR template: Context, Decision, Alternatives considered, Consequences, Status. Aim for 8-10 ADRs by week 8, each under one page.

## Testing, benchmarks and CI/CD

Tests prove the delivery guarantees; benchmarks produce the only numbers allowed on the resume; CI runs both kinds of tests on every push. Target at least 80% line coverage on `internal/delivery`, `ratelimit`, `breaker`, `signing`, `ssrf` and `messages`, and report the real figure.

### Test plan

| Layer | Tool | Must cover |
| --- | --- | --- |
| Unit | `go test -race` | Backoff bounds and jitter distribution; outcome classification; token bucket refill maths; breaker transitions (table-driven); Standard Webhooks spec test vectors; SSRF classification for every blocked range and IPv4-mapped IPv6; idempotency hash canonicalization; RBAC policy matrix |
| Integration | testcontainers-go (PostgreSQL 18, Redis 8) | Transactional fan-out; idempotency replay and conflict; concurrent claim with 8 workers and 10,000 tasks (no double lease); lease expiry recovery; guarded result writes; breaker deferral; replay chunking and resume; partition creation; cross-tenant isolation (expect `404`) |
| Contract | `kin-openapi` | Every handler's responses validate against `openapi.yaml` |
| Chaos | Compose + chaos receiver + `kill -9` script | Worker crash mid-flight; receiver 100% failing; Redis stopped; PostgreSQL restarted. Each asserts final state from the database |
| Frontend | Vitest + Testing Library | Status badge mapping, money and duration formatting, forms validation |
| End-to-end | Playwright + axe | Sign up, create app and endpoint, publish via API, see attempt, rotate secret, pause, replay; accessibility on every route; screenshots at 3 widths |
| Load | k6 | See benchmarks below |

### Benchmarks (record hardware, versions, commands and raw output)

| Benchmark | Method | Report |
| --- | --- | --- |
| Ingest throughput and latency | k6 `ingest.js` ramps publish rate against one API replica with 3 endpoints per app | Requests/s sustained with p95 under a stated bound; p50/p95/p99 latency; error rate |
| End-to-end delivery lag | `e2e-lag.js` publishes with a timestamp; chaos receiver records receipt time | p50/p95/p99 lag at fixed rates, 1 vs 2 vs 4 worker replicas |
| Failure isolation | 1 of 10 endpoints at 100% failure | Healthy endpoints' lag with and without the failing one |
| Claim query | `EXPLAIN (ANALYZE, BUFFERS)` with 1 million pending tasks, partial vs full index | Plan, timing, buffers for both |
| Signing | Go benchmark `BenchmarkSign` | ns/op and allocations |

Write results in `docs/benchmarks/README.md` with a short interpretation, including what limited throughput (CPU, connection pool, PostgreSQL WAL) and what you changed as a result. A before-and-after optimization story is worth more than a big number.

### CI pipeline (`.github/workflows/ci.yml`)

```yaml
on: [push, pull_request]
jobs:
  go:        # golangci-lint, go vet, govulncheck, go test -race ./... (unit)
  integration: # services: postgres:18, redis:8; go test -tags=integration ./...
  contract:  # validate openapi.yaml (redocly lint) and run contract tests
  web:       # pnpm install, eslint, tsc --noEmit, vitest, next build
  e2e:       # docker compose up (built images), playwright test, upload report + screenshots
  security:  # gitleaks, trivy fs and image scan (fail on HIGH/CRITICAL)
  images:    # on main: build multi-arch images, push to GHCR with sha and semver tags
```

`release.yml` deploys tagged images to the VM over SSH (`docker compose pull && docker compose up -d`) after migrations run as a one-off container. `loadtest.yml` is manual (`workflow_dispatch`) and uploads k6 summaries as artifacts. Branch protection requires `go`, `integration`, `web` and `e2e` to pass.

## Deployment and scaling path

Ship to one Linux VM (2 vCPU, 4 GB RAM is enough for the demo) running Docker Compose behind Caddy with automatic HTTPS; everything beyond that is a documented design. The scaling table separates what is implemented from what is only designed.

### Deployment

```mermaid
flowchart LR
  U[Users and producers] -->|HTTPS| CD[Caddy: TLS, routing]
  CD -->|hookline.example.com| WEB[web]
  CD -->|api.hookline.example.com| API[api x2]
  API --> PG[(PostgreSQL 18, volume)]
  API --> R[(Redis 8)]
  WK[worker x2] --> PG
  WK --> R
  WK -->|egress| NET[Internet endpoints]
  JN[janitor] --> PG
  API --> OC[otel-collector]
  WK --> OC
  OC --> PR[Prometheus]
  OC --> JG[Jaeger]
  PR --> GF[Grafana, behind basic auth]
  CR[chaos-receiver, demo only] -.-> CD
```

Steps the agent must script and document in `docs/deploy.md`: provision the VM (Terraform optional), harden SSH (keys only, firewall allowing 22, 80, 443), install Docker, copy `docker-compose.prod.yml` and `.env` (from a secrets store, never git), run migrations as a one-off container, `docker compose up -d`, verify `/readyz`, and set a nightly `pg_dump` to a separate volume with 7-day rotation (test a restore once and document it). Grafana and Jaeger sit behind Caddy basic auth.

### Key environment variables

| Variable | Purpose |
| --- | --- |
| `DATABASE_URL`, `REDIS_URL` | Connections (pool size set per binary) |
| `JWT_SIGNING_KEY`, `MASTER_ENCRYPTION_KEY` (32 bytes, base64) | Auth and secret encryption; rotation documented |
| `WORKER_CONCURRENCY`, `WORKER_CLAIM_BATCH`, `LEASE_SECONDS` | Worker tuning |
| `RETRY_BASE`, `RETRY_CAP`, `RETRY_MAX_ATTEMPTS` | Retry policy defaults |
| `ALLOW_HTTP_ENDPOINTS` | Dev-only flag for non-TLS receivers |
| `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_SERVICE_NAME` | Telemetry |

### From 100 to 1 million users

| Stage | Load assumption (state it as an assumption) | Changes | Status |
| --- | --- | --- | --- |
| 100 users | Tens of messages per second | One VM, 2 API, 2 workers, single PostgreSQL and Redis | Implemented |
| 100,000 users | Thousands of messages per second, millions of attempts per day | Separate DB host; PgBouncer in transaction mode; more worker replicas (SKIP LOCKED scales horizontally until the claim index becomes hot); monthly partitions with automated drops; read replica for dashboard queries; Kubernetes with HPA on `hookline_tasks_pending` | Designed (k8s manifests optional, week 8) |
| 1 million users | Tens of thousands of messages per second | Shard by tenant (tenant-to-shard map); per-shard queues, or move dispatch to Kafka partitioned by endpoint ID with delay topics for retries; dedicated egress proxy fleet with static IPs; per-region delivery; attempt history to object storage or ClickHouse | Designed only |

Write `docs/scaling.md` explaining the first bottleneck you expect (claim-query contention and WAL volume on `delivery_tasks` updates), how you would detect it (metrics and `pg_stat_statements`), and the order you would apply the changes.

## 8-week build plan

A deployed MVP with a working UI exists by the end of week 4; weeks 5-8 add protection, observability, performance evidence and polish. Do not start a phase until the previous gate's evidence is in `docs/PROGRESS.md`.

| Week | Objective | Backend | Frontend | Learn | Tests | Gate (evidence required) |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | Phase 0-1: foundations | Repo, Makefile, Compose (PostgreSQL, Redis), goose + sqlc, config, slog, problem+json, auth (signup, login, refresh rotation), tenants, RBAC middleware, API keys | Next.js scaffold, tokens file, auth pages | Go modules, `net/http`, pgx, sqlc, argon2id, JWT | Unit: RBAC matrix, password hashing; integration: auth flows | `make up && make test` green in CI; curl script creates tenant and API key |
| 2 | Phase 2: configuration and ingest | Apps, event types, endpoints (URL validation, SSRF check at create), secrets with envelope encryption, idempotent ingest, transactional fan-out, NOTIFY | App and endpoint list pages (read-only) | Transactions, `ON CONFLICT`, partitions | Integration: idempotency replay and conflict, fan-out filters, cross-tenant 404 | Publish via curl creates the right tasks; OpenAPI spec covers all endpoints so far |
| 3 | Phase 3: delivery engine | Worker: claimer, bounded channel, sender pool, Standard Webhooks signing, timeouts, attempts, retry with full jitter, dead-letter; janitor lease recovery; chaos receiver | Message detail with attempts (basic) | `SKIP LOCKED`, leases, HMAC, Go concurrency patterns | Spec test vectors; 8-worker no-double-lease test; `kill -9` recovery test | Both concurrency tests pass in CI; ADR-001 to ADR-003 written |
| 4 | Phase 4: MVP UI and first deploy | Endpoint stats endpoint, pause/resume, test event, rotate secret | Overview KPIs, endpoint detail tabs, messages search, fan-out timeline, settings pages; loading, empty, error states | Caddy, Compose prod, GitHub Actions deploy | Playwright happy path; axe on all routes | Public HTTPS URL works end to end; demo video draft recorded |
| 5 | Phase 5: protection | Redis token bucket (Lua), local fallback, circuit breaker, auto-disable, per-endpoint in-flight cap, dial-time SSRF control, API key rate limits with RateLimit headers | Breaker state and banners, rate-limit settings | Lua in Redis, breaker patterns, SSRF and DNS rebinding | Unit: bucket and breaker; integration: failure isolation with chaos receiver; SSRF ranges | Failing endpoint does not change healthy endpoints' lag (measured); `docs/security.md` drafted |
| 6 | Phase 6: observability and replay | OTel traces across api to worker to HTTP, Prometheus metrics, Grafana dashboard JSON, replay jobs with chunking | Replay dialog with preview count and progress | OpenTelemetry, PromQL basics | Integration: replay resume after crash; metrics exposed | One message traceable in Jaeger end to end; dashboard committed |
| 7 | Phase 7: performance | Partition automation, index tuning with saved EXPLAIN plans, pgx pool tuning, verify SDKs (TS, Go) | Virtualized tables, Lighthouse fixes, responsive passes at 3 widths | k6, `pg_stat_statements`, profiling with pprof | k6 suites; Go benchmarks; contract tests | `docs/benchmarks/` has real results with one before-and-after optimization |
| 8 | Phase 8: polish and proof | Runbooks, scaling doc, optional kind manifests with HPA, nightly backups with tested restore | Final visual review, empty-state copy, keyboard shortcuts sheet | Writing ADRs and READMEs | Full CI green; chaos scripts rerun | README complete (feature status, benchmarks, limitations), 2-minute demo video, tagged v1.0.0 release |

Stretch, only after week 8 gate: consumer portal with signed magic links, strict per-endpoint FIFO mode, payload transformations.

## Definition of done, resume, interviews and demo

Hookline is finished when a stranger can open the README, understand the problem in 30 seconds, run it locally with one command, see it deployed, and verify every claim from committed tests and benchmarks.

### Definition of done

- [ ] `make up` starts everything locally; `make test` and `make test-integration` pass; CI is green on `main`.
- [ ] Public HTTPS deployment with a seeded demo tenant and the chaos receiver.
- [ ] Concurrency and crash tests (no double lease, `kill -9` recovery, failure isolation) pass in CI.
- [ ] Standard Webhooks test vectors pass; verify SDKs published or installable from the repo.
- [ ] OpenAPI spec complete and contract-tested; rendered at `/docs`.
- [ ] Grafana dashboard JSON committed; one message traceable end to end.
- [ ] `docs/benchmarks/` contains real results with hardware and commands, plus one before-and-after optimization.
- [ ] 8 or more ADRs, `security.md`, `scaling.md`, runbooks, known limitations.
- [ ] README: problem, demo GIF, architecture diagram, quick start, feature status table (Implemented and tested / Implemented / Designed only), benchmarks summary, limitations, roadmap.
- [ ] 2-minute demo video linked from the README.

### Resume bullets (fill brackets only with measured numbers)

- Built Hookline, a multi-tenant webhook delivery platform in Go and PostgreSQL providing at-least-once delivery with lease-based work claiming (`SKIP LOCKED`), verified by crash tests showing zero lost messages when workers are killed mid-delivery.
- Designed per-endpoint protection with a Redis token bucket and shared circuit breaker, keeping healthy endpoints' p95 delivery lag at \[X ms\] while one endpoint failed 100% of requests at \[Y msg/s\].
- Implemented Standard Webhooks HMAC signing with zero-downtime secret rotation, dial-time SSRF protection and AES-GCM envelope encryption for endpoint secrets.
- Sustained \[N\] published messages/s at p95 ingest latency of \[X ms\] on a \[vCPU/RAM\] VM; cut claim-query time from \[A\] to \[B\] with a partial index, measured with k6 and `EXPLAIN ANALYZE`.
- Instrumented the pipeline with OpenTelemetry and Prometheus, shipped a Next.js operations console, and deployed via GitHub Actions to Docker Compose behind Caddy.

### Questions an interviewer will ask (prepare answers from your own code)

1. Why can't you guarantee exactly-once delivery over HTTP? What do receivers do about it?
2. Walk through what happens if a worker crashes after the receiver returned 200 but before you recorded success.
3. Why `SKIP LOCKED` instead of `FOR UPDATE`? What would happen with plain `SELECT` then `UPDATE`?
4. Why not hold the row lock during the HTTP call?
5. Why PostgreSQL instead of Kafka or SQS? At what point would you switch, and what would break first?
6. How does full jitter differ from plain exponential backoff, and why does it matter for a recovering endpoint?
7. How does your breaker decide to open, and why is its state in Redis?
8. What happens to rate limiting and breakers if Redis dies?
9. Explain your SSRF defence. Why check at connect time and not only when the URL is saved?
10. How does secret rotation work without breaking receivers?
11. How do you prevent one tenant's backlog from delaying another tenant's deliveries?
12. How would you add strict per-endpoint ordering, and what does it cost?
13. What did your load test show was the bottleneck, and what did you change?

### Likely objections and how the project answers them

| Objection | Answer with evidence |
| --- | --- |
| "This is a CRUD app with a cron job." | Show the claim query, lease guards, crash test and failure-isolation benchmark |
| "Did an AI write this?" | Walk through an ADR you wrote, a bug you found in testing, and the optimization story |
| "It would never scale." | Show `scaling.md`: the measured bottleneck and the staged plan, honestly labelled as designed |
| "Is it secure?" | Show the STRIDE table, SSRF tests and cross-tenant tests |

### Demo strategy (2 minutes, also the README video)

1. **0:00-0:15** Problem in one sentence and the architecture diagram.
2. **0:15-0:45** Publish an event with curl; show the fan-out timeline and a signed request arriving at the chaos receiver (signature verified).
3. **0:45-1:20** Switch one receiver to fail 100%; show retries with growing gaps, the breaker opening, and the other endpoints staying green on the Overview.
4. **1:20-1:40** Restore the receiver; breaker probes and closes; replay the dead-lettered window with one click.
5. **1:40-2:00** Open the trace in Jaeger and the Grafana dashboard; end on the benchmarks table in the README.

Pin the repo on GitHub, add the live URL and video to the README top, and keep a seeded demo login in the README for recruiters.
