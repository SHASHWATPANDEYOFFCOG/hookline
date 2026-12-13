#!/usr/bin/env bash
# Chaos against the running Compose stack (CI runs it after `docker compose up`):
#  1. Redis stopped while messages are published: the API never answers 5xx, deliveries keep
#     pace during the outage (local token-bucket and breaker fallback, ADR-0005: at least half
#     as many deliveries as messages published in the window), and every accepted message
#     ends with all tasks succeeded once Redis is back.
#  2. Every worker container SIGKILLed with deliveries in flight: after the workers restart,
#     the janitor recovers the expired leases and every accepted message is delivered
#     (duplicates allowed: at-least-once).
# Final state is asserted from PostgreSQL. Needs Docker, curl and node.
#   COMPOSE="docker compose -f docker-compose.yml -f docker-compose.e2e.yml" scripts/chaos-compose.sh
set -euo pipefail
cd "$(dirname "$0")/../deploy/compose"
DC=${COMPOSE:-docker compose -f docker-compose.yml -f docker-compose.e2e.yml}
API=http://localhost:8080 RECEIVER=http://localhost:9000
TMP=$(mktemp -d)
fail() { echo "CHAOS FAIL: $*"; exit 1; }
sql() { $DC exec -T postgres psql -U hookline -d hookline -tAc "$1"; }
j() { node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>console.log(JSON.parse(s)$1))"; }
post() { curl -fsS "$API$1" -H "$AUTH" -H 'Content-Type: application/json' -d "$2"; }

# publish APP COUNT PAUSE: publishes COUNT messages, recording status codes and accepted ids.
publish() {
  local i code
  for i in $(seq 1 "$2"); do
    code=$(curl -s -o "$TMP/body" -w '%{http_code}' "$API/v1/apps/$1/messages" -H "Authorization: Bearer $KEY" \
      -H 'Content-Type: application/json' -d "{\"event_type\":\"invoice.paid\",\"payload\":{\"n\":$i}}") || code=000
    echo "$code" >>"$TMP/codes-$1"
    if [ "$code" = 202 ]; then sed -n 's/.*"id":"\([0-9a-f-]\{36\}\)".*/\1/p' "$TMP/body" >>"$TMP/accepted-$1"; fi
    sleep "$3"
  done
}

# delivered APP: accepted messages of APP whose every task succeeded.
delivered() {
  local ids
  ids=$(sed "s/.*/'&'/" "$TMP/accepted-$1" | paste -sd,)
  sql "SELECT count(*) FROM messages m WHERE m.id IN ($ids) AND NOT EXISTS (
         SELECT 1 FROM delivery_tasks t WHERE t.message_id = m.id AND t.status <> 'succeeded')"
}

wait_delivered() { # APP TIMEOUT_S
  local n want
  [ -s "$TMP/accepted-$1" ] || fail "no message was accepted for app $1"
  want=$(wc -l <"$TMP/accepted-$1")
  for _ in $(seq 1 "$2"); do
    n=$(delivered "$1"); [ "$n" = "$want" ] && return 0; sleep 1
  done
  echo "delivered $n of $want"; return 1
}

# received ROUTE: the receiver's counters for one route, as JSON.
received() {
  curl -fsS "$RECEIVER/stats" | node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>
    console.log(JSON.stringify(JSON.parse(s)[process.argv[1]] ?? {received: 0, duplicates: 0})))" "$1"
}

curl -fsS "$API/readyz" >/dev/null || fail "api not ready at $API"
T=$(curl -fsS "$API/v1/auth/signup" -H 'Content-Type: application/json' \
  -d "{\"email\":\"chaos-$(date +%s)@example.com\",\"password\":\"chaos-password-1\",\"tenant_name\":\"chaos\"}" | j .access_token)
AUTH="Authorization: Bearer $T"
post /v1/event-types '{"name":"invoice.paid"}' >/dev/null
KEY=$(post /v1/api-keys '{"name":"chaos","scopes":["messages:write"]}' | j .key)

