# Adding an app

## Fast path (`pc`)

1. In your app repo: `pc init` (or add `.personal-cloud.yaml` by hand).
2. On the VM: create `apps/<name>/.env` (chmod 600) and set secrets. `apps/example-app/.env.example` is the public sample. Your own `apps/<name>/.env.example` stays on the machine and is gitignored.
3. `pc validate` then `pc ship` (from a clone), or `pc ship <app>` to read the manifest from GitHub.

Only **personal-cloud** must be activated in Woodpecker. App repos do not need Woodpecker webhooks.

## Checklist

1. **`.personal-cloud.yaml`** at repo root — see [pc-cli.md](pc-cli.md). **Actions → ship** takes the repo name as text ([github-actions.md](github-actions.md)).
2. **Dockerfile** at `build.dockerfile` path.
3. **VM env file** — `/opt/personal-cloud/apps/<name>/.env` (chmod 600). Start from a local gitignored `apps/<name>/.env.example`, or from `apps/example-app/.env.example`.
4. **Compose template** — see table below.
5. **DNS** — public `route.host` A record to the VM, private via Tailscale, or a proxied Cloudflare CNAME when `exposure` is `cloudflare` ([cloudflare-tunnel.md](cloudflare-tunnel.md)).
6. **Woodpecker secrets** — `ghcr_token` on personal-cloud repo; `github_clone_token` if repo is private.

## Compose templates

| Template | Use when |
|----------|----------|
| `default` | Single container on the edge network. Safe for `exposure: cloudflare` |
| `with-postgres` | App + Postgres on an internal network. Optional `database` overrides the image, data directory, user, and env. No host port |
| `with-db` | App + any database image on an internal network. No host port. Safe for `exposure: cloudflare` |
| `with-media-volume` | Read-only media bind mount |
| `with-data-volume` | Writable `/data` bind mount (SQLite, JSON state) |
| `host-network` | App needs the host network (LAN UDP / multicast) |
| `with-data-volume-host` | Host network **and** `/data` (e.g. IoT controllers) |
| `with-minio` | App + MinIO (S3) on an internal network; MinIO ports published on the VM |
| `storage-minio` | Shared MinIO only. Buckets come from gitignored `apps/storage/buckets.conf`. Prefer `scripts/deploy-storage.sh` — no app image |
| `with-music-stack` | Ingest + Navidrome + dufs + phone-edge Caddy (8040–8042). Profile `acquire` adds Lidarr/slskd/Soularr (UIs 8043/8045) |
| `with-git-server` | Forgejo: `/data` volume, HTTP+SSH published on `GIT_BIND` (8050/2222). HTTPS is the separate Tailscale listener in [private-https.md](private-https.md), not a WAN port |

Host-network templates bind the app on the VM. Caddy proxies to `host.docker.internal:<port>` (platform compose adds that host mapping). Those templates, and any template that publishes a host port, cannot use `exposure: cloudflare`.

## Custom database

`with-postgres` with no `database` block is still Postgres 16 Alpine: user `app`, database `app`, data directory `/var/lib/postgresql/data`, and `DATABASE_URL` of `postgres://app:${POSTGRES_PASSWORD}@postgres:5432/app`. `POSTGRES_PASSWORD` is read from the app env file on the VM.

Set `compose.database` (or a top-level `database`) to point that sidecar at another image. Postgres 18, including `pgvector/pgvector:0.8.7-pg18-trixie`, stores data at `/var/lib/postgresql` rather than `/var/lib/postgresql/data`:

```yaml
compose:
  template: with-postgres
  database:
    image: docker.io/pgvector/pgvector:0.8.7-pg18-trixie
    data_dir: /var/lib/postgresql
```

`with-db` is the same shape for any other engine. The service name defaults to `db`. Nothing is published on the host, so `public`, `private`, and `cloudflare` are all allowed.

```yaml
compose:
  template: with-db
  database:
    image: mariadb:11
    port: 3306
    data_dir: /var/lib/mysql
    env:
      MARIADB_AUTO_UPGRADE: "1"
      MARIADB_DATABASE: app
      MARIADB_USER: app
      MARIADB_PASSWORD: ${MARIADB_PASSWORD}
    healthcheck: healthcheck.sh --connect --innodb_initialized
    url_env: DATABASE_URL
    url_template: mysql://app:${MARIADB_PASSWORD}@db:3306/app
```

`port` is only the port written into the URL. There is no `ports` field. `service` names the compose service (`name` is an alias for the database name, unless `db` is already set, in which case `name` names the service). `db` is the database name inside the engine. `command` is a string or a list. `env` is extra container environment. `${POSTGRES_PASSWORD}` in `url_template` is filled from the app env file when the compose file is rendered. Other `${NAME}` references are left for Compose.

`with-db` still defaults `data_dir` to `/var/lib/postgresql/data`. Set it for MySQL (`/var/lib/mysql`), Redis (`/data`), and anything else. Omit `healthcheck` and the app waits only for the container to start. `with-postgres` always has a `pg_isready` check.

## What `pc ship` does

1. Triggers manual pipeline [`.woodpecker/ship.yaml`](../.woodpecker/ship.yaml) — same file whether you run `pc` from a clone, `pc ship owner/repo`, or GitHub Actions
2. Clones your app from GitHub.com at the chosen git SHA
3. Optional `test` script
4. Builds and pushes image (unless `--local`)
5. Renders `apps/<name>/compose.yaml` and `platform/caddy/sites/<name>.caddy`
6. `docker compose up` and `caddy reload`

## Network convention

- `personal-cloud_edge` — Caddy + bridge-network app containers
- `<app>_internal` — databases (`with-postgres` and `with-db`). The database container is not on `edge` and has no host port
- Host-network apps — listen on the VM; not attached to `edge`

Start platform before first ship:

```bash
cd /opt/personal-cloud/platform && docker compose up -d
```

## Legacy: per-repo Woodpecker

You can still use `.woodpecker/release.yaml` in an app repo for tag-only deploys. Prefer `pc ship` for one workflow across all apps.
