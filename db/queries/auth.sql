-- name: CreateTenant :one
INSERT INTO tenants (name) VALUES (@name) RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants WHERE id = @id;

-- name: CreateUser :one
INSERT INTO users (email, password_hash) VALUES (@email, @password_hash) RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = @email;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = @id;

-- name: CreateMembership :exec
INSERT INTO memberships (tenant_id, user_id, role) VALUES (@tenant_id, @user_id, @role);

-- name: GetMembershipRole :one
SELECT role FROM memberships WHERE tenant_id = @tenant_id AND user_id = @user_id;

-- name: ListMembershipsForUser :many
SELECT m.tenant_id, t.name AS tenant_name, m.role
FROM memberships m JOIN tenants t ON t.id = m.tenant_id
WHERE m.user_id = @user_id
ORDER BY m.created_at, m.tenant_id;

-- name: ListMembers :many
SELECT m.user_id, u.email, m.role, m.created_at
FROM memberships m JOIN users u ON u.id = m.user_id
WHERE m.tenant_id = @tenant_id
ORDER BY m.created_at, m.user_id;

-- name: UpdateMemberRole :execrows
UPDATE memberships SET role = @role WHERE tenant_id = @tenant_id AND user_id = @user_id;

-- name: DeleteMember :execrows
DELETE FROM memberships WHERE tenant_id = @tenant_id AND user_id = @user_id;

-- name: CountOwners :one
SELECT count(*) FROM memberships WHERE tenant_id = @tenant_id AND role = 'owner';

-- name: InsertRefreshToken :one
INSERT INTO refresh_tokens (user_id, tenant_id, token_hash, family_id, expires_at)
VALUES (@user_id, @tenant_id, @token_hash, @family_id, @expires_at)
RETURNING *;

-- name: GetRefreshTokenForUpdate :one
SELECT * FROM refresh_tokens WHERE token_hash = @token_hash FOR UPDATE;

-- name: RevokeRefreshToken :exec
UPDATE refresh_tokens SET revoked_at = now() WHERE id = @id AND revoked_at IS NULL;

-- name: RevokeRefreshFamily :execrows
UPDATE refresh_tokens SET revoked_at = now() WHERE family_id = @family_id AND revoked_at IS NULL;

-- name: CreateAPIKey :one
INSERT INTO api_keys (tenant_id, name, prefix, key_hash, scopes)
VALUES (@tenant_id, @name, @prefix, @key_hash, @scopes)
RETURNING *;

-- name: ListAPIKeys :many
SELECT * FROM api_keys WHERE tenant_id = @tenant_id ORDER BY id DESC;

-- name: GetAPIKeyByPrefix :one
SELECT * FROM api_keys WHERE prefix = @prefix;

-- name: RevokeAPIKey :execrows
UPDATE api_keys SET revoked_at = now()
WHERE tenant_id = @tenant_id AND id = @id AND revoked_at IS NULL;

-- name: TouchAPIKey :exec
UPDATE api_keys SET last_used_at = now()
WHERE id = @id AND (last_used_at IS NULL OR last_used_at < now() - interval '1 minute');
