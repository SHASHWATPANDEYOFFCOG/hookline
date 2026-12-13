# Frontend performance and accessibility

Measured 2026-12-13 on the benchmark laptop (Ryzen 5 5500U, 5.8 GB RAM, Windows 11), production build (`next build` + `next start`) against the real Go stack with seeded data (20 messages delivered). Commands are in `apps/web/e2e/`.

## Lighthouse 13 (`node e2e/lighthouse.mjs`)

Authenticated pages are audited in a signed-in browser profile (Playwright logs in; Lighthouse attaches over CDP; each new tab restores the session through the refresh cookie). Mobile = Lighthouse default (Moto G Power emulation, 4× CPU slowdown, simulated slow 4G); desktop = Lighthouse desktop config. Because the session must survive, storage is not reset, so loads after the first are warm-cache.

| Page | Preset | Before (commit 7d3e4e5) perf / a11y / BP | After (27daa11) perf / a11y / BP | After: LCP · TBT · CLS |
|---|---|---|---|---|
| Overview | mobile | 81 / 98 / 100 | **91** / 98 / 100 | 0.7 s · 380 ms · 0.023 |
| Endpoint detail | mobile | **56** / 99 / 96 | **88** / 99 / 96 | 1.4 s · 480 ms · 0.053 |
| Login | mobile | 99 / 100 / 96 | 100 / 100 / 96 | 0.7 s · 40 ms · 0 |
| Overview | desktop | 100 / 98 / 100 | 100 / 98 / 100 | 0.2 s · 0 ms · 0.007 |
| Endpoint detail | desktop | 97 / 99 / 96 | 100 / 99 / 96 | 0.4 s · 0 ms · 0.002 |
| Login | desktop | 100 / 100 / 96 | 100 / 100 / 96 | 0.2 s · 0 ms · 0 |

Run-to-run variation on this laptop is large for the mobile preset: across three "after" runs Overview scored 78, 96 and 91 and Endpoint detail 79, 83 and 88. Desktop was 100 on every run. **Target (≥ 90 performance and accessibility): met on desktop for all pages; on mobile, met for Overview and Login in the latest run, not reliably for Endpoint detail (79–88).**

### What changed (the optimisation story)

1. **Layout shift** (Endpoint detail CLS 0.305 → ≈0.05): skeletons were shorter than the content replacing them (KPI values, header metadata, charts). They now reserve the final heights.
2. **Main-thread work** (Endpoint detail TBT 1,870 → ~500 ms): the Attempts, Secret and Replay tabs, the edit sheet, Recharts and the command palette (cmdk) are code-split and load on demand.
3. **zod**: `next analyze` showed the classic `zod` barrel shipping 132 KiB compressed (89 files, including the JSON-Schema converter) to every page with a form. Forms now use `zod/mini` (28 KiB) with identical rules (unit tests unchanged and passing).
4. A role helper imported from the Applications view had pulled form code into read-only pages; it moved to `lib/roles.ts`.

What remains: on read-only routes, 171 KiB of the ~285 KiB initial JavaScript is Next.js/React itself; the remaining mobile TBT is framework hydration under 4× CPU throttling.

## Bundle analysis

`next analyze --output` + `node e2e/bundle-composition.mjs graph.jsonl <route>` (initial, non-async client JS, compressed):

| Route | Before | After |
|---|---:|---:|
| `/` Overview | 285 KiB | 285 KiB |
| `/apps`, `/apps/[appId]`, `/event-types`, `/settings/*` | 458–460 KiB | 353–355 KiB |
| `/apps/[appId]/endpoints/[epId]` | 463 KiB | 287 KiB |
| `/messages`, `/messages/[msgId]`, `/system` | 284–310 KiB | 284–310 KiB |
| `/login`, `/signup` | 409 KiB | 304 KiB |
| `/docs` (Scalar) | 333 KiB initial + lazy Scalar | unchanged |

Composition of `/system` after: next 171 KiB, app code 27–29 KiB, @tanstack/query-core 14 KiB, sonner 9, tailwind-merge 9, lucide-react 7, Radix ≈20.

Cold-cache JavaScript actually downloaded per route (`node e2e/bundle-report.mjs`, before the zod change): 394 KiB on most console routes, 524 KiB Overview (includes lazy Recharts), 542 KiB Endpoint detail, 1,747 KiB API reference (Scalar, only on `/docs`).

## Accessibility and responsiveness (Playwright + axe)

18/18 e2e tests pass. axe (WCAG 2.0/2.1 A and AA) reports **0 violations on all 13 console routes in the light theme at 1440 and 390 px and in the dark theme at 1280 px**, plus the login page; no route overflows horizontally at 1440, 768 or 390 px.
