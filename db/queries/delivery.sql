-- name: ClaimTasks :many
-- SKIP LOCKED gives each worker a disjoint batch; the statement commits immediately so no
-- row lock is held during the HTTP call. The lease is the only claim that outlives it.
WITH due AS (
  SELECT id FROM delivery_tasks
  WHERE status = 'pending' AND next_attempt_at <= now()
  ORDER BY next_attempt_at
  LIMIT @batch
  FOR UPDATE SKIP LOCKED
)
UPDATE delivery_tasks t
SET status = 'in_flight', lease_owner = @owner,
    lease_expires_at = now() + make_interval(secs => @lease_seconds::int), updated_at = now()
FROM due WHERE t.id = due.id
RETURNING t.*;

-- name: LoadTaskContexts :many
SELECT t.id AS task_id, m.id AS message_id, m.event_type, m.payload, m.created_at AS message_created_at,
       e.id AS endpoint_id, e.url, e.status AS endpoint_status, e.rate_limit_per_sec, e.tenant_id
FROM delivery_tasks t
JOIN messages m ON m.id = t.message_id AND m.created_at = t.message_created_at
JOIN endpoints e ON e.id = t.endpoint_id
WHERE t.id = ANY (@task_ids::uuid[]);

-- name: CompleteTask :execrows
-- Guarded write (fencing): only the current lease owner may record a result.
UPDATE delivery_tasks
SET status = @status, attempt_count = attempt_count + 1,
    next_attempt_at = @next_attempt_at,
    last_outcome = @last_outcome, last_status_code = sqlc.narg('last_status_code'),
    lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
WHERE id = @id AND lease_owner = @owner AND status = 'in_flight';

-- name: DeferTask :execrows
-- Rate limited, breaker open or endpoint paused: give the task back without counting an attempt.
UPDATE delivery_tasks
SET status = 'pending', next_attempt_at = @next_attempt_at,
    lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
WHERE id = @id AND lease_owner = @owner AND status = 'in_flight';

-- name: CancelTask :execrows
UPDATE delivery_tasks
SET status = 'cancelled', lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
WHERE id = @id AND lease_owner = @owner AND status = 'in_flight';

-- name: InsertAttempt :exec
INSERT INTO delivery_attempts (task_id, tenant_id, endpoint_id, attempt_no, started_at, duration_ms,
  outcome, status_code, response_snippet, error_detail, request_headers)
VALUES (@task_id, @tenant_id, @endpoint_id, @attempt_no, @started_at, @duration_ms,
  @outcome, sqlc.narg('status_code'), sqlc.narg('response_snippet'), sqlc.narg('error_detail'), sqlc.narg('request_headers'));

-- name: ReleaseLeases :execrows
UPDATE delivery_tasks
SET status = 'pending', lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
WHERE lease_owner = @owner AND status = 'in_flight';

-- name: DisableEndpointGone :execrows
UPDATE endpoints SET status = 'disabled', disabled_reason = @reason, updated_at = now()
WHERE id = @id AND status <> 'disabled';

-- name: GetEndpointForDelivery :one
SELECT id, tenant_id, status FROM endpoints WHERE id = @id;

-- name: RecoverExpiredLeases :execrows
UPDATE delivery_tasks
SET status = 'pending', lease_owner = NULL, lease_expires_at = NULL, updated_at = now()
WHERE status = 'in_flight' AND lease_expires_at < now();

-- name: CountPendingTasks :one
SELECT count(*) FROM delivery_tasks WHERE status = 'pending';

-- name: DeferEndpointTasks :execrows
-- Bulk deferral when an endpoint's breaker is open or it is paused: every pending task of
-- that endpoint due before @until moves past it (spread by jitter), so the claimer stops
-- picking them up one by one and healthy endpoints keep the worker's full capacity.
UPDATE delivery_tasks
SET next_attempt_at = sqlc.arg(until)::timestamptz + make_interval(0, 0, 0, 0, 0, 0, random() * sqlc.arg(jitter_seconds)::float8), updated_at = now()
WHERE endpoint_id = sqlc.arg(endpoint_id) AND status = 'pending' AND next_attempt_at < sqlc.arg(until)::timestamptz;
