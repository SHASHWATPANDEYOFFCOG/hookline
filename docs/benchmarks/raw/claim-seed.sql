\timing on
INSERT INTO tenants (id, name) VALUES ('00000000-0000-7000-8000-000000000001', 'bench');
INSERT INTO applications (id, tenant_id, name) VALUES ('00000000-0000-7000-8000-000000000002', '00000000-0000-7000-8000-000000000001', 'bench');
INSERT INTO endpoints (id, tenant_id, application_id, url)
  SELECT ('00000000-0000-7000-8000-' || lpad(to_hex(g), 12, '0'))::uuid, '00000000-0000-7000-8000-000000000001', '00000000-0000-7000-8000-000000000002', 'https://example.com/' || g
  FROM generate_series(16, 115) g;
INSERT INTO messages (id, tenant_id, application_id, event_type, payload, created_at)
  VALUES ('00000000-0000-7000-8000-0000000000ff', '00000000-0000-7000-8000-000000000001', '00000000-0000-7000-8000-000000000002', 'bench', '{}', now());
-- 1,000,000 succeeded (history) + 1,000,000 pending, of which 10% are due now and 90% scheduled for retry later.
INSERT INTO delivery_tasks (tenant_id, message_id, message_created_at, endpoint_id, status, next_attempt_at, created_at)
  SELECT '00000000-0000-7000-8000-000000000001', '00000000-0000-7000-8000-0000000000ff', now(),
         ('00000000-0000-7000-8000-' || lpad(to_hex(16 + g % 100), 12, '0'))::uuid, 'succeeded', now() - interval '1 day', now() - interval '1 day'
  FROM generate_series(1, 1000000) g;
INSERT INTO delivery_tasks (tenant_id, message_id, message_created_at, endpoint_id, status, next_attempt_at)
  SELECT '00000000-0000-7000-8000-000000000001', '00000000-0000-7000-8000-0000000000ff', now(),
         ('00000000-0000-7000-8000-' || lpad(to_hex(16 + g % 100), 12, '0'))::uuid, 'pending',
         CASE WHEN g % 10 = 0 THEN now() - interval '1 minute' ELSE now() + (g % 3600) * interval '1 second' END
  FROM generate_series(1, 1000000) g;
VACUUM ANALYZE delivery_tasks;
SELECT status, count(*) FROM delivery_tasks GROUP BY 1;
