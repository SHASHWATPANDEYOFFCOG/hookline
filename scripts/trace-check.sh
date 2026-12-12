#!/usr/bin/env bash
# Verifies end-to-end tracing: one published message must produce ONE trace that contains
# the api ingest span, the worker's "deliver" span and the outbound HTTP client span.
# Needs a running Jaeger (OTLP/HTTP on :4318, query API on :16686) and local PostgreSQL.
set -euo pipefail
cd "$(dirname "$0")/.."
DB=hookline_trace
export PGPASSWORD=hookline
key() { node -e "console.log(require('crypto').randomBytes(32).toString('base64'))"; }
psql -h localhost -U hookline -d postgres -qc "DROP DATABASE IF EXISTS $DB WITH (FORCE)" -c "CREATE DATABASE $DB" >/dev/null
export DATABASE_URL="postgres://hookline:hookline@localhost:5432/$DB?sslmode=disable" HOOKLINE_ENV=development REDIS_URL= \
  JWT_SIGNING_KEY="$(key)" MASTER_ENCRYPTION_KEY="$(key)" \
  ALLOW_HTTP_ENDPOINTS=true SSRF_ALLOW_PRIVATE=true OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318/v1/traces METRICS_ADDR=
./bin/api migrate >/dev/null
pids=(); trap 'for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done' EXIT
CHAOS_ADDR=:9000 ./bin/chaos-receiver >/dev/null 2>&1 & pids+=($!)
HTTP_ADDR=:8080 ./bin/api >/dev/null 2>&1 & pids+=($!)
./bin/worker >/dev/null 2>&1 & pids+=($!)
for _ in $(seq 1 50); do curl -fs localhost:8080/readyz >/dev/null && break; sleep 0.2; done
j() { node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>console.log(JSON.parse(s)$1))"; }
TOKEN=$(curl -fs localhost:8080/v1/auth/signup -H 'Content-Type: application/json' -d '{"email":"trace@example.com","password":"trace-password-1","tenant_name":"trace"}' | j .access_token)
A="Authorization: Bearer $TOKEN"
curl -fs localhost:8080/v1/event-types -H "$A" -H 'Content-Type: application/json' -d '{"name":"invoice.paid"}' >/dev/null
APP=$(curl -fs localhost:8080/v1/apps -H "$A" -H 'Content-Type: application/json' -d '{"name":"trace"}' | j .id)
curl -fs "localhost:8080/v1/apps/$APP/endpoints" -H "$A" -H 'Content-Type: application/json' -d '{"url":"http://127.0.0.1:9000/hooks/trace"}' >/dev/null
TP="00-$(node -e 'console.log(require("crypto").randomBytes(16).toString("hex"))')-$(node -e 'console.log(require("crypto").randomBytes(8).toString("hex"))')-01"
TRACE=$(echo "$TP" | cut -d- -f2)
# The producer sends its own W3C traceparent; Hookline must continue that trace.
MSG=$(curl -fs "localhost:8080/v1/apps/$APP/messages" -H "$A" -H "traceparent: $TP" -H 'Content-Type: application/json' -d '{"event_type":"invoice.paid","payload":{"n":1}}' | j .id)
echo "message $MSG  trace $TRACE"
for _ in $(seq 1 60); do
  OUT=$(curl -fs "localhost:16686/api/traces/$TRACE" || true)
  if echo "$OUT" | node -e '
    let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{try{
      const t=JSON.parse(s).data[0]; const procs=t.processes;
      const spans=t.spans.map(x=>({name:x.operationName, svc:procs[x.processID].serviceName, kind:(x.tags.find(g=>g.key==="span.kind")||{}).value}));
      const ok = spans.some(x=>x.svc==="hookline-api" && /messages/.test(x.name)) && spans.some(x=>x.svc==="hookline-worker" && x.name==="deliver") && spans.some(x=>x.svc==="hookline-worker" && x.kind==="client");
      if(ok){ for(const x of spans) console.log(`  ${x.svc.padEnd(16)} ${String(x.kind).padEnd(7)} ${x.name}`); process.exit(0) } process.exit(1)
    }catch(e){process.exit(1)}})'; then echo "TRACE OK: one trace spans api ingest -> worker deliver -> HTTP POST"; exit 0; fi
  sleep 1
done
echo "TRACE NOT FOUND"; exit 1
