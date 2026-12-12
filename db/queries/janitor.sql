-- name: EnsurePartitions :one
SELECT hookline_ensure_partitions(to_regclass(@parent::text), @start_month::date, @months::int)::int AS created;

-- name: DropPartitionsBefore :many
SELECT hookline_drop_partitions_before(to_regclass(@parent::text), @cutoff::timestamptz)::text AS dropped;

-- name: DeleteOldIdempotencyKeys :execrows
DELETE FROM idempotency_keys WHERE created_at < @cutoff;

-- name: DeleteFinishedTasksBefore :execrows
DELETE FROM delivery_tasks
WHERE id IN (
  SELECT dt.id FROM delivery_tasks dt
  WHERE dt.status IN ('succeeded','dead','cancelled') AND dt.created_at < @cutoff
  LIMIT 5000
);

-- name: MarkFailingEndpoints :many
-- Same rule as the breaker: >= 10 attempts in the last 60 s with >= 50% failures.
UPDATE endpoints e SET failing_since = now(), updated_at = now()
FROM (
  SELECT endpoint_id
  FROM delivery_attempts
  WHERE started_at > now() - interval '60 seconds'
  GROUP BY endpoint_id
  HAVING count(*) >= 10 AND count(*) FILTER (WHERE outcome <> 'success') * 2 >= count(*)
) f
WHERE e.id = f.endpoint_id AND e.failing_since IS NULL AND e.status = 'active'
RETURNING e.id, e.tenant_id;

-- name: ClearRecoveredEndpoints :execrows
UPDATE endpoints e SET failing_since = NULL, updated_at = now()
WHERE e.failing_since IS NOT NULL
  AND EXISTS (
    SELECT 1 FROM delivery_attempts a
    WHERE a.endpoint_id = e.id AND a.outcome = 'success' AND a.started_at > e.failing_since
  );

-- name: AutoDisableEndpoints :many
UPDATE endpoints e
SET status = 'disabled', disabled_reason = @reason, updated_at = now()
WHERE e.status = 'active' AND e.failing_since IS NOT NULL
  AND e.failing_since < now() - make_interval(secs => @threshold_seconds::int)
  AND NOT EXISTS (
    SELECT 1 FROM delivery_attempts a
    WHERE a.endpoint_id = e.id AND a.outcome = 'success' AND a.started_at > e.failing_since
  )
RETURNING e.id, e.tenant_id, e.failing_since;

-- name: NextReplayJob :one
SELECT * FROM replay_jobs
WHERE state IN ('queued','running')
ORDER BY created_at
LIMIT 1
FOR UPDATE SKIP LOCKED;

-- name: StartReplayJob :exec
UPDATE replay_jobs SET state = 'running', started_at = coalesce(started_at, now()) WHERE id = @id;

-- name: ReplayChunk :one
-- Copies up to @chunk matching tasks after the resume cursor. Tasks created after the job was
-- requested (including the copies this job makes) are excluded so a job always terminates.
WITH src AS (
  SELECT t.id, t.tenant_id, t.message_id, t.message_created_at, t.endpoint_id
  FROM delivery_tasks t
  WHERE t.tenant_id = @tenant_id AND t.endpoint_id = @endpoint_id
    AND t.status = ANY (@statuses::task_status[])
    AND t.created_at >= @since AND t.created_at < LEAST(@until::timestamptz, @job_created_at::timestamptz)
    AND (sqlc.narg('after_id')::uuid IS NULL OR t.id > sqlc.narg('after_id')::uuid)
  ORDER BY t.id
  LIMIT @chunk
), ins AS (
  INSERT INTO delivery_tasks (tenant_id, message_id, message_created_at, endpoint_id, replay_of)
  SELECT tenant_id, message_id, message_created_at, endpoint_id, id FROM src
  RETURNING 1
)
SELECT (SELECT count(*) FROM ins)::int AS inserted,
       coalesce((SELECT id FROM src ORDER BY id DESC LIMIT 1), '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS last_id;

-- name: AdvanceReplayJob :exec
UPDATE replay_jobs
SET tasks_created = tasks_created + @inserted, last_task_id = coalesce(sqlc.narg('last_id'), last_task_id)
WHERE id = @id;

-- name: FinishReplayJob :exec
UPDATE replay_jobs SET state = @state, error = sqlc.narg('error'), finished_at = now() WHERE id = @id;
