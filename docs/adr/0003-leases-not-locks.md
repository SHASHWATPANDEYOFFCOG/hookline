# ADR-0003: Leases with a visibility timeout, never a transaction across an HTTP call

**Status:** Accepted · 2026-12-12

## Context
A delivery can take up to 15 s. Holding a row lock (an open transaction) for that long pins connections, blocks vacuum and, if the worker hangs, blocks the task forever.

## Decision
The claim statement sets `status='in_flight', lease_owner, lease_expires_at = now()+60s` and commits immediately. Results are written with a guarded update `WHERE id=$1 AND lease_owner=$me AND status='in_flight'`; zero rows changed means the lease was lost and the result (including its attempt row) is discarded. The janitor returns expired leases to `pending`.

## Alternatives considered
- `SELECT … FOR UPDATE` held during the call: simple, but one stuck HTTP call holds a connection and a lock.
- Advisory locks per task: same connection-pinning problem.

## Consequences
- A crashed worker's tasks are redelivered after at most LEASE_SECONDS (tested with kill -9).
- Guarded writes are a lightweight fencing mechanism (tested: a stale owner's write changes 0 rows).
