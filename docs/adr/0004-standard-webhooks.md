# ADR-0004: Standard Webhooks signatures and rotation by dual signing

**Status:** Accepted · 2026-12-12

## Decision
Sign `{webhook-id}.{webhook-timestamp}.{body}` with HMAC-SHA256 per the Standard Webhooks spec (`v1,<base64>`). On rotation the old secret gets `expires_at = now()+24h` and every delivery carries both signatures, space-separated, until then. Receivers reject timestamps more than 5 minutes off.

## Alternatives considered
Custom header formats (no ecosystem libraries); asymmetric signatures (ed25519) are a possible v2 addition for receivers that cannot hold a shared secret.

## Consequences
Verified against the spec's test vector in Go and TypeScript. Receivers can rotate at their own pace inside the 24 h window.
