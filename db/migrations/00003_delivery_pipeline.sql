-- +goose Up
CREATE TABLE idempotency_keys (
  tenant_id    uuid NOT NULL,
  key          text NOT NULL CHECK (length(key) BETWEEN 1 AND 255),
  message_id   uuid NOT NULL,
  request_hash bytea NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, key)
);
CREATE INDEX idempotency_keys_created_idx ON idempotency_keys (created_at);

CREATE TABLE messages (
  id             uuid NOT NULL DEFAULT uuidv7(),
  tenant_id      uuid NOT NULL,
  application_id uuid NOT NULL,
  event_type     text NOT NULL,
  payload        jsonb NOT NULL,
  created_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (id, created_at)
) PARTITION BY RANGE (created_at);
-- Declared on the parent so every partition gets it.
CREATE INDEX messages_list_idx ON messages (tenant_id, application_id, created_at DESC, id DESC);
CREATE INDEX messages_tenant_idx ON messages (tenant_id, created_at DESC, id DESC);
CREATE INDEX messages_id_idx ON messages (id);

CREATE TABLE delivery_tasks (
  id                 uuid PRIMARY KEY DEFAULT uuidv7(),
  tenant_id          uuid NOT NULL,
  message_id         uuid NOT NULL,
  message_created_at timestamptz NOT NULL,
  endpoint_id        uuid NOT NULL REFERENCES endpoints ON DELETE CASCADE,
  status             task_status NOT NULL DEFAULT 'pending',
  attempt_count      int NOT NULL DEFAULT 0,
  next_attempt_at    timestamptz NOT NULL DEFAULT now(),
  lease_owner        text,
  lease_expires_at   timestamptz,
  last_outcome       attempt_outcome,
  last_status_code   int,
  replay_of          uuid,
  traceparent        text,                    -- ADR-0006: carries the trace from api to worker
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX delivery_tasks_due_idx      ON delivery_tasks (next_attempt_at) WHERE status = 'pending';
CREATE INDEX delivery_tasks_lease_idx    ON delivery_tasks (lease_expires_at) WHERE status = 'in_flight';
CREATE INDEX delivery_tasks_endpoint_idx ON delivery_tasks (endpoint_id, status, next_attempt_at);
CREATE INDEX delivery_tasks_message_idx  ON delivery_tasks (message_id);

CREATE TABLE delivery_attempts (
  id               uuid NOT NULL DEFAULT uuidv7(),
  task_id          uuid NOT NULL,
  tenant_id        uuid NOT NULL,
  endpoint_id      uuid NOT NULL,
  attempt_no       int NOT NULL,
  started_at       timestamptz NOT NULL,
  duration_ms      int,
  outcome          attempt_outcome NOT NULL,
  status_code      int,
  response_snippet text,                      -- first 2 KB only
  error_detail     text,
  request_headers  jsonb,                     -- ADR-0006: signature headers shown in attempt detail
  PRIMARY KEY (id, started_at)
) PARTITION BY RANGE (started_at);
CREATE INDEX delivery_attempts_task_idx     ON delivery_attempts (task_id, attempt_no);
CREATE INDEX delivery_attempts_endpoint_idx ON delivery_attempts (endpoint_id, started_at DESC);
CREATE INDEX delivery_attempts_tenant_idx   ON delivery_attempts (tenant_id, started_at DESC);

-- Creates monthly partitions for [start_month, start_month + months). Idempotent, so the
-- janitor can call it every cycle. Partition names: <table>_yYYYYmMM.
-- +goose StatementBegin
CREATE FUNCTION hookline_ensure_partitions(parent regclass, start_month date, months int)
RETURNS int LANGUAGE plpgsql AS $$
DECLARE
  m date := date_trunc('month', start_month)::date;
  created int := 0;
  pname text;
BEGIN
  FOR i IN 0 .. months - 1 LOOP
    pname := format('%s_y%sm%s', parent::text, to_char(m, 'YYYY'), to_char(m, 'MM'));
    IF to_regclass(pname) IS NULL THEN
      EXECUTE format('CREATE TABLE %I PARTITION OF %s FOR VALUES FROM (%L) TO (%L)',
                     pname, parent, m, (m + interval '1 month')::date);
      created := created + 1;
    END IF;
    m := (m + interval '1 month')::date;
  END LOOP;
  RETURN created;
END;
$$;
-- +goose StatementEnd

-- Bootstrap: previous month (clock skew, backfills), current, and the next two.
SELECT hookline_ensure_partitions('messages', (now() - interval '1 month')::date, 4);
SELECT hookline_ensure_partitions('delivery_attempts', (now() - interval '1 month')::date, 4);

-- +goose Down
SELECT 1;
