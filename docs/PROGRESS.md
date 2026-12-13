# HOOKLINE — PROJECT EXECUTION TRACKER

**Overall Progress:** 122 / 133 tasks verified (92%)
**Current Phase:** Phase 8 — deployment & final delivery (blocked on owner environment)
**Current Task:** Waiting for Docker Desktop / GitHub remote / VM (see blockers)
**Last Updated:** 2026-12-13 08:30 IST

**PROJECT STATUS: NOT COMPLETE.** Everything that can run on this machine is implemented and verified. All 11 remaining items need Docker, Redis 8, a GitHub remote or a VM (the demo video needs the public deployment).

Legend: `[ ]` not started · `[~]` in progress / partial · `[x]` implemented **and verified in this session** · `[!]` blocked · `[?]` implemented, verification pending.

## Active blockers (owner action required)

| Blocker | What it blocks | Action |
|---|---|---|
| Docker Desktop not installed (needs admin, WSL2, reboot) | `make up`, image builds, Trivy, Compose chaos scripts (Redis stop, PostgreSQL restart), testcontainers | `wsl --install`, reboot, install Docker Desktop, then ask the agent to resume |
| Redis 8 unavailable (no native Windows build) | Real-Redis runs of the token-bucket and breaker Lua (verified on miniredis only) | Same as above; then `TEST_REDIS_URL=redis://localhost:6379/0 make test-integration` |
| No GitHub remote | CI execution, branch protection, GHCR images | Create the repo; approve a push |
| No VM / DNS | Public HTTPS deployment, restore test, demo video | Provide a VM (2 vCPU / 4 GB) and a domain |

## Environment (verified)

Go 1.27.5 · PostgreSQL 18.7 (portable, port 5432) · MinGW-w64 GCC 16.2 for `-race` (`C:\Users\Public\hookline-tools`) · sqlc 1.31.1 · goose 3.30.2 · govulncheck · Node 24.14 · pnpm 12.29 · Playwright Chromium · k6 2.4.0. All user-local, checksums verified where published. `source scripts/dev-env.sh` sets PATH.

---

## PHASE 0 — ENVIRONMENT & REPOSITORY SETUP (10/13)
- [x] Inspect repository — empty folder; no prior implementation (UPGRADE_AUDIT.md).
- [x] Verify original project specification — `docs/PROMPT.md` verbatim.
- [x] Initialize Git — `main`, Conventional Commits (`git log --oneline`).
- [x] Configure project directory structure — matches spec.
- [x] Install Go — 1.27.5.
- [x] Install Node.js dependencies — `pnpm install --frozen-lockfile` clean.
- [x] Install pnpm — 12.29.0.
- [!] Install Docker Desktop.
- [x] Configure PostgreSQL — 18.7; migrations apply.
- [!] Configure Redis.
- [x] Configure environment variables — `.env.example`; start-up validation unit-tested.
- [?] Create Docker Compose configuration — written, YAML-validated; not run.
- [~] Verify development environment — everything except Docker/Redis.

## PHASE 1 — ARCHITECTURE & DATABASE (11/11)
- [x] Complete architecture audit — `docs/UPGRADE_AUDIT.md`, `docs/architecture.md`.
- [x] Define backend module structure.
- [x] Define frontend architecture — ADR-0009.
- [x] Design database schema — ADR-0006.
- [x] Create database migrations — 5 goose migrations.
- [x] Configure sqlc.
- [x] Configure goose — embedded; `api migrate`.
- [x] Define API contracts — `docs/api/openapi.yaml`; **48/48 operations contract-tested**.
- [x] Implement database connection management.
- [x] Implement health checks.
- [x] Verify migrations and database connectivity.

## PHASE 2 — AUTHENTICATION & API (13/13)
- [x] User registration · [x] Login · [x] JWT authentication · [x] Refresh-token rotation (reuse revokes family; logout server-side) · [x] Organization management · [x] Multi-tenancy (14 cross-tenant attempts → 404) · [x] RBAC (matrix + live demotion/removal) · [x] API key management · [x] Application management · [x] Endpoint management · [x] Event type management · [x] Request validation · [x] API integration tests.

