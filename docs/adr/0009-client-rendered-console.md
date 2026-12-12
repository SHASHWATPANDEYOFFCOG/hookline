# ADR-0009: The console renders authenticated views in the browser

**Status:** Accepted · 2026-12-12

## Context
The spec suggests server components fetch initial data. The access token is deliberately kept in memory (not in a cookie or localStorage) so XSS cannot steal a long-lived credential; the refresh token is an HttpOnly cookie scoped to `/v1/auth`.

## Decision
Server components render the static shells (prerendered with Cache Components); the authenticated shell calls `use(browser())` inside `<Suspense>` and all data is fetched client-side with TanStack Query (10 s refresh on live views). The API is proxied on the same origin so cookies stay first-party and `SameSite=Strict`.

## Alternatives considered
Server-side fetching would need the access token in a cookie readable by the Next server, or a BFF session layer; both add a second credential surface.

## Consequences
Skeleton states on first load instead of server-rendered data; no token ever reaches the Next server.
