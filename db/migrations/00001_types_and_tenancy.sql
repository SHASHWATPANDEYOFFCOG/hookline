-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

CREATE TYPE member_role     AS ENUM ('owner','admin','developer','viewer');
CREATE TYPE endpoint_status AS ENUM ('active','paused','disabled');
CREATE TYPE task_status     AS ENUM ('pending','in_flight','succeeded','dead','cancelled');
CREATE TYPE attempt_outcome AS ENUM ('success','http_4xx','http_5xx','timeout',
  'connection_error','dns_error','tls_error','ssrf_blocked');

CREATE TABLE tenants (
  id         uuid PRIMARY KEY DEFAULT uuidv7(),
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE users (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  email         citext UNIQUE NOT NULL,
  password_hash text NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE memberships (
  tenant_id uuid REFERENCES tenants ON DELETE CASCADE,
  user_id   uuid REFERENCES users ON DELETE CASCADE,
  role      member_role NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id)
);
CREATE INDEX memberships_user_idx ON memberships (user_id);

-- tenant_id is an addition to the spec DDL (ADR-0006): a refresh token is bound to the
-- tenant the session was opened for, so /auth/refresh can mint an access token without
-- trusting a tenant id from the client.
CREATE TABLE refresh_tokens (
  id         uuid PRIMARY KEY DEFAULT uuidv7(),
  user_id    uuid NOT NULL REFERENCES users ON DELETE CASCADE,
  tenant_id  uuid NOT NULL REFERENCES tenants ON DELETE CASCADE,
  token_hash bytea UNIQUE NOT NULL,
  family_id  uuid NOT NULL,
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX refresh_tokens_family_idx ON refresh_tokens (family_id);

CREATE TABLE api_keys (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id    uuid NOT NULL REFERENCES tenants ON DELETE CASCADE,
  name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  prefix       text UNIQUE NOT NULL,
  key_hash     bytea NOT NULL,
  scopes       text[] NOT NULL,
  last_used_at timestamptz,
  revoked_at   timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX api_keys_tenant_idx ON api_keys (tenant_id, id);

-- +goose Down
-- Forward-only policy: down migrations are intentionally not provided.
SELECT 1;
