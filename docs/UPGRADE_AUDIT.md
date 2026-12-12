# Upgrade audit

**Date:** 2026-12-12. **Finding:** the repository was empty (one empty `.qodo/` editor folder, no git history), so there was no existing implementation to audit, preserve or refactor. The "upgrade" brief was therefore executed as a from-scratch build of `docs/PROMPT.md`, with the brief's compatible requirements folded in. This document records how each part of the brief was handled.

| Brief requirement | Outcome | Where |
|---|---|---|
| Understand existing project / identify broken features | Not applicable (empty repo) | — |
| Preserve backend; Go/PostgreSQL/Redis; no microservices | Followed: one module, 4 binaries | architecture.md |
| No fake metrics, no non-functional buttons | Followed; every number comes from the API, empty states otherwise; e2e exercises every action | apps/web, e2e |
| Neo-industrial identity, dark + light, tokens | Implemented within the spec's "calm operations console" rules | DESIGN_SYSTEM.md |
| Motion library | Not added: CSS transitions meet the spec's state-change-only motion | ADR-0010 |
| 3D (R3F/Drei) | Evaluated and declined; 2D live topology at `/system` | ADR-0010 |
| Sentry | Not added: no external error service without an account/ADR; errors surface with `request_id` | TECHNICAL_IMPROVEMENTS.md |
| Command palette, shortcuts, live updates | Implemented (cmdk, `/`, `g a`, `g m`, `?`, Ctrl K; 10 s polling) | console-shell.tsx |
| SSE | Evaluated; deferred (10 s polling meets the spec; SSE needs proxy buffering config) | TECHNICAL_IMPROVEMENTS.md |
| Lighthouse 90+ | Desktop 100 everywhere; mobile 88–91 after optimisation (was 56 on endpoint detail) | benchmarks/frontend.md |
| OpenAPI-generated TS client | Evaluated; hand-written types kept small, contract enforced server-side | TECHNICAL_IMPROVEMENTS.md |
| Row-Level Security | Evaluated; not adopted (application-level tenant filter + composite FK + tests) | TECHNICAL_IMPROVEMENTS.md |
| Export capabilities in Message Explorer | Implemented: NDJSON/CSV, streamed, admin-only, audited | internal/api/export.go |
| Incident history / failure diagnostics | Partial: breaker + status timeline per endpoint, attempt detail with response snippet and error | endpoint-detail.tsx |

## Risks found while building (and fixed)

See "Bugs found by tests" in PROGRESS.md: enum-array encoding (500 on replay), SQLSTATE 42P08 on pause/resume, janitor zero-retention deleting live tasks, replay default window excluding the current minute, four accessibility violations found by axe.
