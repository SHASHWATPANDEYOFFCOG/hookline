# HOOKLINE — PROJECT EXECUTION TRACKER

**Overall Progress:** 55 / 133 tasks verified (41%)
**Current Phase:** Phase 1 (API contract) → Phase 4 (frontend)
**Current Task:** OpenAPI contract + contract tests, then Next.js console
**Last Updated:** 2026-12-12 19:50 IST

Status legend: `[ ]` not started · `[~]` in progress · `[x]` implemented **and verified in this session** · `[!]` blocked · `[?]` needs review (implemented, verification incomplete).
A task only gets `[x]` after a test or command proved it; the evidence column says which.

## Active blockers

| Blocker | Impact | Required action (project owner) |
|---|---|---|
| **Docker Desktop not installed** (needs admin rights, WSL2 and a reboot) | Cannot run `make up`, Docker Compose, Redis 8, image builds, Trivy, the Compose-based chaos scripts, or testcontainers. | Install WSL2 (`wsl --install`, reboot) and Docker Desktop, then tell the agent to resume. |
| **Redis 8 unavailable** (no official native Windows build; needs Docker) | Rate-limit and breaker Lua scripts are verified against miniredis (an in-process Redis emulator) only, not real Redis 8. Real-Redis integration tests skip with a "blocked" message. | Same as above; then run `make test-integration` with `TEST_REDIS_URL`. |
| **No GitHub remote / CI run** | CI workflow can be written but not executed; "green in CI" gates cannot be claimed. | Create the GitHub repo and push (agent will not push without approval). |
| **No VM / domain** | Public HTTPS deployment cannot be performed. | Provide a VM and DNS name when ready. |

## Environment (verified)

| Tool | Version | How installed | Evidence |
|---|---|---|---|
| Go | 1.27.5 windows/amd64 | user-local zip, SHA-256 verified | `go version` |
| PostgreSQL | 18.7 (portable binaries) | user-local, cluster in `%LOCALAPPDATA%\hookline-dev\pgdata`, port 5432 | `select version()` |
| MinGW-w64 GCC (for `go test -race`) | 16.2.0 (WinLibs r3) | `C:\Users\Public\hookline-tools\mingw64` (path without spaces), SHA-256 verified | `gcc --version` |
| sqlc / goose / govulncheck | 1.31.1 / 3.30.2 / latest | user-local | `--version` |
| Node.js / pnpm | 24.14.0 / 12.29.0 | preinstalled / `npm i -g pnpm` | `--version` |
| Docker, Redis | — | **blocked** | see above |

`source scripts/dev-env.sh` puts the toolchain on PATH in Git Bash.

---

## PHASE 0 — ENVIRONMENT & REPOSITORY SETUP (8/13)

- [x] Inspect repository. — empty folder (only an empty `.qodo/` editor dir); no prior implementation.
- [x] Verify original project specification. — saved verbatim as `docs/PROMPT.md`.
- [x] Initialize Git. — `main` branch, Conventional Commits.
- [x] Configure project directory structure. — matches spec layout (`cmd/`, `internal/`, `db/`, `docs/`, `deploy/`, …).
- [x] Install Go. — 1.27.5, checksum verified.
- [ ] Install Node.js dependencies. — pending `apps/web`.
- [x] Install pnpm. — 12.29.0.
- [!] Install Docker Desktop. — needs admin + WSL2 + reboot.
- [x] Configure PostgreSQL. — 18.7 running; all 5 migrations apply cleanly.
- [!] Configure Redis. — no native Redis 8 for Windows; needs Docker.
- [x] Configure environment variables. — `.env.example`; `internal/config` validates at start-up and reports every error at once (unit-tested).
- [ ] Create Docker Compose configuration.
- [~] Verify development environment. — Go/PostgreSQL/race detector verified; Docker/Redis blocked.

## PHASE 1 — ARCHITECTURE & DATABASE (8/11)

