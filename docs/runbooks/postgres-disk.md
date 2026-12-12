# Runbook: PostgreSQL disk pressure

**Signal:** disk > 80 % on the database volume.

1. Find the biggest relations: `SELECT relname, pg_size_pretty(pg_total_relation_size(oid)) FROM pg_class ORDER BY pg_total_relation_size(oid) DESC LIMIT 10;`
2. Partitions past retention should already be gone. Check the janitor is the active leader (log line "janitor lock acquired") and that maintenance runs hourly.
3. Shorten retention temporarily: `RETENTION_DAYS=14` and restart the janitor; old monthly partitions are dropped on the next maintenance run.
4. Bloat on `delivery_tasks`: `VACUUM (VERBOSE) delivery_tasks;` (online). Avoid `VACUUM FULL` during traffic (exclusive lock).
5. Check `backups/` is not on the same full volume; move it or prune old dumps.