## PHASE 3 — WEBHOOK DELIVERY ENGINE (14/16)
- [x] Message ingestion · [x] Idempotency · [x] Transactional fan-out · [x] Worker implementation
- [x] Lease management — **8 workers × 10,000 tasks: each claimed exactly once, 0 duplicates**.
- [x] Delivery attempts · [x] Exponential backoff (full jitter, distribution test) · [x] Retry scheduling (500/410/429 Retry-After)
- [x] HMAC signing (spec vector) · [x] Secret rotation (dual signature, 24 h)
- [?] Circuit breakers — verified in-process, on miniredis Lua and in worker integration (opens after 10 failures, bulk-defers the rest); real Redis pending.
- [?] Rate limiting — Lua maths = Go maths on miniredis; endpoint deferral and API key 429 verified; real Redis pending.
- [x] Replay jobs (2,500 tasks, crash after chunk 1, resume exact) · [x] Janitor implementation · [x] Chaos Receiver
- [x] Delivery reliability tests — **kill -9 of the real worker binary: zero lost (4/4 runs, -race)**; graceful shutdown leaves no leases.

## PHASE 4 — PREMIUM FRONTEND & UI/UX (23/23)
- [x] Establish design tokens · [x] Implement dark theme (axe: 0 violations on all 12 routes in dark mode; persists across reload) · [x] Implement light theme · [x] Typography system
- [x] Responsive application layout · [x] Premium sidebar · [x] Navigation system · [x] Global command palette (e2e: Ctrl+K → page, application, message id)
- [x] Keyboard shortcuts (`g m`, `?` in e2e) · [x] Overview dashboard · [x] Applications page · [x] Endpoint management
- [x] Message Explorer (filters, ID lookup, keyset pagination, NDJSON/CSV export — integration + e2e download) · [x] Message details · [x] Delivery timeline
- [x] Analytics dashboard — `/analytics`: tenant latency percentiles, outcomes over 24 h / 7 d, endpoints ranked by failures (integration + e2e + axe light/dark)
- [x] Settings · [x] API documentation (Scalar from the tested contract) · [x] Loading states (e2e: skeletons visible while /v1/overview is delayed 1.5 s) · [x] Error states (unit) · [x] Empty states (e2e)
- [x] Mobile responsiveness — no horizontal overflow on 12 routes at 390/768/1440 px
- [x] Accessibility testing — **axe WCAG 2.0/2.1 A/AA: 0 violations on 12 routes at 1440 and 390 px** + login page

## PHASE 5 — ADVANCED VISUALIZATION & OBSERVABILITY (15/15)
- [x] Infrastructure topology visualization (2D, live from /readyz + overview; keyboard + list equivalent)
- [x] Interactive message-flow visualization (fan-out timeline, attempt detail) · [x] Live delivery activity (10 s refresh) · [x] Endpoint health visualization
- [x] Distributed tracing — `scripts/trace-check.sh`: one trace = api `POST /v1/apps/{app_id}/messages` → worker `deliver` → client POST (Jaeger 2.23)
- [x] Prometheus metrics — Prometheus 3.17 scrapes api, worker and janitor (all targets up)
- [x] Grafana dashboards — Grafana 13.4 loads the provisioned dashboard (8 panels) and queries Prometheus; 11/12 panel queries return live data (Redis fallback correctly empty without Redis) — `scripts/observability-check.sh` · [x] Jaeger integration (OTLP/HTTP → Jaeger, queried via its API) · [x] OpenTelemetry instrumentation (span names fixed to route patterns)
- [x] Incident history — `/v1/incidents` feed (breaker, failing, auto-disable, 410) for every role, shown on `/analytics`; per-endpoint timeline on endpoint detail
- [x] Failure diagnostics — attempt outcome, status, duration, error, 2 KB response, signature headers
- [x] SSE integration where justified — evaluated, not justified for v1 (TECHNICAL_IMPROVEMENTS.md)
- [x] 3D architecture visualization ADR — ADR-0010 (declined) · [x] 3D implementation if approved — not applicable
- [x] Visualization performance testing — Lighthouse on chart pages (Overview, Endpoint detail) + bundle analysis (benchmarks/frontend.md)

