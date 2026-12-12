# Design system — "neo-industrial operations console"

Source of truth: [`apps/web/styles/tokens.css`](../apps/web/styles/tokens.css) (Tailwind v4 `@theme`), mirrored for JavaScript in `lib/tokens.ts`.

## Principles
Calm, dense, status-driven. Graphite surfaces, one electric-blue accent for primary actions, status colours reserved for status. No gradients, glass, parallax or 3D. Motion only signals state change (120–240 ms ease-out) and is disabled under `prefers-reduced-motion`.

## Tokens
| Group | Values |
|---|---|
| Type | Geist (UI), Geist Mono (IDs, payloads, timestamps); 12/13/14/16/20/24 px; tabular numerals for metrics (`.tabular`) |
| Space | 4 px grid (`--spacing: 4px`, so `p-3` = 12 px) |
| Radius | 4 / 6 / 10 px |
| Shadow | sm / md / lg |
| Motion | 120 / 180 / 240 ms, `cubic-bezier(0.2, 0, 0, 1)` |
| z-index | sticky 10, sidebar 20, overlay 40, modal 50, toast 60 |

## Colour (both themes switch from one place)
| Role | Dark | Light |
|---|---|---|
| canvas / surface / surface-2 / surface-3 | #0b0d10 / #12151a / #181c22 / #20252d | #f4f5f7 / #fff / #f8f9fa / #eef0f3 |
| text / muted / subtle | #e6e9ee / #a3abb8 / #8a93a1 | #111418 / #4b5563 / #5f6876 |
| accent (button fill, white text ≥ 5.2:1) / accent-text (links) | #2563eb / #60a5fa | #1d4ed8 / #1d4ed8 |
| success / retrying / failing / disabled / paused | #34d399 / #fbbf24 / #f87171 / #9ca3af / #38bdf8 | #047857 / #b45309 / #b91c1c / #52525b / #0369a1 |

Status meaning is fixed and **never shown by colour alone**: `StatusBadge` always renders a Lucide icon and a text label; inline links in text are underlined (axe `link-in-text-block`).

## Components (built once, reused)
`StatusBadge`, `KpiCard` (value, unit, delta vs previous 24 h, skeleton), `DataTable` (sorting, column visibility, keyset "load more", skeleton/empty/error rows, row virtualisation, stacked rows < 768 px), `JsonViewer` (text-only, collapsible, copy), `AttemptTimeline`, `Sparkline`, `ConfirmDialog` (type the resource name), `CopyField`, `EmptyState`, `ErrorState` (message + request_id + retry), charts with screen-reader summary and "view as table".

## Icons
Lucide only, 16 px, stroke 1.75 (`ICON` constant); 12 px inside badges.

## Accessibility checks
Playwright + axe (WCAG 2.0/2.1 A/AA) on 12 routes at 1440 and 390 px: 0 violations; no horizontal overflow at 1440/768/390 px. Skip link, visible focus rings, labelled inputs, keyboard-operable rows, topology and timeline.
