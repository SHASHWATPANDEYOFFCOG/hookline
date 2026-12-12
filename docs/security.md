# Security

Threat model (STRIDE) for Hookline, the controls that exist, the tests that prove them, and the gaps that remain.

| STRIDE | Threat | Control | Evidence |
|---|---|---|---|
| **S**poofing | Forged webhooks to customers | Standard Webhooks HMAC-SHA256, 5 min timestamp tolerance, SDKs with constant-time compare | Spec vector tests (Go, TS); chaos receiver verifies every e2e delivery |
| S | Stolen session | 15 min HS256 JWT (alg pinned), refresh token in `HttpOnly; SameSite=Strict` cookie scoped to `/v1/auth`, rotation with family revocation on reuse, access token only in memory | `TestAuthFlowAndRefreshReuse`, JWT unit tests (alg=none, wrong key, expiry) |
| S | Credential stuffing | argon2id (m=19 MiB, t=2), per-IP and per-email login buckets, timing-equalised unknown emails | auth unit tests; throttle in handlers |
| **T**ampering | Cross-tenant writes | `tenant_id` always from the principal; tenant-aware composite FK | `TestCrossTenantIsolation` (14 reads/writes → 404) |
| T | Stale worker overwrites result | Guarded writes on `lease_owner` | `TestLeaseExpiryAndGuardedWrites` |
| T | SQL injection | sqlc parameterised queries only; dynamic identifiers only from code (partition helpers) | code review; no string-built SQL with input |
| **R**epudiation | "Who revealed / rotated the secret?" | `audit_log` written in the same transaction as the change (keys, members, apps, endpoints, secret reveal/rotate, replay, breaker, auto-disable) | `TestRBACAndMembers`, `TestEndpointSecretsAndSSRF` |
| **I**nformation disclosure | SSRF to metadata/internal services | Scheme/port allow-list, URL check at create **and** dial-time `Control` on the resolved IP (defeats DNS rebinding), no redirects, no env proxy, IPv4-mapped IPv6 and NAT64 unmapped | `ssrf` unit tests (every range), integration (8 bad URLs rejected) |
| I | Leaked endpoint secrets | AES-256-GCM envelope (per-secret DEK wrapped by versioned master key, AAD = endpoint id); reveal is admin-only and audited | `crypto` tests (tamper, AAD swap, key versions); DB has no plaintext |
| I | Leaked API keys | Only SHA-256 stored; shown once; `hl_live_` prefix for scanners; revocable | `TestAPIKeys` asserts `key_hash = sha256(key)` |
| I | Internals in errors | Unknown errors become generic 500 problems with `request_id` | `TestUnknownErrorsAreHidden` |
| I | Bulk data exfiltration via export | Export requires admin (or an API key with `messages:read`), streams at most 100,000 rows, and is audited with its filters before the first byte | `TestMessageExport` (scopes, tenant isolation, audit) |
| I | XSS in console | React escaping; payloads rendered as text nodes; CSP `default-src 'self'`, `connect-src 'self'`, `frame-ancestors 'none'` | JsonViewer test renders `<img onerror>` as text |
| **D**enial of service | Retry storms on a recovering receiver | Full-jitter backoff, per-endpoint token bucket, circuit breaker with single probe, bulk deferral | retry distribution tests; breaker integration test |
| D | One endpoint starves others | Per-endpoint in-flight cap | `TestFailureIsolation` |
| D | Oversized input | 256 KB publish cap (413), 64 KB other bodies, 2 KB response read, strict JSON | handler tests |
| **E**levation of privilege | Viewer performs writes; removed member keeps access | One RBAC policy function; role read per request (no role in JWT) | RBAC matrix unit test; demotion/removal integration test |
| E | CSRF on cookie endpoints | SameSite=Strict + double-submit `X-CSRF-Token` on refresh/logout; all other endpoints use bearer tokens | refresh without header → 403 |
| Supply chain | Vulnerable dependencies | govulncheck (clean on 2026-12-12), `pnpm audit`, Dependabot, gitleaks, Trivy in CI, distroless non-root images | govulncheck output in PROGRESS.md |

## Known gaps (honest list)

1. **CSP allows `'unsafe-inline'` scripts.** Next.js inline bootstrap needs per-request nonces, which would make every page dynamic. Mitigation: no third-party origins, React escaping, no `dangerouslySetInnerHTML` except the static theme script.
2. **No email verification or invitations by email.** Members must already have an account.
3. **JWT signing key rotation** requires a deploy (all sessions re-login); a `kid`-based key set is designed, not built.
4. **Master key rotation** is supported for new secrets (versioned keys) but there is no background re-wrap job yet.
5. **Rate limiting without Redis** is per process (documented fail-safe, ADR-0005).
6. **No WAF / bot protection** on signup beyond per-IP buckets.
7. Real Redis 8, Docker image scanning and CI security jobs have not run yet (environment blocker, see PROGRESS.md).
