-- +goose Up
CREATE TYPE replay_state AS ENUM ('queued','running','completed','failed');

CREATE TABLE replay_jobs (
  id            uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id     uuid NOT NULL REFERENCES tenants ON DELETE CASCADE,
  endpoint_id   uuid NOT NULL REFERENCES endpoints ON DELETE CASCADE,
  requested_by  uuid,
  since         timestamptz NOT NULL,
  until         timestamptz NOT NULL,
  statuses      task_status[] NOT NULL,
  state         replay_state NOT NULL DEFAULT 'queued',
  tasks_created int NOT NULL DEFAULT 0,
  -- Resume cursor: id of the last source task copied. A crash resumes after it.
  last_task_id  uuid,
  error         text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  started_at    timestamptz,
  finished_at   timestamptz,
  CHECK (since < until)
);
CREATE INDEX replay_jobs_pending_idx ON replay_jobs (created_at) WHERE state IN ('queued','running');
CREATE INDEX replay_jobs_tenant_idx ON replay_jobs (tenant_id, id DESC);

CREATE TABLE audit_log (
  id          uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id   uuid NOT NULL REFERENCES tenants ON DELETE CASCADE,
  actor_type  text NOT NULL CHECK (actor_type IN ('user','api_key','system')),
  actor_id    uuid,
  action      text NOT NULL,
  target_type text,
  target_id   uuid,
  metadata    jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_tenant_idx ON audit_log (tenant_id, id DESC);
CREATE INDEX audit_log_target_idx ON audit_log (target_id, id DESC) WHERE target_id IS NOT NULL;

-- +goose Down
SELECT 1;