## PHASE 6 — SECURITY & RELIABILITY (13/15)
- [x] SSRF protection · [x] DNS rebinding protection (dial-time control) · [x] Tenant isolation · [x] Database integrity (tenant-aware FK, guarded writes)
- [x] API security (CSRF double-submit, security headers, hidden internals) · [x] Secret encryption · [x] API key hashing · [x] RBAC verification · [x] Audit logging
- [x] Rate-limit testing · [x] Replay idempotency · [x] Worker crash recovery
- [?] Database backup — `pg_dump -Fc` procedure verified; the scheduled Compose service has not run · [x] Restore testing — pg_restore round trip, all row counts and 40 partitions match
- [x] Dependency vulnerability scanning — `govulncheck ./...`: No vulnerabilities found; `pnpm audit --prod`: No known vulnerabilities found

## PHASE 7 — TESTING & PERFORMANCE (14/14)
- [x] Go unit tests · [x] Backend integration tests · [x] Frontend unit tests (32) · [x] API contract tests (45/45)
- [x] Playwright E2E tests (18/18 against the real Go stack) · [x] Security tests (SSRF, cross-tenant, RBAC, CSRF, refresh reuse, XSS rendering)
- [x] Load testing · [x] k6 benchmarks (`docs/benchmarks/README.md`)
- [x] Lighthouse audit — desktop 100 on all pages; mobile Overview 91, Endpoint detail 88 (was 56) · [x] Bundle analysis — `next analyze`: form routes 458 → 354 KiB, endpoint detail 463 → 287 KiB
- [x] Database query optimization — partial index: **4.0 ms vs 486.8 ms** (2 M rows)
- [x] Accessibility audit · [x] Production build verification (`go build`, `next build`) · [x] Regression testing (full suites rerun after every fix)

## PHASE 8 — DEPLOYMENT & FINAL DELIVERY (9/13)
- [?] Production Docker configuration · [?] CI/CD pipeline (YAML validated; not executed)
- [x] Environment configuration · [?] Database migration deployment (`api migrate` verified; Compose one-off not run)
- [x] Logging and monitoring (JSON slog, metrics endpoint, dashboard JSON, runbooks) · [x] Deployment documentation · [x] README
- [x] Architecture documentation · [x] API documentation · [x] Screenshots (`docs/screenshots`, Playwright at 3 widths)
- [ ] Product demonstration (needs public deployment)
- [x] Final technical audit (below) · [x] Final production-readiness report (below)

---

## Evidence log (latest runs, 2026-12-12)

```
go test -race -count=1 -tags=integration -p 1 ./...      (PostgreSQL 18.7)
ok hookline/internal/api 20.992s        ok hookline/internal/delivery 66.067s
ok hookline/internal/auth 2.214s        ok hookline/internal/httpx 2.819s
ok hookline/internal/breaker 3.737s     ok hookline/internal/janitor 1.144s
ok hookline/internal/config 1.867s      ok hookline/internal/messages 2.171s
ok hookline/internal/crypto 1.772s      ok hookline/internal/ratelimit 4.765s
ok hookline/internal/signing 1.711s     ok hookline/internal/ssrf 1.839s
ok hookline/internal/tenancy 1.806s
contract: 45/45 operations exercised and validated
coverage (delivery, ratelimit, breaker, signing, ssrf, messages; all suites): 83.0% of statements
sdk/verify-go: ok    sdk/verify-ts: 4/4 pass
apps/web: tsc clean · eslint 0 errors (3 React-Compiler library warnings) · vitest 32/32 · next build OK · playwright 13/13
go vet, gofmt clean · govulncheck: No vulnerabilities found · pnpm audit --prod: No known vulnerabilities found
```

Key measurements: see `docs/benchmarks/README.md` (claim query 4.0 ms vs 486.8 ms; ingest 344 req/s avg, p95 72 ms, 0 errors; e2e lag p50 8 ms / p95 14 ms at 300 deliveries/s; failure isolation: healthy p50 unchanged, p95 noise-dominated on the laptop).

