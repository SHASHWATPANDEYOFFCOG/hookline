# ADR-0002: At-least-once delivery with a stable webhook-id

**Status:** Accepted · 2026-12-12

## Context
Over HTTP the sender cannot know whether a receiver processed a request when the connection drops after the receiver's commit but before its response arrives. "Exactly once" across two systems without a shared transaction is impossible.

## Decision
Guarantee at-least-once delivery. Every attempt for a message (retries, lease recoveries and replays) carries the same `webhook-id` (`msg_<message uuid>`). Receivers deduplicate on it. This is documented in the API reference and both verification SDKs.

## Alternatives considered
- **At-most-once:** simpler, loses events on any failure; unacceptable for payments.
- **Exactly-once claims:** would require receivers to take part in a two-phase protocol.

## Consequences
- The kill -9 test shows zero lost messages and occasional duplicates (0-2 per run), which is the expected trade-off.
- Receivers must store processed webhook-ids for at least the retry horizon (RETRY_CAP × attempts).
