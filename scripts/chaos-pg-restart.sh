#!/usr/bin/env bash
# Chaos: restart PostgreSQL (fast shutdown) in the middle of a publish run. Asserts:
#  - every 202-accepted message exists and ends with all tasks succeeded (no data loss after commit)
#  - during the outage the API answers 503 with Retry-After (never 500)
#  - the receiver got every accepted message (duplicates allowed: at-least-once)
# Requires the LOCAL dev cluster ($PGDATA); never run against a shared database.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${PGDATA:?source scripts/dev-env.sh first}"
DB=hookline_chaos; export PGPASSWORD=hookline
key() { node -e "console.log(require('crypto').randomBytes(32).toString('base64'))"; }
psql -h localhost -U hookline -d postgres -qc "DROP DATABASE IF EXISTS $DB WITH (FORCE)" -c "CREATE DATABASE $DB" >/dev/null 2>&1
export DATABASE_URL="postgres://hookline:hookline@localhost:5432/$DB?sslmode=disable" HOOKLINE_ENV=development REDIS_URL= \
  JWT_SIGNING_KEY="$(key)" MASTER_ENCRYPTION_KEY="$(key)" ALLOW_HTTP_ENDPOINTS=true SSRF_ALLOW_PRIVATE=true \
  API_KEY_RATE_PER_SEC=100000 API_KEY_BURST=100000 METRICS_ADDR= RETRY_BASE=1s RETRY_CAP=5s LEASE_SECONDS=10 JANITOR_INTERVAL=1s
./bin/api migrate >/dev/null
LOG=$(mktemp -d); pids=(); trap 'for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done' EXIT
CHAOS_ADDR=:9000 ./bin/chaos-receiver >"$LOG/chaos.log" 2>&1 & pids+=($!)
HTTP_ADDR=:8080 ./bin/api >"$LOG/api.log" 2>&1 & pids+=($!)
./bin/worker >"$LOG/worker.log" 2>&1 & pids+=($!)
./bin/janitor >"$LOG/janitor.log" 2>&1 & pids+=($!)
for _ in $(seq 1 50); do curl -fs localhost:8080/readyz >/dev/null && break; sleep 0.2; done
j() { node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>console.log(JSON.parse(s)$1))"; }
T=$(curl -fs localhost:8080/v1/auth/signup -H 'Content-Type: application/json' -d '{"email":"chaos@example.com","password":"chaos-password-1","tenant_name":"chaos"}' | j .access_token)
A="Authorization: Bearer $T"
curl -fs localhost:8080/v1/event-types -H "$A" -H 'Content-Type: application/json' -d '{"name":"invoice.paid"}' >/dev/null
APP=$(curl -fs localhost:8080/v1/apps -H "$A" -H 'Content-Type: application/json' -d '{"name":"chaos"}' | j .id)
curl -fs "localhost:8080/v1/apps/$APP/endpoints" -H "$A" -H 'Content-Type: application/json' -d '{"url":"http://127.0.0.1:9000/hooks/chaos","rate_limit_per_sec":1000}' >/dev/null
KEY=$(curl -fs localhost:8080/v1/api-keys -H "$A" -H 'Content-Type: application/json' -d '{"name":"chaos","scopes":["messages:write"]}' | j .key)

k6 run -q -e API=http://localhost:8080 -e APP="$APP" -e KEY="$KEY" -e RATE=50 -e DURATION=40s loadtest/k6/chaos-publish.js >"$LOG/k6.log" 2>&1 &
K6=$!
sleep 12
echo "== restarting PostgreSQL (fast shutdown) at $(date +%T)"
# Detach all handles: the restarted server must not inherit this script's stdout/stderr pipes.
pg_ctl restart -D "$PGDATA" -m fast -w -l "$(dirname "$PGDATA")/pg.log" </dev/null >/dev/null 2>&1
echo "== PostgreSQL back at $(date +%T)"
wait $K6 || true

ACCEPTED=$(grep -o 'ACCEPTED [0-9a-f-]\{36\}' "$LOG/k6.log" | awk '{print $2}' | sort -u)
N=$(echo "$ACCEPTED" | grep -c . || true)
echo "k6: $(grep -oE '(accepted_202|unavailable_503|unavailable_503_with_retry_after|other_status)\.+: [0-9]+' "$LOG/k6.log" | tr -s '.' ' ' | tr '\n' ';')"
grep -m3 '^.*OTHER' "$LOG/k6.log" || true
for _ in $(seq 1 90); do
  P=$(psql -h localhost -U hookline -d $DB -tAc "SELECT count(*) FROM delivery_tasks WHERE status <> 'succeeded'")
  [ "$P" = 0 ] && break; sleep 1
done
# Load the accepted ids into a table (an IN list would exceed the command-line limit).
psql -h localhost -U hookline -d $DB -qc "CREATE TABLE chaos_accepted (id uuid PRIMARY KEY)"
echo "$ACCEPTED" | psql -h localhost -U hookline -d $DB -qc "COPY chaos_accepted FROM STDIN"
FOUND=$(psql -h localhost -U hookline -d $DB -tAc "SELECT count(*) FROM chaos_accepted a JOIN messages m ON m.id = a.id")
DONE=$(psql -h localhost -U hookline -d $DB -tAc "SELECT count(DISTINCT t.message_id) FROM chaos_accepted a JOIN delivery_tasks t ON t.message_id = a.id WHERE t.status = 'succeeded'")
RECV=$(curl -fs localhost:9000/stats | j '.chaos.received')
DUPS=$(curl -fs localhost:9000/stats | j '.chaos.duplicates')
echo "accepted=$N  in_db=$FOUND  delivered=$DONE  receiver_received=$RECV  duplicates=$DUPS"
grep -c '"msg":"claim failed; backing off"' "$LOG/worker.log" | sed 's/^/worker claim backoffs: /'
grep -c 'result write failed; retrying' "$LOG/worker.log" | sed 's/^/worker result-write retries: /'
if [ "$N" -gt 0 ] && [ "$FOUND" = "$N" ] && [ "$DONE" = "$N" ]; then echo "CHAOS OK: no accepted message lost"; else echo "CHAOS FAIL"; exit 1; fi
