# HOOKLINE — PROJECT EXECUTION TRACKER

**Overall Progress:** 129 / 135 tasks verified (95%)
**Current Phase:** Phase 8 — deployment & final delivery (needs a VM)
**Current Task:** CI green on GitHub; the remaining items need a VM and domain, or Docker on this machine (see blockers)
**Last Updated:** 2026-12-13 10:40 IST

**PROJECT STATUS: NOT COMPLETE.** Everything that does not need a server is implemented and verified, locally and in CI on GitHub. The 6 remaining items: four need a VM and domain (production Compose + Caddy, the scheduled backup, the release deploy, the demo video) and two concern Docker on this Windows machine, which CI already covers.

Legend: `[ ]` not started · `[~]` in progress / partial · `[x]` implemented **and verified in this session** · `[!]` blocked · `[?]` implemented, verification pending.

## Active blockers (owner action required)

| Blocker | What it blocks | Action |
|---|---|---|
| Docker Desktop not installed on this machine (needs admin, WSL2, reboot) | Only running the stack locally (`make up`). CI builds the images and runs the Compose stack (Playwright, chaos) and Trivy | Optional: `wsl --install`, reboot, install Docker Desktop |
| ~~Redis 8 unavailable~~ **resolved in CI 2026-12-13** | — | The integration job runs against a Redis 8 service with `TEST_REQUIRE_SERVICES=1` (a skipped Redis test fails the job) |
| ~~No GitHub remote~~ **resolved 2026-12-13** | — | Public repo https://github.com/SHASHWATPANDEYOFFCOG/hookline; CI runs there (see evidence) |
| No VM / DNS | Public HTTPS deployment, restore test, demo video | Provide a VM (2 vCPU / 4 GB) and a domain |

## Environment (verified)

Go 1.27.5 · PostgreSQL 18.7 (portable, port 5432) · MinGW-w64 GCC 16.2 for `-race` (`C:\Users\Public\hookline-tools`) · sqlc 1.31.1 · goose 3.30.2 · govulncheck · Node 24.14 · pnpm 12.29 · Playwright Chromium · k6 2.4.0. All user-local, checksums verified where published. `source scripts/dev-env.sh` sets PATH.

---

## PHASE 0 — ENVIRONMENT & REPOSITORY SETUP (11/13)
- [x] Inspect repository — empty folder; no prior implementation (UPGRADE_AUDIT.md).
- [x] Verify original project specification — `docs/PROMPT.md` verbatim.
- [x] Initialize Git — `main`, Conventional Commits (`git log --oneline`).
- [x] Configure project directory structure — matches spec.
- [x] Install Go — 1.27.5.
- [x] Install Node.js dependencies — `pnpm install --frozen-lockfile` clean.
- [x] Install pnpm — 12.29.0.
- [!] Install Docker Desktop — on this machine (needs admin + WSL2). CI runners provide Docker for image builds, Compose e2e and chaos.
- [x] Configure PostgreSQL — 18.7; migrations apply.
- [x] Configure Redis — Redis 8 in Compose and as the CI service; the integration suite runs against it in CI ([run](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/runs/49069025915)). Not installed on this Windows machine (no native build).
- [x] Configure environment variables — `.env.example`; start-up validation unit-tested.
- [x] Create Docker Compose configuration — the dev stack is built from the Dockerfiles and run in CI: Playwright 18/18 against it, plus the chaos script ([run](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/runs/49069025915)).
- [~] Verify development environment — everything on this machine except Docker/Redis (both verified in CI).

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

## PHASE 3 — WEBHOOK DELIVERY ENGINE (16/16)
- [x] Message ingestion · [x] Idempotency · [x] Transactional fan-out · [x] Worker implementation
- [x] Lease management — **8 workers × 10,000 tasks: each claimed exactly once, 0 duplicates**.
- [x] Delivery attempts · [x] Exponential backoff (full jitter, distribution test) · [x] Retry scheduling (500/410/429 Retry-After)
- [x] HMAC signing (spec vector) · [x] Secret rotation (dual signature, 24 h)
- [x] Circuit breakers — in-process, on miniredis, in worker integration (opens after 10 failures, bulk-defers the rest) and **on a real Redis 8 in CI**: the full transition table plus exactly one half-open probe among 16 concurrent workers.
- [x] Rate limiting — Lua maths = Go maths on miniredis **and on a real Redis 8 in CI** (after fixing a Lua number-precision bug the real server exposed, bug 9); an atomic shared bucket under 8 racing workers; endpoint deferral and API key 429.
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