- [~] Complete architecture audit. — `docs/UPGRADE_AUDIT.md` pending.
- [x] Define backend module structure. — one module, 4 binaries; handlers → services → sqlc store.
- [ ] Define frontend architecture.
- [x] Design database schema. — spec DDL + additive columns (ADR-0006 pending): `refresh_tokens.tenant_id`, `endpoint_secrets.wrapped_dek`, `delivery_tasks.traceparent`, `delivery_attempts.request_headers`, tenant-aware composite FK endpoints→applications.
- [x] Create database migrations. — `db/migrations/00001..00005`, partitioned `messages`/`delivery_attempts`, partition helper functions.
- [x] Configure sqlc. — `db/sqlc.yaml`, generated `internal/store`.
- [x] Configure goose. — embedded migrations; `api migrate` subcommand; used by every integration test.
- [ ] Define API contracts. — `docs/api/openapi.yaml` + kin-openapi contract tests **next**.
- [x] Implement database connection management. — pgxpool with retry on start-up, enum type registration on connect.
- [x] Implement health checks. — `/healthz`, `/readyz` (PostgreSQL + Redis); integration-tested.
- [x] Verify migrations and database connectivity. — fresh migrated DB per test.

## PHASE 2 — AUTHENTICATION & API (13/13)

All verified by `internal/api/api_integration_test.go` against real PostgreSQL 18.7 with `-race`.

- [x] User registration. — email normalised, 409 duplicate, 422 validation, unknown fields rejected.
- [x] Login. — argon2id; timing-equalised unknown-email path; per-IP and per-email throttling.
- [x] JWT authentication. — HS256 pinned, 15 min, `alg=none` rejected (unit test).
- [x] Refresh-token rotation. — reuse of a revoked token revokes the whole family; logout revokes server-side (replayed cookies get 401); double-submit CSRF.
- [x] Organization management. — tenants, `switch-tenant`.
- [x] Multi-tenancy. — 14 cross-tenant read/write attempts all return 404.
- [x] RBAC. — role matrix unit test; role read per request (demotion/removal effective immediately); last-owner protection.
- [x] API key management. — `hl_live_` keys, SHA-256 stored, shown once, scopes, revocation.
- [x] Application management. — CRUD + stats list with keyset pagination.
- [x] Endpoint management. — CRUD, filters, rate limit bounds, pause/resume, test event, stats.
- [x] Event type management. — create/list; archive via PATCH.
- [x] Request validation. — strict JSON decoding, RFC 9457 problems with stable type URIs.
- [x] API integration tests. — 7 suites pass.

## PHASE 3 — WEBHOOK DELIVERY ENGINE (14/16)

Verified by `internal/delivery/delivery_integration_test.go` (real PostgreSQL, `-race`) and unit tests.

- [x] Message ingestion. — 202, 256 KB → 413, unknown event → 422.
- [x] Idempotency. — same key + same canonical body → 200 `Idempotent-Replayed: true`; different body → 422.
- [x] Transactional fan-out. — one `INSERT … SELECT`; filters, paused vs disabled endpoints tested.
- [x] Worker implementation. — claimer → bounded channel → sender pool → batched result writer.
- [x] Lease management. — **8 workers × 10,000 tasks: every task claimed exactly once, 0 duplicate deliveries** (5.7 s locally); lease expiry → janitor recovery → guarded write rejects stale owner.
- [x] Delivery attempts. — attempt rows with outcome, status, 2 KB snippet, signature headers.
- [x] Exponential backoff. — full jitter bounds + uniform-distribution unit tests.
- [x] Retry scheduling. — 500 → retries to max then `dead`; 410 → dead + endpoint disabled + audit; 429 `Retry-After: 30` honoured.
- [x] HMAC signing. — Standard Webhooks spec vector passes; receiver verifies every delivery.
- [x] Secret rotation. — 24 h overlap, both signatures sent (unit), reveal audited (integration).
- [?] Circuit breakers. — state machine verified in-process and via Lua on miniredis; worker defers after 10 failures (integration). **Real Redis 8 not verified (blocked).**
- [?] Rate limiting. — Lua bucket matches Go maths on miniredis; endpoint deferral counts no attempt (integration); API key 429 + RateLimit headers. **Real Redis 8 not verified (blocked).**
- [x] Replay jobs. — 2,500 tasks in 1,000-task chunks, crash after chunk 1, resume: 2,500 copies, each source once.
- [x] Janitor implementation. — advisory-lock leader, lease recovery, auto-disable + audit, partitions, retention.
- [x] Chaos Receiver. — failure rate, status, latency, Retry-After, signature verification, duplicate counting, lag percentiles.
- [x] Delivery reliability tests. — **`kill -9` of the real worker binary mid-delivery: all 30 messages delivered, zero lost** (4/4 runs under `-race`); graceful shutdown finishes in-flight sends and leaves no leases.