### 2026-12-13 additions

```
scripts/trace-check.sh          TRACE OK: hookline-api server POST /v1/apps/{app_id}/messages -> hookline-worker deliver -> client POST
scripts/chaos-pg-restart.sh     accepted=1414 in_db=1414 delivered=1414 duplicates=1; 366 x 503 (366 with Retry-After), 0 other; CHAOS OK
pg_dump/pg_restore              every table MATCH, 40 partitions restored
go test -race -tags=integration ./...   all ok; contract: 48/48 operations exercised and validated
apps/web: vitest 32/32 · playwright 18/18 · lighthouse (mobile) overview 91, endpoint 88; desktop 100
scripts/observability-check.sh  targets api/worker/janitor up; 11/12 panel queries return data; Grafana dashboard loaded (8 panels) and queries Prometheus
```

## Bugs found by tests (interview material)

1. **pgx enum arrays** — replay requests returned 500 because `task_status[]` was unknown to pgx → register enum + array types on every pool connection.
2. **SQLSTATE 42P08** — `SetEndpointStatus` reused `@status` with two deduced types → pause/resume 500 → explicit casts.
3. **Janitor zero retention** — kill -9 test intermittently showed 29/30 tasks: a zero `Retention` meant "keep nothing" → safe defaults + unit test.
4. **Replay default window** — `datetime-local` minute precision excluded the current minute (preview showed 0) → round the end up.
5. **Accessibility** — axe found `aria-hidden-focus` (Recharts focus layer), `aria-required-children` (JSON tree role), `link-in-text-block` (colour-only links) and a 296 px overflow on `/system` at 390 px → all fixed and re-verified.
6. **Span names with raw paths** — Jaeger showed `POST /v1/apps/<uuid>/messages`: otelhttp names spans before routing → renamed to the route pattern in the wrappers.
7. **Layout shift + oversized bundles** — Lighthouse mobile 56 on endpoint detail (CLS 0.305, TBT 1.9 s); `next analyze` found 132 KiB of zod and form code on read-only pages → code-splitting, height-matched skeletons, `zod/mini`.
8. **Failure isolation hypothesis** — bulk deferral did not move p95; interleaved repeats showed p95 noise exceeds the effect on a shared laptop, so no improvement is claimed.

## Final technical audit

| Area | Assessment |
|---|---|
| Delivery guarantees | At-least-once proven under concurrency (10 k tasks, 8 workers) and crash (kill -9); guarded writes fence stale workers. |
| Data model | Spec schema + justified additive columns; partitions and retention automated; claim path measured. |
| Security | STRIDE table with tests per control; honest gaps (CSP unsafe-inline, no email invites, key-set rotation designed). |
| API | Spec-first contract enforced by tests in both directions. |
| Frontend | Real-data-only console; a11y and responsiveness verified by automation. |
| Operations | Metrics, dashboard, runbooks, backups and CI/CD written; execution blocked by environment. |
| Technical debt | 3 React-Compiler opt-outs (TanStack Table, RHF `watch`); hand-written TS API types; no message export; no tenant-fair claiming; Lighthouse/bundle analysis not run. |

## Production-readiness assessment

**Ready for a staging deployment once Docker is available**; not yet production-proven. Before calling it production-ready: run the integration suite against real Redis 8, execute CI and image scans, deploy to the VM behind Caddy, run the Compose chaos scripts (Redis stop, PostgreSQL restart), test a backup restore, observe one trace in Jaeger, and re-measure benchmarks on the target VM.

## Next tasks (in order, once unblocked)
1. Docker → `make up`; `TEST_REDIS_URL` integration run; chaos scripts; flip the `[?]` Redis/Compose items.
2. GitHub → push (with approval) → CI green → branch protection.
3. VM → deploy, restore test, Jaeger trace, Lighthouse, re-run k6 on the VM, record demo video.
4. Redis-outage chaos test (needs Redis) and re-measuring benchmarks on the VM.
