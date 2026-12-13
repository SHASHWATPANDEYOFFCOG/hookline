# Hookline

[![ci](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/workflows/ci.yml/badge.svg)](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/workflows/ci.yml)

**Reliable webhook delivery for SaaS products.** Publish an event once; Hookline stores it, fans it out to every subscribed endpoint, signs each request (Standard Webhooks), retries failures with jittered backoff, protects struggling receivers with rate limits and circuit breakers, and lets operators inspect and replay every delivery.

> Live demo and 2-minute video: **not yet published** (deployment pending a VM; see [Status](#status-and-limitations)).

![Overview](docs/screenshots/overview-1440.png)

## Why

Every B2B product that emits events rebuilds the same fragile subsystem: receivers time out, return 500s or go down for hours; retries become storms; nobody can answer "did you send it?". Exactly-once delivery over HTTP is impossible, so Hookline delivers **at least once** with a stable `webhook-id` that receivers deduplicate on.

## Architecture

```mermaid
flowchart LR
  P[Producer] -->|POST /v1/apps/id/messages| API[api]
  UI[Console] -->|same-origin /v1| API
  API -->|one tx: message + tasks| PG[(PostgreSQL 18<br/>source of truth + queue)]
  W[worker x N] -->|SKIP LOCKED claims, leases| PG
  W -->|token bucket, breaker| R[(Redis 8)]
  W -->|signed POST| E[Customer endpoints]
  J[janitor] -->|lease recovery, replay, retention| PG
```

Four Go binaries from one module (`api`, `worker`, `janitor`, `chaos-receiver`) and a Next.js console. PostgreSQL is both the source of truth and the work queue, so a message and its delivery tasks commit in one transaction (no dual write). Details: [architecture](docs/architecture.md) · [database](docs/database.md) · [security](docs/security.md) · [scaling](docs/scaling.md) · [ADRs](docs/adr/).

## Quick start

```bash
git clone https://github.com/SHASHWATPANDEYOFFCOG/hookline.git && cd hookline
```

**With Docker** (CI builds this stack and runs its application services on every push; the Prometheus, Grafana and Jaeger containers have not been started under Compose yet):

```bash
make up            # PostgreSQL, Redis, api, 2 workers, janitor, chaos receiver, console, Prometheus, Grafana, Jaeger
open http://localhost:3000
```

**Without Docker** (verified on Windows with a local PostgreSQL 18):

```bash
cp .env.example .env                       # set JWT_SIGNING_KEY and MASTER_ENCRYPTION_KEY (make keys)
make migrate build
./bin/api & ./bin/worker & ./bin/janitor & CHAOS_ADDR=:9000 ./bin/chaos-receiver &
cd apps/web && pnpm install && pnpm build && pnpm start   # http://localhost:3000
./bin/api seed                             # optional, clearly labelled demo tenant (local only)
```

Publish an event:

```bash
curl -X POST localhost:8080/v1/apps/$APP/messages \
  -H "Authorization: Bearer $HOOKLINE_API_KEY" -H "Idempotency-Key: order-7781-paid" \
  -d '{"event_type":"invoice.paid","payload":{"invoice_id":"inv_123","amount":4999,"currency":"INR"}}'
# 202 {"id":"…","event_type":"invoice.paid","tasks_created":3,"created_at":"…"}
```

Verify on the receiving side with the Go or TypeScript helper ([install and usage](sdk/README.md)):

```bash
go get github.com/SHASHWATPANDEYOFFCOG/hookline/sdk/verify-go@main
pnpm add "github:SHASHWATPANDEYOFFCOG/hookline#path:sdk/verify-ts"
```

## Feature status

| Feature | Status |
|---|---|
| Multi-tenant API, signup/login, refresh-token rotation with reuse detection, RBAC, API keys with scopes | **Implemented and tested** |
| Applications, event types, endpoints, filters, pause/resume, test event | **Implemented and tested** |
| Idempotent ingest (canonical-body hash), transactional fan-out, 256 KB cap | **Implemented and tested** |
| Lease-based claiming (`SKIP LOCKED`), guarded result writes, janitor lease recovery | **Implemented and tested** (8 workers × 10,000 tasks: every task claimed once; `kill -9` of the real worker: zero lost) |
| Full-jitter retries, dead-letter, 410 disables, Retry-After honoured | **Implemented and tested** |
| Standard Webhooks signing, 24 h dual-signature rotation, AES-256-GCM envelope-encrypted secrets | **Implemented and tested** (spec test vector) |
| Per-endpoint token bucket and circuit breaker (Redis Lua, local fallback), per-endpoint in-flight cap, auto-disable | **Implemented and tested** in-process, on miniredis and on a real Redis 8 in CI (which caught a Lua number-precision bug, now fixed) |
| SSRF defence (create-time and dial-time IP checks, no redirects) | **Implemented and tested** |
| Replay jobs (1,000-task chunks, crash-resumable), audit log, partition maintenance and retention | **Implemented and tested** |
| OpenAPI contract with kin-openapi contract tests (48/48 operations) and Scalar docs | **Implemented and tested** |
| Message export (NDJSON/CSV, streamed, admin-only, audited) | **Implemented and tested** |
| Operations console (overview, apps, endpoint detail, messages, fan-out timeline, settings, command palette, shortcuts, dark/light) | **Implemented and tested** (18 Playwright tests; axe on 13 routes in light at 2 widths and in dark; no overflow at 3 widths; Lighthouse desktop 100) |
| Verify SDKs (Go, TypeScript) | **Implemented and tested** |
| OpenTelemetry traces (api → task row → worker → HTTP client) in Jaeger | **Implemented and tested** (`scripts/trace-check.sh`) |
| Prometheus metrics and Grafana dashboard | **Implemented and tested** (`scripts/observability-check.sh`: Prometheus scrapes all binaries, Grafana loads the dashboard and queries Prometheus) |
| Analytics page (endpoints ranked by failures, latency percentiles) and incident feed | **Implemented and tested** |
| PostgreSQL restart under load (503 + Retry-After, no loss) and backup/restore | **Implemented and tested** (`scripts/chaos-pg-restart.sh`, pg_dump/pg_restore) |
| Chaos against Compose: Redis stopped mid-publish, every worker SIGKILLed mid-delivery | **Implemented and tested in CI** (`scripts/chaos-compose.sh`: nothing lost; deliveries keep pace while Redis is down; interrupted deliveries are redelivered) |
| Docker images, Compose (dev/prod), Caddy TLS, nightly backups, GitHub Actions CI/release/loadtest | **CI runs on every push to main and every PR**: multi-arch images built, Trivy-scanned before they are pushed to GHCR, and the dev Compose stack driven by Playwright and the chaos script. Prod Compose, Caddy, backups and the release deploy are **implemented, not executed** (no VM) |
| Strict per-endpoint FIFO, tenant sharding / Kafka dispatch, consumer portal | **Designed only** |

## Benchmarks

Measured on a laptop (Ryzen 5 5500U, 5.8 GB RAM) with everything co-located; full method and raw output in [docs/benchmarks](docs/benchmarks/README.md).

| Measurement | Result |
|---|---|
| Claim query, 2 M rows (1 M pending) | **4.0 ms** with the partial index vs 486.8 ms with a full index (~120×, 21 vs ~18,000 buffers) |
| Ingest, one api replica, 3 endpoints/app | 344 req/s average over a 50→800 req/s ramp, p50 15 ms, p95 72 ms, p99 167 ms, 0 errors |
| End-to-end lag at 100 msg/s (300 deliveries/s), 1 worker | p50 8 ms, p95 14 ms, 0 duplicates |
| Failure isolation (1 of 10 endpoints failing 100%) | healthy p50 unchanged (8–14 ms); only 12–13 attempts reached the failing endpoint; p95 too noisy on a shared laptop to claim |
| Signing | ~2.5–3.0 µs per ~1 KB payload |
| PostgreSQL restart during 50 msg/s publishing | 366 × 503 with Retry-After, 0 × 500; all 1,414 accepted messages delivered |
| Lighthouse (mobile / desktop) | Overview 91 / 100, Endpoint detail 88 / 100 (endpoint mobile was 56 before code-splitting and CLS fixes) |
| Core package coverage (delivery, ratelimit, breaker, signing, ssrf, messages) | 84.0 % of statements (CI: unit + integration suites on PostgreSQL 18 and Redis 8) |

## Status and limitations

Progress, evidence and blockers: [docs/PROGRESS.md](docs/PROGRESS.md). Known limitations: [security gaps](docs/security.md#known-gaps-honest-list), [scaling](docs/scaling.md). Not done yet (needs a VM and domain): the public deployment and release workflow, the scheduled backup on the server, Lighthouse and k6 on the target machine, and the demo video.

## Versions

Go 1.27.5 · PostgreSQL 18.7 · Redis 8 (Compose) · Next.js 16.5.1 · React 19.3.1 · Tailwind CSS 4.3.3 · TypeScript 5 · pgx 5.13 · sqlc 1.31.1 · goose 3.30.2 · OpenTelemetry Go 1.48 · Playwright 1.66 · Vitest 5.1 · k6 2.4.0

## Repository

`cmd/` binaries · `internal/` packages · `db/` migrations and queries · `apps/web` console · `sdk/` verifiers · `deploy/` images, Compose, observability · `loadtest/k6` · `docs/` spec, ADRs, benchmarks, runbooks.
