# ADR-0001: PostgreSQL is the work queue (not Kafka)

**Status:** Accepted · 2026-12-12

## Context
Every published event must create one delivery task per subscribed endpoint, and each task has its own retry schedule (`next_attempt_at`), lease and history. Writing the event to a database and the tasks to a broker is a dual write: a crash between the two loses deliveries or creates orphans.

## Decision
Store messages and `delivery_tasks` in PostgreSQL and use the table as the queue. Ingest inserts the message and all tasks in one transaction; workers claim due rows with `FOR UPDATE SKIP LOCKED` using a partial index `(next_attempt_at) WHERE status = 'pending'`.

## Alternatives considered
- **Kafka / RabbitMQ:** high throughput, but per-message delayed retries need delay topics or plugins, per-endpoint state lives elsewhere, and the outbox problem returns.
- **SQS:** managed, but visibility-timeout retries cap at 12 h and the console still needs a queryable store.

## Consequences
- No dual write; the queue is inspectable with SQL; one fewer system to operate.
- Measured: claim of 100 due tasks among 2 M rows takes 4.0 ms with the partial index (docs/benchmarks).
- Limits: claim contention and WAL volume on `delivery_tasks` updates grow with throughput. Move dispatch to Kafka (partitioned by endpoint, delay topics for retries) when sustained load exceeds what one primary can absorb (docs/scaling.md).
