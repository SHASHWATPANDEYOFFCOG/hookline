# Deployment (one Linux VM)

> **Status:** files are written and validated as YAML; the deployment itself has **not** been executed yet (no VM/DNS provided, Docker unavailable on the build machine).

## 1. Provision and harden

```bash
# Ubuntu 24.04, 2 vCPU / 4 GB
adduser deploy && usermod -aG sudo deploy
mkdir -p /home/deploy/.ssh && cp ~/.ssh/authorized_keys /home/deploy/.ssh/ && chown -R deploy: /home/deploy/.ssh
sed -i 's/^#\?PasswordAuthentication.*/PasswordAuthentication no/; s/^#\?PermitRootLogin.*/PermitRootLogin no/' /etc/ssh/sshd_config && systemctl restart ssh
ufw default deny incoming && ufw allow 22,80,443/tcp && ufw enable
curl -fsSL https://get.docker.com | sh && usermod -aG docker deploy
```

## 2. Configure

```bash
git clone <repo> /opt/hookline && cd /opt/hookline/deploy/compose
cp ../../.env.example .env   # then set, from your secrets store (never git):
# HOOKLINE_DOMAIN, POSTGRES_PASSWORD, DATABASE_URL=postgres://hookline:<pw>@postgres:5432/hookline?sslmode=disable,
# JWT_SIGNING_KEY and MASTER_ENCRYPTION_KEY (openssl rand -base64 32), BASIC_AUTH_HASH (caddy hash-password),
# GHCR_OWNER, TAG
```

DNS: `A` records for `HOOKLINE_DOMAIN`, `api.`, `grafana.`, `jaeger.`, `demo-receiver.` → VM IP. Caddy obtains certificates automatically.

## 3. Migrate and start

```bash
docker compose -f docker-compose.prod.yml pull
docker compose -f docker-compose.prod.yml run --rm migrate
docker compose -f docker-compose.prod.yml up -d
curl -fsS https://$HOOKLINE_DOMAIN/readyz
```

Releases: pushing a `v*` tag runs `.github/workflows/release.yml` (pull → migrate → up → wait for `/readyz`).

## 4. Backups and restore

The `backup` service writes `pg_dump -Fc` nightly at 02:30 to `deploy/compose/backups/` and deletes dumps older than 7 days. Restore test (run once and record the result in PROGRESS.md):

```bash
docker compose -f docker-compose.prod.yml exec postgres createdb -U hookline restore_check
docker compose -f docker-compose.prod.yml exec -T postgres pg_restore -U hookline -d restore_check < backups/hookline-YYYY-MM-DD.dump
docker compose -f docker-compose.prod.yml exec postgres psql -U hookline -d restore_check -c "select count(*) from messages"
```

## 5. Demo data

`docker compose run --rm api seed` creates a clearly labelled demo tenant (refuses to run with `HOOKLINE_ENV=production`; set `HOOKLINE_ENV=development` on a demo-only VM).
