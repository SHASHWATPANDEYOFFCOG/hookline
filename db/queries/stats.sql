-- name: EndpointStats :one
SELECT count(*)::bigint AS attempts,
       count(*) FILTER (WHERE outcome = 'success')::bigint AS successes,
       coalesce(percentile_cont(0.5)  WITHIN GROUP (ORDER BY duration_ms), 0)::float8 AS p50_ms,
       coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms), 0)::float8 AS p95_ms,
       coalesce(percentile_cont(0.99) WITHIN GROUP (ORDER BY duration_ms), 0)::float8 AS p99_ms
FROM delivery_attempts
WHERE tenant_id = @tenant_id AND endpoint_id = @endpoint_id AND started_at >= @since;

-- name: EndpointTimeseries :many
SELECT date_bin(make_interval(secs => @bucket_seconds::int), started_at, '2000-01-01'::timestamptz)::timestamptz AS bucket,
       count(*)::bigint AS attempts,
       count(*) FILTER (WHERE outcome = 'success')::bigint AS successes,
       coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms), 0)::float8 AS p95_ms
FROM delivery_attempts
WHERE tenant_id = @tenant_id AND endpoint_id = @endpoint_id AND started_at >= @since
GROUP BY 1 ORDER BY 1;

-- name: EndpointTaskCounts :one
SELECT count(*) FILTER (WHERE status = 'pending')::bigint AS pending,
       count(*) FILTER (WHERE status = 'in_flight')::bigint AS in_flight,
       count(*) FILTER (WHERE status = 'dead')::bigint AS dead
FROM delivery_tasks WHERE endpoint_id = @endpoint_id AND tenant_id = @tenant_id;

-- name: TenantOverview :one
SELECT
  (SELECT count(*) FROM messages m WHERE m.tenant_id = @tenant_id AND m.created_at >= @since AND m.created_at < @until)::bigint AS messages,
  (SELECT count(*) FROM delivery_attempts a WHERE a.tenant_id = @tenant_id AND a.started_at >= @since AND a.started_at < @until)::bigint AS attempts,
  (SELECT count(*) FROM delivery_attempts a WHERE a.tenant_id = @tenant_id AND a.started_at >= @since AND a.started_at < @until AND a.outcome = 'success')::bigint AS successes,
  (SELECT coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY extract(epoch FROM a.started_at - t.message_created_at) * 1000), 0)
     FROM delivery_attempts a JOIN delivery_tasks t ON t.id = a.task_id
     WHERE a.tenant_id = @tenant_id AND a.attempt_no = 1 AND t.replay_of IS NULL
       AND a.started_at >= @since AND a.started_at < @until)::float8 AS lag_p95_ms;

-- name: TenantPendingTasks :one
SELECT count(*)::bigint FROM delivery_tasks WHERE tenant_id = @tenant_id AND status IN ('pending','in_flight');

-- name: OutcomeTimeseries :many
SELECT date_bin(make_interval(secs => @bucket_seconds::int), started_at, '2000-01-01'::timestamptz)::timestamptz AS bucket,
       outcome, count(*)::bigint AS n
FROM delivery_attempts
WHERE tenant_id = @tenant_id AND started_at >= @since
GROUP BY 1, 2 ORDER BY 1, 2;

-- name: NeedsAttention :many
SELECT e.id, e.application_id, a.name AS application_name, e.url, e.status, e.disabled_reason, e.failing_since, e.updated_at
FROM endpoints e JOIN applications a ON a.id = e.application_id
WHERE e.tenant_id = @tenant_id AND (e.status <> 'active' OR e.failing_since IS NOT NULL)
ORDER BY (e.status = 'disabled') DESC, e.failing_since NULLS LAST, e.updated_at DESC
LIMIT 50;

-- name: ListTenantEndpointIDs :many
SELECT e.id, e.application_id, e.url FROM endpoints e WHERE e.tenant_id = @tenant_id ORDER BY e.id LIMIT 500;

-- name: EndpointAnalytics :many
-- Per-endpoint health for the analytics page, worst first.
SELECT e.id, e.application_id, a.name AS application_name, e.url, e.status,
       coalesce(s.attempts, 0)::bigint AS attempts,
       coalesce(s.successes, 0)::bigint AS successes,
       coalesce(s.p95_ms, 0)::float8 AS p95_ms,
       (SELECT count(*) FROM delivery_tasks t WHERE t.tenant_id = e.tenant_id AND t.endpoint_id = e.id AND t.status = 'dead')::bigint AS dead
FROM endpoints e
JOIN applications a ON a.id = e.application_id
LEFT JOIN LATERAL (
  SELECT count(*) AS attempts, count(*) FILTER (WHERE da.outcome = 'success') AS successes,
         percentile_cont(0.95) WITHIN GROUP (ORDER BY da.duration_ms) AS p95_ms
  FROM delivery_attempts da
  WHERE da.tenant_id = e.tenant_id AND da.endpoint_id = e.id AND da.started_at >= @since
) s ON true
WHERE e.tenant_id = @tenant_id
ORDER BY coalesce(s.attempts, 0) - coalesce(s.successes, 0) DESC, coalesce(s.attempts, 0) DESC, e.id
LIMIT 200;

-- name: TenantLatency :one
SELECT coalesce(percentile_cont(0.5)  WITHIN GROUP (ORDER BY duration_ms), 0)::float8 AS p50_ms,
       coalesce(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ms), 0)::float8 AS p95_ms,
       coalesce(percentile_cont(0.99) WITHIN GROUP (ORDER BY duration_ms), 0)::float8 AS p99_ms,
       count(*)::bigint AS attempts,
       count(*) FILTER (WHERE outcome = 'success')::bigint AS successes
FROM delivery_attempts
WHERE tenant_id = @tenant_id AND started_at >= @since;

-- name: ListIncidents :many
-- Delivery incidents recorded by workers and the janitor (system actor) for this tenant.
SELECT l.id, l.action, l.target_id, l.metadata, l.created_at,
       coalesce(e.url, '')::text AS endpoint_url,
       coalesce(e.application_id, '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS application_id
FROM audit_log l
LEFT JOIN endpoints e ON e.id = l.target_id AND e.tenant_id = l.tenant_id
WHERE l.tenant_id = @tenant_id
  AND l.action IN ('breaker.opened', 'breaker.reopened', 'breaker.closed', 'endpoint.failing', 'endpoint.auto_disabled', 'endpoint.disabled_gone')
  AND (sqlc.narg('cursor')::uuid IS NULL OR l.id < sqlc.narg('cursor')::uuid)
ORDER BY l.id DESC
LIMIT @lim;
