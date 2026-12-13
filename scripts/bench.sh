#!/usr/bin/env bash
# Runs a k6 benchmark against the real local stack. Usage:
#   scripts/bench.sh ingest|e2e|failure [workers=1] [rate=100] [duration=60s] [endpoints=3]
# Prerequisites: PostgreSQL on localhost:5432, built binaries in bin/, k6 on PATH.
set -euo pipefail
cd "$(dirname "$0")/.."
SCENARIO=${1:-ingest}; WORKERS=${2:-1}; RATE=${3:-100}; DURATION=${4:-60s}; ENDPOINTS=${5:-3}
DB=hookline_bench_run
export PGPASSWORD=hookline
key() { node -e "console.log(require('crypto').randomBytes(32).toString('base64'))"; }
psql -h localhost -U hookline -d postgres -qc "DROP DATABASE IF EXISTS $DB WITH (FORCE)" -c "CREATE DATABASE $DB" >/dev/null
export DATABASE_URL="postgres://hookline:hookline@localhost:5432/$DB?sslmode=disable" HOOKLINE_ENV=development REDIS_URL="${REDIS_URL:-}" \
  JWT_SIGNING_KEY="$(key)" MASTER_ENCRYPTION_KEY="$(key)" \
  ALLOW_HTTP_ENDPOINTS=true SSRF_ALLOW_PRIVATE=true API_KEY_RATE_PER_SEC=100000 API_KEY_BURST=100000 DB_MAX_CONNS=${DB_MAX_CONNS:-20}
./bin/api migrate >/dev/null 2>&1
pids=()
cleanup() { for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done; }
trap cleanup EXIT
LOG=$(mktemp -d)
CHAOS_ADDR=:9000 ./bin/chaos-receiver >"$LOG/chaos.log" 2>&1 & pids+=($!)
HTTP_ADDR=:8080 METRICS_ADDR=:9190 ./bin/api >"$LOG/api.log" 2>&1 & pids+=($!)
for i in $(seq 1 "$WORKERS"); do METRICS_ADDR= ./bin/worker >"$LOG/worker$i.log" 2>&1 & pids+=($!); done
METRICS_ADDR= ./bin/janitor >"$LOG/janitor.log" 2>&1 & pids+=($!)
for _ in $(seq 1 50); do curl -fs localhost:8080/readyz >/dev/null && curl -fs localhost:9000/healthz >/dev/null && break; sleep 0.2; done

j() { node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>console.log(JSON.parse(s)$1))"; }
TOKEN=$(curl -fs localhost:8080/v1/auth/signup -H 'Content-Type: application/json' -d '{"email":"bench@example.com","password":"bench-password-1","tenant_name":"bench"}' | j .access_token)
AUTH="Authorization: Bearer $TOKEN"
curl -fs localhost:8080/v1/event-types -H "$AUTH" -H 'Content-Type: application/json' -d '{"name":"invoice.paid"}' >/dev/null
APP=$(curl -fs localhost:8080/v1/apps -H "$AUTH" -H 'Content-Type: application/json' -d '{"name":"bench"}' | j .id)
for i in $(seq 0 $((ENDPOINTS - 1))); do
  route="r$i"; [ "$SCENARIO" = failure ] && [ "$i" = 0 ] && route="failing"
  curl -fs "localhost:8080/v1/apps/$APP/endpoints" -H "$AUTH" -H 'Content-Type: application/json' -d "{\"url\":\"http://127.0.0.1:9000/hooks/$route\",\"rate_limit_per_sec\":1000}" >/dev/null
done
[ "$SCENARIO" = failure ] && curl -fs -X PUT localhost:9000/control/failing -d '{"failure_rate":1,"status":503}'
KEY=$(curl -fs localhost:8080/v1/api-keys -H "$AUTH" -H 'Content-Type: application/json' -d '{"name":"bench","scopes":["messages:write"]}' | j .key)
case "$SCENARIO" in
  ingest) k6 run -q -e KEY="$KEY" -e APP="$APP" loadtest/k6/ingest.js ;;
  e2e) k6 run -q -e KEY="$KEY" -e APP="$APP" -e RATE="$RATE" -e DURATION="$DURATION" loadtest/k6/e2e-lag.js ;;
  failure) k6 run -q -e KEY="$KEY" -e APP="$APP" -e RATE="$RATE" -e DURATION="$DURATION" loadtest/k6/failure-mix.js ;;
esac
echo "TASKS $(psql -h localhost -U hookline -d $DB -tAc "SELECT status, count(*) FROM delivery_tasks GROUP BY 1 ORDER BY 1" | tr '\n' ' ')"
