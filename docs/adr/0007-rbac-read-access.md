# ADR-0007: Viewers can read configuration; API keys use scopes

**Status:** Accepted · 2026-12-12

## Context
The spec lists `GET /v1/apps` and `GET /v1/event-types` as developer-only while giving viewers stats, messages and attempts. A viewer could then see a message but not the application it belongs to.

## Decision
All reads are viewer-level; writes stay developer; keys and secrets admin; membership owner. API keys are authorised by scopes (`messages:write`, `messages:read`, `config:read`, `config:write`) and can never call dashboard-only routes (members, keys, audit, `/me`). The role is read from `memberships` on every request, so demotion and removal take effect immediately.

## Consequences
Policy is one function (`tenancy.Principal.Allows`) covered by a matrix unit test and integration tests.