echo "== 1. Redis stopped while publishing"
APP1=$(post /v1/apps '{"name":"chaos-redis"}' | j .id)
post "/v1/apps/$APP1/endpoints" '{"url":"http://chaos-receiver:9000/hooks/chaos-redis","rate_limit_per_sec":1000}' >/dev/null
publish "$APP1" 300 0.1 &
PUB=$!
sleep 5
$DC stop redis >/dev/null
DOWN_AT=$(sql "SELECT now()")
echo "Redis stopped at $DOWN_AT"
sleep 15
UP_AT=$(sql "SELECT now()")
$DC start redis >/dev/null
echo "Redis started at $UP_AT"
wait $PUB
wait_delivered "$APP1" 120 || fail "accepted messages not delivered after the Redis outage"
ACCEPTED1=$(wc -l <"$TMP/accepted-$APP1")
CODES1=$(sort "$TMP/codes-$APP1" | uniq -c | awk '{printf "%s x %s; ", $1, $2}')
SERVER_ERRORS=$(grep -c '^5' "$TMP/codes-$APP1" || true)
DURING=$(sql "SELECT count(*) FROM delivery_attempts a JOIN endpoints e ON e.id = a.endpoint_id
              WHERE e.application_id = '$APP1' AND a.outcome = 'success'
                AND a.started_at BETWEEN '$DOWN_AT' AND '$UP_AT'")
PUBLISHED_DURING=$(sql "SELECT count(*) FROM messages WHERE application_id = '$APP1'
                        AND created_at BETWEEN '$DOWN_AT' AND '$UP_AT'")
echo "publish: $CODES1 accepted=$ACCEPTED1 delivered=$(delivered "$APP1")"
echo "while Redis was down: published=$PUBLISHED_DURING successful deliveries=$DURING"
echo "receiver: $(received chaos-redis)"
[ "$SERVER_ERRORS" = 0 ] || fail "$SERVER_ERRORS publish requests answered 5xx while Redis was down"
[ "$DURING" -gt 0 ] || fail "no delivery succeeded while Redis was down: the local fallback did not take over"
# Deliveries must keep pace with publishing during the outage, not crawl (redisgate).
[ $((DURING * 2)) -ge "$PUBLISHED_DURING" ] || fail "only $DURING deliveries for $PUBLISHED_DURING messages published during the outage"

echo "== 2. SIGKILL every worker with deliveries in flight"
APP2=$(post /v1/apps '{"name":"chaos-kill"}' | j .id)
post "/v1/apps/$APP2/endpoints" '{"url":"http://chaos-receiver:9000/hooks/chaos-kill","rate_limit_per_sec":1000}' >/dev/null
curl -fsS -X PUT "$RECEIVER/control/chaos-kill" -d '{"latency_ms":3000}' # keep requests in flight
publish "$APP2" 60 0
sleep 4
IN_FLIGHT=$(sql "SELECT count(*) FROM delivery_tasks t JOIN endpoints e ON e.id = t.endpoint_id
                 WHERE e.application_id = '$APP2' AND t.status = 'in_flight'")
$DC kill -s SIGKILL worker >/dev/null
echo "killed every worker with $IN_FLIGHT tasks in flight"
[ "$IN_FLIGHT" -gt 0 ] || fail "nothing was in flight at the kill: the scenario proved nothing"
curl -fsS -X PUT "$RECEIVER/control/chaos-kill" -d '{"latency_ms":0}'
$DC start worker >/dev/null
wait_delivered "$APP2" 150 || fail "accepted messages not delivered after the worker kill"
ACCEPTED2=$(wc -l <"$TMP/accepted-$APP2")
STATS2=$(received chaos-kill)
DISTINCT2=$(( $(echo "$STATS2" | j .received) - $(echo "$STATS2" | j .duplicates) )) # distinct webhook-ids
echo "accepted=$ACCEPTED2 delivered=$(delivered "$APP2") receiver: $STATS2"
[ "$DISTINCT2" -ge "$ACCEPTED2" ] || fail "receiver saw $DISTINCT2 distinct deliveries for $ACCEPTED2 accepted messages"

echo "CHAOS OK: Redis outage and worker SIGKILL lost no accepted message"