## PHASE 4 — PREMIUM FRONTEND & UI/UX (0/23)

- [ ] Establish design tokens. - [ ] Implement dark theme. - [ ] Implement light theme. - [ ] Typography system.
- [ ] Responsive application layout. - [ ] Premium sidebar. - [ ] Navigation system. - [ ] Global command palette.
- [ ] Keyboard shortcuts. - [ ] Overview dashboard. - [ ] Applications page. - [ ] Endpoint management.
- [ ] Message Explorer. - [ ] Message details. - [ ] Delivery timeline. - [ ] Analytics dashboard.
- [ ] Settings. - [ ] API documentation. - [ ] Loading states. - [ ] Error states. - [ ] Empty states.
- [ ] Mobile responsiveness. - [ ] Accessibility testing.

## PHASE 5 — ADVANCED VISUALIZATION & OBSERVABILITY (0/15)

- [ ] Infrastructure topology visualization. - [ ] Interactive message-flow visualization. - [ ] Live delivery activity.
- [ ] Endpoint health visualization.
- [~] Distributed tracing. — OTel provider, otelhttp server/client, traceparent stored on task and continued in worker; not yet observed in Jaeger.
- [~] Prometheus metrics. — all spec metrics registered on an internal listener; scrape not yet verified.
- [ ] Grafana dashboards. - [ ] Jaeger integration. - [~] OpenTelemetry instrumentation. - [ ] Incident history.
- [ ] Failure diagnostics. - [ ] SSE integration where justified. - [ ] 3D architecture visualization ADR.
- [ ] 3D implementation if approved. - [ ] Visualization performance testing.

## PHASE 6 — SECURITY & RELIABILITY (10/15)

- [x] SSRF protection. — every blocked range incl. IPv4-mapped IPv6 and NAT64 (unit); 8 bad URLs rejected at create (integration).
- [x] DNS rebinding protection. — dial-time `Control` re-checks the literal IP (unit).
- [x] Tenant isolation. — cross-tenant suite.
- [~] Database integrity. — tenant-aware FK, CHECKs, guarded writes; no dedicated constraint test yet.
- [~] API security. — security headers, problem hiding, CSRF; CSP for console pending.
- [x] Secret encryption. — AES-256-GCM envelope, AAD binds to endpoint, tamper/key-version tests; plaintext absent from DB.
- [x] API key hashing. — `sha256(key) = key_hash` asserted in DB.
- [x] RBAC verification.
- [x] Audit logging. — key, member, app, endpoint, secret reveal/rotate, breaker, auto-disable events asserted.
- [x] Rate-limit testing. — API key 429; endpoint deferral.
- [x] Replay idempotency. — resume cursor committed with each chunk; no double copies.
- [x] Worker crash recovery. — kill -9 test.
- [ ] Database backup. - [ ] Restore testing.
- [x] Dependency vulnerability scanning. — `govulncheck ./...` → "No vulnerabilities found." (Go only; npm audit pending.)

