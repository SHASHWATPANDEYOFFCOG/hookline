\pset pager off
-- The worker's claim statement (db/queries/delivery.sql), run inside a rolled-back transaction.
\set claim 'WITH due AS (SELECT id FROM delivery_tasks WHERE status = ''pending'' AND next_attempt_at <= now() ORDER BY next_attempt_at LIMIT 100 FOR UPDATE SKIP LOCKED) UPDATE delivery_tasks t SET status = ''in_flight'', lease_owner = ''bench'', lease_expires_at = now() + interval ''60 seconds'', updated_at = now() FROM due WHERE t.id = due.id RETURNING t.id'
SELECT 'A. partial index delivery_tasks (next_attempt_at) WHERE status = pending (shipped)' AS scenario;
SELECT pg_size_pretty(pg_relation_size('delivery_tasks_due_idx')) AS index_size;
BEGIN; EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING ON) :claim; ROLLBACK;
BEGIN; EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING ON) :claim; ROLLBACK;
SELECT 'B. full index delivery_tasks (next_attempt_at) (no predicate)' AS scenario;
DROP INDEX delivery_tasks_due_idx;
CREATE INDEX delivery_tasks_full_idx ON delivery_tasks (next_attempt_at);
ANALYZE delivery_tasks;
SELECT pg_size_pretty(pg_relation_size('delivery_tasks_full_idx')) AS index_size;
BEGIN; EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING ON) :claim; ROLLBACK;
BEGIN; EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING ON) :claim; ROLLBACK;
SELECT 'C. no next_attempt_at index (status filter only via seq scan)' AS scenario;
DROP INDEX delivery_tasks_full_idx;
ANALYZE delivery_tasks;
BEGIN; EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING ON) :claim; ROLLBACK;
BEGIN; EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING ON) :claim; ROLLBACK;
CREATE INDEX delivery_tasks_due_idx ON delivery_tasks (next_attempt_at) WHERE status = 'pending';
ANALYZE delivery_tasks;