## PHASE 6 — SECURITY & RELIABILITY (14/15)
- [x] SSRF protection · [x] DNS rebinding protection (dial-time control) · [x] Tenant isolation · [x] Database integrity (tenant-aware FK, guarded writes)
- [x] API security (CSRF double-submit, security headers, hidden internals) · [x] Secret encryption · [x] API key hashing · [x] RBAC verification · [x] Audit logging
- [x] Rate-limit testing · [x] Replay idempotency · [x] Worker crash recovery
- [?] Database backup — `pg_dump -Fc` procedure verified; the scheduled Compose service has not run · [x] Restore testing — pg_restore round trip, all row counts and 40 partitions match
- [x] Dependency vulnerability scanning — `govulncheck ./...`: No vulnerabilities found; `pnpm audit --prod`: No known vulnerabilities found

## PHASE 7 — TESTING & PERFORMANCE (15/15)
- [x] Go unit tests · [x] Backend integration tests · [x] Frontend unit tests (32) · [x] API contract tests (48/48)
- [x] Playwright E2E tests (18/18 against the real Go stack locally, and 18/18 in CI against the Compose-built images) · [x] Security tests (SSRF, cross-tenant, RBAC, CSRF, refresh reuse, XSS rendering)
- [x] Load testing · [x] k6 benchmarks (`docs/benchmarks/README.md`)
- [x] Chaos tests — in CI against Compose (`scripts/chaos-compose.sh`): Redis stopped 15 s mid-publish (300/300 accepted and delivered, 90 of 90 published in the outage delivered within it) and every worker SIGKILLed with 20 deliveries in flight (60/60 delivered, 20 duplicate redeliveries); PostgreSQL restart locally (`scripts/chaos-pg-restart.sh`).
- [x] Lighthouse audit — desktop 100 on all pages; mobile Overview 91, Endpoint detail 88 (was 56) · [x] Bundle analysis — `next analyze`: form routes 458 → 354 KiB, endpoint detail 463 → 287 KiB
- [x] Database query optimization — partial index: **4.0 ms vs 486.8 ms** (2 M rows)
- [x] Accessibility audit · [x] Production build verification (`go build`, `next build`) · [x] Regression testing (full suites rerun after every fix)

## PHASE 8 — DEPLOYMENT & FINAL DELIVERY (11/14)
- [?] Production Docker configuration (images verified: CI builds them for linux/amd64 + arm64, Trivy finds no fixable HIGH/CRITICAL, then pushes them to GHCR; `docker-compose.prod.yml` + Caddy not run, no VM) · [x] CI pipeline — every job green on GitHub, images included ([run](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/runs/49070037333)); branch protection requires `go`, `integration`, `web`, `e2e` · [!] CD: `release.yml` deploy to the VM (needs a VM and secrets)
- [x] Environment configuration · [x] Database migration deployment (`api migrate`; the Compose one-off `migrate` service runs before the api in CI)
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

### 2026-12-13 — GitHub Actions (public repository)

Run [49067065910](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/runs/49067065910), first push: `go`, `web`, `contract`, `e2e` and `chaos` passed; two jobs failed and were fixed:

```
security     gitleaks-action defaulted to gitleaks 8.24.3, which ignores [[allowlists]]: 7 findings that
             8.30.1 clears with the same config (local: 31 commits, no leaks)  -> pinned GITLEAKS_VERSION 8.30.1
integration  TestRealRedisMatchesLocal on Redis 8: "step 5: redis {Wait:16ms}, local 15 ms"  -> bug 9, fixed
chaos        passed, but only 27 deliveries during the 15 s Redis outage  -> bug 11, redisgate
```

