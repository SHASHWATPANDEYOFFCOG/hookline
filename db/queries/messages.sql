-- name: ClaimIdempotencyKey :one
-- Returns a row only when this request inserted the key. No row => key already existed.
INSERT INTO idempotency_keys (tenant_id, key, message_id, request_hash)
VALUES (@tenant_id, @key, @message_id, @request_hash)
ON CONFLICT DO NOTHING
RETURNING message_id;

-- name: GetIdempotencyKey :one
SELECT * FROM idempotency_keys WHERE tenant_id = @tenant_id AND key = @key;

-- name: InsertMessage :one
INSERT INTO messages (id, tenant_id, application_id, event_type, payload)
VALUES (@id, @tenant_id, @application_id, @event_type, @payload)
RETURNING *;

-- name: FanOutTasks :execrows
-- One task per subscribed, non-disabled endpoint of the application. Paused endpoints still
-- get tasks; the worker defers them until the endpoint is resumed.
INSERT INTO delivery_tasks (tenant_id, message_id, message_created_at, endpoint_id, traceparent)
SELECT e.tenant_id, @message_id, @message_created_at, e.id, sqlc.narg('traceparent')
FROM endpoints e
WHERE e.tenant_id = @tenant_id
  AND e.application_id = @application_id
  AND e.status <> 'disabled'
  AND (e.event_type_filter IS NULL OR @event_type::text = ANY (e.event_type_filter));

-- name: InsertSingleTask :one
INSERT INTO delivery_tasks (tenant_id, message_id, message_created_at, endpoint_id, traceparent)
VALUES (@tenant_id, @message_id, @message_created_at, @endpoint_id, sqlc.narg('traceparent'))
RETURNING *;

-- name: NotifyDeliveryReady :exec
SELECT pg_notify('delivery_ready', '');

-- name: GetMessage :one
SELECT * FROM messages WHERE tenant_id = @tenant_id AND id = @id;

-- name: CountIngestTasks :one
SELECT count(*) FROM delivery_tasks
WHERE tenant_id = @tenant_id AND message_id = @message_id AND replay_of IS NULL;

-- name: ListMessages :many
-- Keyset pagination on (created_at, id) descending; the cursor carries both.
SELECT * FROM messages
WHERE tenant_id = @tenant_id
  AND (sqlc.narg('application_id')::uuid IS NULL OR application_id = sqlc.narg('application_id')::uuid)
  AND (sqlc.narg('event_type')::text IS NULL OR event_type = sqlc.narg('event_type')::text)
  AND (sqlc.narg('after')::timestamptz IS NULL OR created_at >= sqlc.narg('after')::timestamptz)
  AND (sqlc.narg('before')::timestamptz IS NULL OR created_at < sqlc.narg('before')::timestamptz)
  AND (sqlc.narg('cursor_ts')::timestamptz IS NULL
       OR (created_at, id) < (sqlc.narg('cursor_ts')::timestamptz, sqlc.narg('cursor_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @lim;

-- name: ListTasksForMessage :many
SELECT t.*, e.url AS endpoint_url, e.application_id, e.status AS endpoint_status
FROM delivery_tasks t JOIN endpoints e ON e.id = t.endpoint_id
WHERE t.tenant_id = @tenant_id AND t.message_id = @message_id
ORDER BY t.id;

-- name: ListAttemptsForMessage :many
SELECT a.*
FROM delivery_attempts a JOIN delivery_tasks t ON t.id = a.task_id
WHERE a.tenant_id = @tenant_id AND t.tenant_id = @tenant_id AND t.message_id = @message_id
  AND a.started_at >= @message_created_at
ORDER BY a.started_at, a.id;

-- name: ListAttemptsForEndpoint :many
SELECT a.*, t.message_id
FROM delivery_attempts a JOIN delivery_tasks t ON t.id = a.task_id
WHERE a.tenant_id = @tenant_id AND a.endpoint_id = @endpoint_id
  AND (sqlc.narg('outcome')::attempt_outcome IS NULL OR a.outcome = sqlc.narg('outcome')::attempt_outcome)
  AND (sqlc.narg('cursor_ts')::timestamptz IS NULL
       OR (a.started_at, a.id) < (sqlc.narg('cursor_ts')::timestamptz, sqlc.narg('cursor_id')::uuid))
ORDER BY a.started_at DESC, a.id DESC
LIMIT @lim;

-- name: InsertAudit :exec
INSERT INTO audit_log (tenant_id, actor_type, actor_id, action, target_type, target_id, metadata)
VALUES (@tenant_id, @actor_type, sqlc.narg('actor_id'), @action, sqlc.narg('target_type'), sqlc.narg('target_id'), @metadata);

-- name: ListAudit :many
SELECT a.*, u.email AS actor_email
FROM audit_log a LEFT JOIN users u ON a.actor_type = 'user' AND u.id = a.actor_id
WHERE a.tenant_id = @tenant_id
  AND (sqlc.narg('cursor')::uuid IS NULL OR a.id < sqlc.narg('cursor')::uuid)
  AND (sqlc.narg('target_id')::uuid IS NULL OR a.target_id = sqlc.narg('target_id')::uuid)
ORDER BY a.id DESC
LIMIT @lim;

-- name: CreateReplayJob :one
INSERT INTO replay_jobs (tenant_id, endpoint_id, requested_by, since, until, statuses)
VALUES (@tenant_id, @endpoint_id, sqlc.narg('requested_by'), @since, @until, @statuses)
RETURNING *;

-- name: GetReplayJob :one
SELECT * FROM replay_jobs WHERE tenant_id = @tenant_id AND id = @id;

-- name: CountReplayCandidates :one
SELECT count(*) FROM delivery_tasks
WHERE tenant_id = @tenant_id AND endpoint_id = @endpoint_id
  AND status = ANY (@statuses::task_status[])
  AND created_at >= @since AND created_at < @until;
