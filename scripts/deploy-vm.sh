#!/usr/bin/env bash
# Deploys Hookline to one Ubuntu 24.04 VM over SSH (docs/deploy.md). Re-running is safe: it
# updates the code and image tag and keeps the existing secrets and data.
#
#   scripts/deploy-vm.sh ubuntu@203.0.113.7                 # newest green main images, sslip.io name
#   HOOKLINE_DOMAIN=hooks.example.com scripts/deploy-vm.sh root@203.0.113.7 sha-abc1234
#
# Secrets (database password, JWT and encryption keys, the ops and Grafana logins) are
# generated on the VM and never leave it; the logins are written to
# /root/hookline-credentials.txt, readable by root only.
set -euo pipefail
TARGET=${1:?usage: scripts/deploy-vm.sh user@host [image tag]}
REPO_SLUG=SHASHWATPANDEYOFFCOG/hookline
if [ -n "${2:-}" ]; then
  TAG=$2
else # images of the newest main commit whose whole pipeline (images included) passed
  sha=$(gh run list -R "$REPO_SLUG" --workflow ci.yml --branch main --event push --status success \
    --limit 1 --json headSha --jq '.[0].headSha')
  TAG=sha-${sha:0:7}
fi
KEY=${DEPLOY_KEY:-$HOME/.ssh/hookline_deploy}
HOST=${TARGET#*@}
DOMAIN=${HOOKLINE_DOMAIN:-$(echo "$HOST" | tr . -).sslip.io}
OWNER=$(echo "${REPO_SLUG%%/*}" | tr '[:upper:]' '[:lower:]') # image names are lowercase

echo "deploying images $TAG to $TARGET as https://$DOMAIN"
ssh -i "$KEY" -o StrictHostKeyChecking=accept-new -o ConnectTimeout=15 "$TARGET" \
  sudo -n bash -s -- "$DOMAIN" "$TAG" "https://github.com/$REPO_SLUG.git" "$OWNER" <<'REMOTE'
set -euo pipefail
DOMAIN=$1 TAG=$2 REPO=$3 OWNER=$4
export DEBIAN_FRONTEND=noninteractive
log() { echo "== $*"; }

log "packages (git, Docker)"
command -v git >/dev/null || { apt-get update -qq && apt-get install -y -qq git </dev/null; }
command -v docker >/dev/null || curl -fsSL https://get.docker.com | sh >/dev/null
systemctl enable --now docker >/dev/null 2>&1

log "firewall: allow 22, 80, 443"
if iptables -S INPUT 2>/dev/null | grep -q -- '-j REJECT'; then
  # Oracle Cloud images reject everything except SSH in iptables: open HTTP(S) before that rule.
  for port in 80 443; do
    if ! iptables -C INPUT -p tcp --dport "$port" -j ACCEPT 2>/dev/null; then
      n=$(iptables -L INPUT -n --line-numbers | awk '$2 == "REJECT" {print $1; exit}')
      iptables -I INPUT "$n" -p tcp --dport "$port" -j ACCEPT
    fi
  done
  command -v netfilter-persistent >/dev/null && netfilter-persistent save >/dev/null 2>&1
elif command -v ufw >/dev/null; then
  ufw allow OpenSSH >/dev/null && ufw allow 80/tcp >/dev/null && ufw allow 443/tcp >/dev/null
  ufw --force enable >/dev/null
fi

log "code: $REPO"
if [ -d /opt/hookline/.git ]; then
  git -C /opt/hookline fetch -q --depth 1 origin main
  git -C /opt/hookline reset -q --hard FETCH_HEAD
else
  git clone -q --depth 1 "$REPO" /opt/hookline
fi
echo "   commit $(git -C /opt/hookline rev-parse --short HEAD)"
cd /opt/hookline/deploy/compose
DC="docker compose -f docker-compose.prod.yml"

if [ ! -f .env ]; then
  log "secrets: generating .env on this VM"
  pg=$(openssl rand -hex 24) ops=$(openssl rand -hex 12) gf=$(openssl rand -hex 16)
  hash=$(docker run --rm caddy:2 caddy hash-password --plaintext "$ops" </dev/null)
  umask 077
  cat > .env <<EOF
HOOKLINE_DOMAIN=$DOMAIN
GHCR_OWNER=$OWNER
TAG=$TAG
POSTGRES_PASSWORD=$pg
DATABASE_URL=postgres://hookline:$pg@postgres:5432/hookline?sslmode=disable
JWT_SIGNING_KEY=$(openssl rand -base64 32)
MASTER_ENCRYPTION_KEY=$(openssl rand -base64 32)
BASIC_AUTH_HASH='$hash'
GRAFANA_ADMIN_PASSWORD=$gf
EOF
  printf 'Hookline: https://%s\nops login (grafana., jaeger., demo-receiver /control): ops / %s\nGrafana admin: admin / %s\n' \
    "$DOMAIN" "$ops" "$gf" > /root/hookline-credentials.txt
  chmod 600 .env /root/hookline-credentials.txt
else
  log "secrets: keeping the existing .env"
  sed -i -e "s|^TAG=.*|TAG=$TAG|" -e "s|^HOOKLINE_DOMAIN=.*|HOOKLINE_DOMAIN=$DOMAIN|" .env
fi

log "validate the Caddyfile"
$DC run --rm -T --no-deps --entrypoint caddy caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile </dev/null >/dev/null

log "pull images ($TAG)"
$DC pull -q </dev/null

log "migrate the database"
$DC up -d postgres redis </dev/null
$DC run --rm -T migrate </dev/null

log "start every service"
$DC up -d --remove-orphans </dev/null

log "wait for https://$DOMAIN/readyz (certificates are issued on first start)"
for _ in $(seq 1 60); do
  # --resolve: test through this VM's own Caddy even where the cloud does not hairpin its public IP.
  if curl -fsS --max-time 5 --resolve "$DOMAIN:443:127.0.0.1" "https://$DOMAIN/readyz" >/dev/null 2>&1; then
    $DC ps --format 'table {{.Service}}\t{{.Status}}'
    echo "LIVE: https://$DOMAIN"
    exit 0
  fi
  sleep 5
done
$DC ps
$DC logs --tail 40 caddy api
echo "not ready after 5 minutes"
exit 1
REMOTE
