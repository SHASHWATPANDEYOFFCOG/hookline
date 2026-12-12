-- name: CreateApp :one
INSERT INTO applications (tenant_id, name, external_uid)
VALUES (@tenant_id, @name, sqlc.narg('external_uid'))
RETURNING *;

-- name: GetApp :one
SELECT * FROM applications WHERE tenant_id = @tenant_id AND id = @id;

-- name: UpdateApp :one
UPDATE applications
SET name = coalesce(sqlc.narg('name'), name),
    external_uid = coalesce(sqlc.narg('external_uid'), external_uid)
WHERE tenant_id = @tenant_id AND id = @id
RETURNING *;

-- name: DeleteApp :execrows
DELETE FROM applications WHERE tenant_id = @tenant_id AND id = @id;

-- name: ListAppsWithStats :many
SELECT a.id, a.name, a.external_uid, a.created_at,
  (SELECT count(*) FROM endpoints e WHERE e.tenant_id = a.tenant_id AND e.application_id = a.id)::bigint AS endpoint_count,
  coalesce(lm.last_message_at, 'epoch'::timestamptz)::timestamptz AS last_message_at,
  s.attempts_24h::bigint AS attempts_24h,
  s.successes_24h::bigint AS successes_24h
FROM applications a
LEFT JOIN LATERAL (
  SELECT m.created_at AS last_message_at FROM messages m
  WHERE m.tenant_id = a.tenant_id AND m.application_id = a.id
  ORDER BY m.created_at DESC LIMIT 1
) lm ON true
LEFT JOIN LATERAL (
  SELECT count(*) AS attempts_24h, count(*) FILTER (WHERE da.outcome = 'success') AS successes_24h
  FROM delivery_attempts da JOIN endpoints e ON e.id = da.endpoint_id
  WHERE da.tenant_id = a.tenant_id AND e.application_id = a.id
    AND da.started_at > now() - interval '24 hours'
) s ON true
WHERE a.tenant_id = @tenant_id
  AND (sqlc.narg('cursor')::uuid IS NULL OR a.id < sqlc.narg('cursor')::uuid)
  AND (sqlc.narg('search')::text IS NULL OR a.name ILIKE '%' || sqlc.narg('search')::text || '%')
ORDER BY a.id DESC
LIMIT @lim;

-- name: CreateEventType :one
INSERT INTO event_types (tenant_id, name, description)
VALUES (@tenant_id, @name, sqlc.narg('description'))
RETURNING *;

-- name: ListEventTypes :many
SELECT * FROM event_types WHERE tenant_id = @tenant_id ORDER BY name;

-- name: EventTypeExists :one
SELECT EXISTS (
  SELECT 1 FROM event_types
  WHERE tenant_id = @tenant_id AND name = @name AND archived_at IS NULL
);

-- name: SetEventTypeArchived :one
UPDATE event_types
SET archived_at = CASE WHEN @archived::bool THEN coalesce(archived_at, now()) ELSE NULL END
WHERE tenant_id = @tenant_id AND id = @id
RETURNING *;

-- name: CreateEndpoint :one
INSERT INTO endpoints (tenant_id, application_id, url, description, event_type_filter, rate_limit_per_sec)
VALUES (@tenant_id, @application_id, @url, sqlc.narg('description'), sqlc.narg('event_type_filter'), @rate_limit_per_sec)
RETURNING *;

-- name: ListEndpoints :many
SELECT * FROM endpoints
WHERE tenant_id = @tenant_id AND application_id = @application_id
ORDER BY id;

-- name: GetEndpoint :one
SELECT * FROM endpoints WHERE tenant_id = @tenant_id AND application_id = @application_id AND id = @id;

-- name: GetEndpointByID :one
SELECT * FROM endpoints WHERE tenant_id = @tenant_id AND id = @id;

-- name: UpdateEndpoint :one
UPDATE endpoints
SET url = coalesce(sqlc.narg('url'), url),
    description = coalesce(sqlc.narg('description'), description),
    event_type_filter = CASE WHEN @set_filter::bool THEN sqlc.narg('event_type_filter')::text[] ELSE event_type_filter END,
    rate_limit_per_sec = coalesce(sqlc.narg('rate_limit_per_sec'), rate_limit_per_sec),
    updated_at = now()
WHERE tenant_id = @tenant_id AND application_id = @application_id AND id = @id
RETURNING *;

-- name: DeleteEndpoint :execrows
DELETE FROM endpoints WHERE tenant_id = @tenant_id AND application_id = @application_id AND id = @id;

-- name: SetEndpointStatus :one
UPDATE endpoints
SET status = @status::endpoint_status, disabled_reason = sqlc.narg('disabled_reason'),
    failing_since = CASE WHEN @status::endpoint_status = 'active' THEN NULL ELSE failing_since END,
    updated_at = now()
WHERE tenant_id = @tenant_id AND id = @id
RETURNING *;

-- name: InsertEndpointSecret :one
INSERT INTO endpoint_secrets (endpoint_id, ciphertext, nonce, wrapped_dek, key_version)
VALUES (@endpoint_id, @ciphertext, @nonce, @wrapped_dek, @key_version)
RETURNING *;

-- name: ListActiveSecrets :many
-- Newest first. The current secret has expires_at NULL; rotated ones stay valid until expiry.
SELECT * FROM endpoint_secrets
WHERE endpoint_id = @endpoint_id AND (expires_at IS NULL OR expires_at > now())
ORDER BY created_at DESC, id DESC;

-- name: ExpireCurrentSecrets :exec
UPDATE endpoint_secrets SET expires_at = @expires_at
WHERE endpoint_id = @endpoint_id AND expires_at IS NULL;
