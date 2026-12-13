#!/usr/bin/env bash
# Verifies the observability stack natively (no Docker): Prometheus scrapes api/worker/janitor,
# every panel query in deploy/observability/grafana/dashboards/hookline.json returns data,
# and Grafana loads the provisioned dashboard and can query Prometheus through its datasource.
# Needs: local PostgreSQL, bin/ built, PROM_DIR and GRAFANA_DIR pointing at extracted releases.
set -euo pipefail
cd "$(dirname "$0")/.."
: "${PROM_DIR:?}" "${GRAFANA_DIR:?}"
DB=hookline_obs; export PGPASSWORD=hookline
key() { node -e "console.log(require('crypto').randomBytes(32).toString('base64'))"; }
psql -h localhost -U hookline -d postgres -qc "DROP DATABASE IF EXISTS $DB WITH (FORCE)" -c "CREATE DATABASE $DB" >/dev/null 2>&1
export DATABASE_URL="postgres://hookline:hookline@localhost:5432/$DB?sslmode=disable" HOOKLINE_ENV=development REDIS_URL= \
  JWT_SIGNING_KEY="$(key)" MASTER_ENCRYPTION_KEY="$(key)" ALLOW_HTTP_ENDPOINTS=true SSRF_ALLOW_PRIVATE=true \
  JANITOR_INTERVAL=2s RETRY_BASE=1s RETRY_CAP=3s
./bin/api migrate >/dev/null 2>&1
W=$(mktemp -d); pids=(); trap 'for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done' EXIT
CHAOS_ADDR=:9000 ./bin/chaos-receiver >"$W/chaos.log" 2>&1 & pids+=($!)
HTTP_ADDR=:8080 METRICS_ADDR=:9190 ./bin/api >"$W/api.log" 2>&1 & pids+=($!)
METRICS_ADDR=:9191 ./bin/worker >"$W/worker.log" 2>&1 & pids+=($!)
METRICS_ADDR=:9192 ./bin/janitor >"$W/janitor.log" 2>&1 & pids+=($!)

cat > "$W/prometheus.yml" <<YML
global: { scrape_interval: 2s }
scrape_configs:
  - job_name: hookline
    static_configs:
      - { targets: ["localhost:9190"], labels: { service: api } }
      - { targets: ["localhost:9191"], labels: { service: worker } }
      - { targets: ["localhost:9192"], labels: { service: janitor } }
YML
"$PROM_DIR/prometheus" --config.file="$W/prometheus.yml" --storage.tsdb.path="$W/tsdb" --web.listen-address=:9090 >"$W/prom.log" 2>&1 & pids+=($!)

# Grafana with the committed dashboard; datasource points at the local Prometheus.
mkdir -p "$W/prov/datasources" "$W/prov/dashboards" "$W/gdata"
sed 's#http://prometheus:9090#http://localhost:9090#' deploy/observability/grafana/provisioning/datasources/prometheus.yaml > "$W/prov/datasources/p.yaml"
sed "s#/var/lib/grafana/dashboards#$(cd deploy/observability/grafana/dashboards && pwd -W)#" deploy/observability/grafana/provisioning/dashboards/hookline.yaml > "$W/prov/dashboards/d.yaml"
GF_PATHS_PROVISIONING="$W/prov" GF_PATHS_DATA="$W/gdata" GF_SERVER_HTTP_PORT=3001 GF_ANALYTICS_REPORTING_ENABLED=false \
  "$GRAFANA_DIR/bin/grafana" server --homepath "$GRAFANA_DIR" >"$W/grafana.log" 2>&1 & pids+=($!)

for _ in $(seq 1 60); do curl -fs localhost:8080/readyz >/dev/null && break; sleep 0.5; done
j() { node -e "let s='';process.stdin.on('data',d=>s+=d).on('end',()=>console.log(JSON.parse(s)$1))"; }
T=$(curl -fs localhost:8080/v1/auth/signup -H 'Content-Type: application/json' -d '{"email":"obs@example.com","password":"obs-password-12","tenant_name":"obs"}' | j .access_token)
A="Authorization: Bearer $T"
curl -fs localhost:8080/v1/event-types -H "$A" -H 'Content-Type: application/json' -d '{"name":"invoice.paid"}' >/dev/null
APP=$(curl -fs localhost:8080/v1/apps -H "$A" -H 'Content-Type: application/json' -d '{"name":"obs"}' | j .id)
for r in ok failing; do curl -fs "localhost:8080/v1/apps/$APP/endpoints" -H "$A" -H 'Content-Type: application/json' -d "{\"url\":\"http://127.0.0.1:9000/hooks/$r\",\"rate_limit_per_sec\":1000}" >/dev/null; done
curl -fs -X PUT localhost:9000/control/failing -d '{"failure_rate":1,"status":503}'
for i in $(seq 1 120); do curl -fs "localhost:8080/v1/apps/$APP/messages" -H "$A" -H 'Content-Type: application/json' -d "{\"event_type\":\"invoice.paid\",\"payload\":{\"i\":$i}}" >/dev/null; sleep 0.05; done
echo "traffic sent; waiting for scrapes"; sleep 25

echo "== Prometheus targets"
curl -fs localhost:9090/api/v1/targets | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{for(const t of JSON.parse(s).data.activeTargets)console.log("  ",t.labels.service,t.health)})'
echo "== Dashboard panel queries"
node -e '
const d=require(process.argv[1]);let fail=0;(async()=>{
for(const p of d.panels)for(const t of p.targets){
  const r=await (await fetch("http://localhost:9090/api/v1/query?query="+encodeURIComponent(t.expr))).json();
  const n=r.status==="success"?r.data.result.length:-1;
  const ok=n>0; if(!ok)fail++;
  console.log(`  ${ok?"OK   ":"EMPTY"} [${p.title}] ${t.legendFormat||""} -> ${n} series`);
}
console.log(fail?`${fail} queries returned no data`:"all panel queries return data");})()' "$(pwd -W)/deploy/observability/grafana/dashboards/hookline.json"
echo "== Grafana"
for _ in $(seq 1 60); do curl -fs localhost:3001/api/health >/dev/null && break; sleep 1; done
curl -fs -u admin:admin localhost:3001/api/dashboards/uid/hookline-delivery | j '.dashboard.title + " — panels: " + o.dashboard.panels.length' 2>/dev/null || \
  curl -fs -u admin:admin localhost:3001/api/dashboards/uid/hookline-delivery | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const o=JSON.parse(s);console.log("  dashboard:",o.dashboard.title,"panels:",o.dashboard.panels.length,"folder:",o.meta.folderTitle)})'
curl -fs -u admin:admin -H 'Content-Type: application/json' localhost:3001/api/ds/query -d '{"queries":[{"refId":"A","datasource":{"uid":"prometheus"},"expr":"sum(rate(hookline_attempts_total[1m]))","instant":true}],"from":"now-5m","to":"now"}' \
  | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{const r=JSON.parse(s).results.A;const v=r.frames?.[0]?.data?.values;console.log("  grafana -> prometheus query:",r.status||200,"value:",v?v[v.length-1][0]:"none")})'