Run [49069025915](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/runs/49069025915), with the fixes: every verification job passed.

```
go           gofmt, go vet, golangci-lint v2.16 "0 issues", govulncheck "No vulnerabilities found",
             go test -race (unit), sdk/verify-go
integration  go test -race -tags=integration -p 1 ./... on PostgreSQL 18 + Redis 8 with TEST_REQUIRE_SERVICES=1
             (a skipped Redis test fails the job): 14 packages ok; core-package coverage 84.0%
contract     Redocly "Your API description is valid"; kin-openapi suite ok (TestMain fails the run unless
             all 48 documented operations are exercised and validated)
web          eslint, tsc, vitest 32/32, next build, pnpm audit "No known vulnerabilities found",
             verify-ts: tsc, committed dist/ identical to a rebuild, node --test 4/4
e2e          Playwright 18/18 against the images, started with docker compose up (1.5 min)
chaos        Redis stopped 15.2 s: 300 x 202, 300/300 delivered, 0 duplicates; published during the outage 90,
             delivered during the outage 90.  SIGKILL every worker with 20 tasks in flight: 60/60 delivered;
             receiver 80 requests, 20 duplicates (the interrupted deliveries)
security     gitleaks 8.30.1 "no leaks found"; Trivy fs (HIGH/CRITICAL with a fix available): pass
images       hookline-web built and pushed, then Trivy failed it (glibc/OpenSSL in the stale Debian 12 base)
             -> bug 12; the other four were cancelled by fail-fast
```

