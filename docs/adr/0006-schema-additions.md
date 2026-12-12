# ADR-0006: Additive changes to the specified schema

**Status:** Accepted · 2026-12-12

| Change | Why |
|---|---|
| `refresh_tokens.tenant_id` | Refresh must mint an access token for a tenant without trusting a tenant id from the client. |
| `endpoint_secrets.wrapped_dek` | True envelope encryption stores the per-secret data key wrapped by the master key (`key_version`). |
| `delivery_tasks.traceparent` | The spec requires trace context propagated through the task row. |
| `delivery_attempts.request_headers` | The attempt detail view shows the signature headers that were sent. |
| `applications UNIQUE (tenant_id, id)` + composite FK from `endpoints` | The database itself guarantees an endpoint never points at another tenant's application. |
| `replay_jobs.last_task_id`, `error` | Resume cursor for chunked replay; failure reason. |
| `messages_tenant_idx` | Tenant-wide message search (`GET /v1/messages`). |
| Partition helper functions | Idempotent monthly partition creation and retention drops. |

All changes are additive; the spec's tables, columns and indexes are present as written.