## PHASE 7 — TESTING & PERFORMANCE (2/14)

- [x] Go unit tests. — 11 packages with tests pass with `-race`.
- [x] Backend integration tests. — api + delivery suites pass against PostgreSQL 18.7.
- [ ] Frontend unit tests. - [ ] API contract tests. - [ ] Playwright E2E tests. - [ ] Security tests.
- [ ] Load testing. - [ ] k6 benchmarks. - [ ] Lighthouse audit. - [ ] Bundle analysis.
- [ ] Database query optimization. - [ ] Accessibility audit. - [ ] Production build verification. - [ ] Regression testing.

## PHASE 8 — DEPLOYMENT & FINAL DELIVERY (0/13)

- [ ] Production Docker configuration. - [ ] CI/CD pipeline. - [ ] Environment configuration.
- [ ] Database migration deployment. - [ ] Logging and monitoring. - [ ] Deployment documentation. - [ ] README.
- [ ] Architecture documentation. - [ ] API documentation. - [ ] Screenshots. - [ ] Product demonstration.
- [ ] Final technical audit. - [ ] Final production-readiness report.

---

## Evidence log

### 2026-12-12 19:48 — full Go suite (unit + integration), `-race`, PostgreSQL 18.7

Command: `TEST_DATABASE_URL=postgres://…/postgres go test -race -count=1 -tags=integration -p 1 ./...`

```
ok  	hookline/internal/api	19.131s
ok  	hookline/internal/auth	1.891s
ok  	hookline/internal/breaker	3.568s
ok  	hookline/internal/config	1.674s
ok  	hookline/internal/crypto	1.667s
ok  	hookline/internal/delivery	74.319s
ok  	hookline/internal/httpx	2.837s
ok  	hookline/internal/janitor	1.240s
ok  	hookline/internal/messages	1.935s
ok  	hookline/internal/ratelimit	4.452s
ok  	hookline/internal/signing	1.911s
ok  	hookline/internal/ssrf	1.766s
ok  	hookline/internal/tenancy	1.772s
```

Selected test logs:

```
TestFailureIsolation: healthy endpoint: 30 deliveries in 2.046s while slow endpoint had finished 0/30
TestConcurrentClaimNoDoubleLease: 10,000 tasks, 8 workers, 5.70s; claims per worker 1175..1305
TestKill9Recovery: killed worker with 16 tasks leased; duplicates delivered (at-least-once): 0..2
```

`go vet -tags=integration ./...` clean · `gofmt -l .` clean · `govulncheck ./...` → No vulnerabilities found.

### Bugs found by tests (kept for the interview story)

1. pgx could not encode `task_status[]` (custom enum array) → replay requests returned 500. Fix: register enum and array types on every pool connection (`store.ConfigurePool`).
2. `SetEndpointStatus` reused `@status` with two deduced types (SQLSTATE 42P08) → pause/resume 500. Fix: explicit `::endpoint_status` casts.
3. Janitor with a zero `Retention` treated it as "retain nothing" and deleted live finished tasks during the kill -9 test (29/30 tasks visible). Fix: safe defaults (30 d / 72 h) plus a unit test.

## Next tasks (in order)

1. `docs/api/openapi.yaml` + kin-openapi contract tests on every handler response.
2. Next.js console (`apps/web`): tokens, auth, overview, apps, endpoints, messages, settings, docs; Vitest; Playwright + axe.
3. Verify SDKs (`sdk/verify-ts`, `sdk/verify-go`).
4. Docker/Compose/Caddy/observability configs, CI workflows (written; execution blocked until Docker/GitHub).
5. ADRs 0001–0010, architecture/database (EXPLAIN plans)/security/scaling/deploy docs, runbooks, upgrade docs.
6. Benchmarks that can run locally: `BenchmarkSign`, claim-query EXPLAIN with 1M tasks (partial vs full index), k6 (portable binary) against local binaries.