Run [49070037333](https://github.com/SHASHWATPANDEYOFFCOG/hookline/actions/runs/49070037333), Debian 13 bases: **every job passed**, images included.

```
images       api, worker, janitor, chaos-receiver, web: built for linux/amd64 + linux/arm64; the amd64 build scanned
             before pushing - Trivy (debian 13.8) 0 fixable HIGH/CRITICAL; pushed with provenance to
             ghcr.io/shashwatpandeyoffcog/hookline-<name>:sha-6a0eac1
e2e          Playwright 18/18 against the Compose-built Debian 13 images (1.5 min)
chaos        Redis stopped 15.1 s: published during the outage 98, delivered during it 96; 300/300 delivered.
             SIGKILL every worker with 17 tasks in flight: 60/60 delivered; receiver 77 requests, 17 duplicates
integration  all packages ok on PostgreSQL 18 + Redis 8; core-package coverage 84.0%
```

SDKs installed from the public repository (scratch projects): `go get github.com/SHASHWATPANDEYOFFCOG/hookline/sdk/verify-go@main` and `pnpm add "github:SHASHWATPANDEYOFFCOG/hookline#path:sdk/verify-ts"` both verify the Standard Webhooks test vector and reject a tampered body.

Local, same code: `go test -race -tags=integration ./...` all ok · golangci-lint 0 issues · gitleaks no leaks · Playwright 18/18 (3.8 min on an idle machine; one earlier attempt timed out in the axe sweep while the Go suite ran on the same CPU).

## Bugs found by tests (interview material)

1. **pgx enum arrays** — replay requests returned 500 because `task_status[]` was unknown to pgx → register enum + array types on every pool connection.
2. **SQLSTATE 42P08** — `SetEndpointStatus` reused `@status` with two deduced types → pause/resume 500 → explicit casts.
3. **Janitor zero retention** — kill -9 test intermittently showed 29/30 tasks: a zero `Retention` meant "keep nothing" → safe defaults + unit test.
4. **Replay default window** — `datetime-local` minute precision excluded the current minute (preview showed 0) → round the end up.
5. **Accessibility** — axe found `aria-hidden-focus` (Recharts focus layer), `aria-required-children` (JSON tree role), `link-in-text-block` (colour-only links) and a 296 px overflow on `/system` at 390 px → all fixed and re-verified.
6. **Span names with raw paths** — Jaeger showed `POST /v1/apps/<uuid>/messages`: otelhttp names spans before routing → renamed to the route pattern in the wrappers.
7. **Layout shift + oversized bundles** — Lighthouse mobile 56 on endpoint detail (CLS 0.305, TBT 1.9 s); `next analyze` found 132 KiB of zod and form code on read-only pages → code-splitting, height-matched skeletons, `zod/mini`.
8. **Failure isolation hypothesis** — bulk deferral did not move p95; interleaved repeats showed p95 noise exceeds the effect on a shared laptop, so no improvement is claimed.
9. **Lua number precision** — the first CI run against a real Redis 8 failed `TestRealRedisMatchesLocal`: Redis said wait 16 ms where the Go bucket says 15 ms. Lua 5.1 `tostring` keeps 14 significant digits, so the stored token count drifted from the Go float64 and `math.ceil` rounded up; replaying the sequence with 14-digit storage reproduces 16 ms (and 42 vs 41 ms two steps later). miniredis formats numbers differently, so it never showed. Fix: store tokens with `%.17g`, which round-trips a double.
10. **TypeScript SDK did not type-check** — `node --test` strips types without checking them, so `verify-ts` passed its tests while failing `tsc` under TypeScript 5.7+ (generic `Uint8Array` vs Web Crypto's `ArrayBuffer`-backed views). Found when building it for installs from GitHub; CI now type-checks it and verifies the committed build.
11. **Redis outage throughput** — the first Compose chaos run lost nothing, but only 27 deliveries completed during a 15 s Redis outage: every rate-limit and breaker call paid go-redis's dial retries before falling back. Fix: `internal/redisgate` skips Redis for 1 s after an error with a single probe per cooldown. Next run: **90 of the 90 messages published during the outage were delivered within it**.
12. **Stale base image** — the Trivy image scan failed `hookline-web` on 8 fixable HIGH/CRITICAL findings (glibc, OpenSSL): `distroless/nodejs24-debian12` had not been rebuilt since 2026-02-24. Fix: maintained Debian 13 bases, and the images job now scans before it pushes.

## Final technical audit

| Area | Assessment |
|---|---|
| Delivery guarantees | At-least-once proven under concurrency (10 k tasks, 8 workers) and crash (kill -9); guarded writes fence stale workers. |
| Data model | Spec schema + justified additive columns; partitions and retention automated; claim path measured. |
| Security | STRIDE table with tests per control; honest gaps (CSP unsafe-inline, no email invites, key-set rotation designed). |
| API | Spec-first contract enforced by tests in both directions. |
| Frontend | Real-data-only console; a11y and responsiveness verified by automation. |
| Operations | CI runs on GitHub for every push to main and every PR (real PostgreSQL + Redis, Compose e2e and chaos, gitleaks, Trivy); branch protection on main. Metrics, dashboard and runbooks verified locally. Deployment, scheduled backups and the release workflow await a VM. |
| Technical debt | 3 React-Compiler opt-outs (TanStack Table, RHF `watch`); hand-written TS API types; no tenant-fair claiming. |

## Production-readiness assessment

**Ready for a staging deployment**; not yet production-proven. Verified in CI: the integration suite against real PostgreSQL 18 and Redis 8, Playwright against the Compose-built images, the Redis-stop and worker-SIGKILL chaos scenarios, secret and dependency scanning. Before calling it production-ready: deploy to the VM behind Caddy, run the scheduled backup there and restore it, observe one trace in Jaeger on the VM, run the PostgreSQL-restart chaos script against Compose, and re-measure benchmarks and Lighthouse on the target VM.

## Next tasks (in order)
1. VM + domain (owner) → set the `production` environment secrets (`DEPLOY_HOST`, `DEPLOY_USER`, `DEPLOY_SSH_KEY`, `HOOKLINE_DOMAIN`) → push a `v*` tag (CI builds, scans and pushes the images, then calls `release.yml`) → restore test, Jaeger trace, Lighthouse and k6 on the VM → record the demo video.
2. Review the open Dependabot PRs: several are major upgrades (TanStack Table 9, TypeScript 7, @types/node 26, jsdom 31, Node 26 base image) and need evaluation rather than a blind merge.
3. Choose a license (the Redocly `info-license` warning; `sdk/verify-ts/package.json` already says MIT).
4. Optional: Docker Desktop on this machine to run the stack locally.
