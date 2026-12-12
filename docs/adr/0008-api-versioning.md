# ADR-0008: API versioning and the contract as the source of truth

**Status:** Accepted · 2026-12-12

## Decision
Breaking changes go to `/v2`; additive fields and new endpoints may appear in `/v1`. `docs/api/openapi.yaml` is hand-written and enforced by kin-openapi contract tests that validate every response the integration suite receives; the run fails if any documented operation is not exercised. Resource schemas use `additionalProperties: false` so undocumented fields fail CI. IDs are plain UUIDv7 in the API; the delivery header uses `msg_<uuid>`.

## Consequences
A mutation check (adding a fake required field) is caught immediately. Clients may rely on documented fields only.
