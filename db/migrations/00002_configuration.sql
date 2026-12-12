-- +goose Up
CREATE TABLE applications (
  id           uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id    uuid NOT NULL REFERENCES tenants ON DELETE CASCADE,
  name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  external_uid text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, external_uid),
  -- Lets child tables carry a composite FK that pins them to the same tenant.
  UNIQUE (tenant_id, id)
);

CREATE TABLE event_types (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id   uuid NOT NULL REFERENCES tenants ON DELETE CASCADE,
  name        text NOT NULL CHECK (name ~ '^[a-zA-Z0-9_.-]{1,100}$'),
  description text,
  archived_at timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, name)
);

CREATE TABLE endpoints (
  id                 uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id          uuid NOT NULL,
  application_id     uuid NOT NULL,
  url                text NOT NULL CHECK (length(url) BETWEEN 1 AND 2048),
  description        text,
  event_type_filter  text[],                -- NULL means all event types
  rate_limit_per_sec int NOT NULL DEFAULT 20 CHECK (rate_limit_per_sec BETWEEN 1 AND 1000),
  status             endpoint_status NOT NULL DEFAULT 'active',
  disabled_reason    text,
  failing_since      timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  -- Tenant-aware FK (ADR-0006): an endpoint can never point at another tenant's app.
  FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX endpoints_app_idx ON endpoints (tenant_id, application_id, id);

-- wrapped_dek is an addition to the spec DDL (ADR-0006): true envelope encryption stores
-- the per-secret data key wrapped by the master key identified by key_version.
CREATE TABLE endpoint_secrets (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  endpoint_id uuid NOT NULL REFERENCES endpoints ON DELETE CASCADE,
  ciphertext  bytea NOT NULL,
  nonce       bytea NOT NULL,
  wrapped_dek bytea NOT NULL,
  key_version int NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz                    -- set on rotation: old secret valid 24 h
);
CREATE INDEX endpoint_secrets_endpoint_idx ON endpoint_secrets (endpoint_id, created_at DESC);

-- +goose Down
SELECT 1;
