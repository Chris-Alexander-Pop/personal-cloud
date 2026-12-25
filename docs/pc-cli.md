# `pc` CLI

Deploy any repo with a `.personal-cloud.yaml` manifest via Woodpecker on your personal-cloud VM. No per-app Woodpecker setup — only the **personal-cloud** repo must be activated.

## Install

```bash
git clone https://github.com/your-github-username/personal-cloud.git ~/personal-cloud
make -C ~/personal-cloud install-pc   # installs ~/.local/bin/pc
```

Ensure `~/.local/bin` is on your `PATH`.

## Config

```bash
mkdir -p ~/.config/pc
cp ~/personal-cloud/cli/config.yaml.example ~/.config/pc/config.yaml
chmod 600 ~/.config/pc/config.yaml
```

| Key | Description |
|-----|-------------|
| `woodpecker.url` | Woodpecker UI URL (Tailscale), e.g. `http://100.x.x.x:8000` |
| `woodpecker.token` | Personal access token from Woodpecker → User settings |
| `personal_cloud.owner` / `repo` | GitHub repo that runs `.woodpecker/ship.yaml` |
| `ghcr.token` | GitHub PAT with `write:packages` (for `pc ship --local`) |
| `github.token` | Optional PAT with `contents:read` so `pc ship example-app` can read a private app repo |
| `vm.ssh` | SSH config Host alias for the VM (e.g. `deploy`). Used by `pc env push`, `pc apps`, and `pc vm` |
| `personal_cloud.local_path` | Local clone of personal-cloud (for `pc env init`) |
| `defaults.tailnet_base` | Suffix for private routes, e.g. `example.ts.net` |

## Manifest (per app repo)

Create with `pc init` or copy [.personal-cloud.yaml.example](../.personal-cloud.yaml.example).

```yaml
name: my-app
image: ghcr.io/your-github-username/my-app
build:
  context: .
  dockerfile: Dockerfile
service:
  container: my-app
  port: 8080
route:
  exposure: public    # public | private | cloudflare
  host: api.example.com   # required for public and cloudflare
  # origin: http2     # cloudflare only. http (default) or http2 for gRPC
compose:
  template: default   # default | with-postgres | with-db | with-data-volume | …
  # database:         # sidecar for with-postgres or with-db. No host port.
  #   image: docker.io/pgvector/pgvector:0.8.7-pg18-trixie
  #   data_dir: /var/lib/postgresql
test: optional shell command run before build
```

`with-postgres` with no `database` block stays `postgres:16-alpine`, database `app`, and `/var/lib/postgresql/data`. `with-db` takes any image (MariaDB, Redis, Valkey, and the rest) and keeps it on the app internal network, including when `exposure` is `cloudflare`. See [adding-an-app.md](adding-an-app.md).

## Commands

```bash
pc init              # wizard: create .personal-cloud.yaml
pc validate          # manifest + Woodpecker connectivity
pc validate example-app   # fetch .personal-cloud.yaml from GitHub (no local clone)
pc ship              # from an app clone: remote build on VM, deploy, Caddy route
pc ship example-app  # no clone — read manifest + SHA from GitHub, same Woodpecker pipeline
pc ship owner/repo --ref main --wait
pc ship --local      # build/push from this machine, CI deploys only
pc ship --private     # Tailscale-only route (tls internal)
pc ship --public      # force public ACME route
pc ship --cloudflare  # outbound Cloudflare Tunnel (no public A record)
pc ship --tag v1.0.0 # image tag (default: dev-<git-sha>)
pc ship --ref REF    # app git ref when shipping from GitHub
pc ship --wait       # block until pipeline finishes
pc env init          # copy apps/<name>/.env.example → ~/.config/pc/env/<name>.env
pc env init --force  # overwrite existing local env file
pc env push          # scp local env to VM (compose.env_file path)
pc env push --file PATH  # upload a specific file instead of the default
pc apps              # every deployment on the VM: status, health, containers, routes
pc apps gvl          # one deployment and its containers
pc apps --host deploy
pc vm                # list VM actions (SSH via vm.ssh)
pc vm health         # live CPU, memory, disk, network, and disk I/O
pc vm health --once  # one snapshot (two samples, so rates exist)
pc vm health --host deploy --interval 1s
pc status            # latest personal-cloud pipeline state (config only)
pc logs              # print Woodpecker pipeline URL (config only)
```

## Deployments

`pc apps` lists every compose stack on the VM over SSH: the platform, apps under `/opt/personal-cloud/apps`, and any other compose projects. It does not need a Woodpecker token. The host is `vm.ssh` when `~/.config/pc/config.yaml` exists, otherwise the SSH config Host `deploy`. `--host` overrides either.

```bash
pc apps
pc apps music-serve
```

Each row shows status (`running`, `degraded`, `stopped`), health, running/live containers, uptime, and the Caddy or Cloudflare route. `degraded` means a container is unhealthy or not running. Init jobs that exited 0, such as MinIO bucket setup, are ignored. `pc apps <name>` adds image, compose path, ports, and each container.

## VM

`pc vm` is the router for actions that run on the VM over SSH. The host is `vm.ssh` from `~/.config/pc/config.yaml` when that file exists, otherwise the SSH config Host `deploy`. `--host` overrides either. The host key must already be known; connections use `BatchMode` and will not prompt for a password. Health does not need a Woodpecker token.

```bash
pc vm health
```

On a terminal, `pc vm health` redraws in place until ctrl-c. CPU, memory, and disk fill are sparklines on a 0–100 scale. Network and disk I/O scale from zero to the peak of this watch (kept for about an hour), so a quiet link still shows its shape. Piped output, and `--once`, print a single snapshot instead. The VM has to be Linux (`/proc`). The smallest interval is 500ms; the default is 2s.

## Output

`pc` renders a colored UI with spinners, detail panels, status badges and live
pipeline progress when stdout is a TTY. It degrades to plain text automatically
when piped or redirected.

| Env var | Effect |
|---------|--------|
| `NO_COLOR` | disable all colors/animations (takes precedence) |
| `PC_FORCE_COLOR=1` | force colors even when not a TTY (e.g. piping to `less -R`) |
| `TERM=dumb` | treated as no-color |

## First deploy

1. VM: platform stack running ([docs/vm-setup.md](vm-setup.md))
2. Woodpecker: activate `your-github-username/personal-cloud`, add secrets `ghcr_token` and optional `github_clone_token`
3. Laptop: `~/.config/pc/config.yaml` filled in (`vm.ssh`, `personal_cloud.local_path`, `github.owner`)
4. On the VM once: create `apps/<app>/.env` and edit secrets (or use `pc env init` + `pc env push` from the laptop). Per-app `.env.example` files are gitignored; `apps/example-app/.env.example` is the public sample.
5. From your app repo **or** with no clone at all:

```bash
pc env init          # once — edit ~/.config/pc/env/<app>.env
pc env push          # before first ship (and after secret changes)
pc validate
pc ship --wait
# phone / Termux, no app clone:
pc ship example-app --wait
```

GitHub Actions can run the same command after joining Tailscale — see [github-actions.md](github-actions.md). Woodpecker still clones the app from GitHub.com.

6. Public: point DNS at the VM, `curl https://api.example.com/health`  
   Private: open `https://my-app.example.ts.net/health` on Tailscale  
   Cloudflare: proxied CNAME only, then `curl https://api.example.com/health` from outside the house. No A record to the VM.

## Public vs private routes

| `exposure` | Route | DNS |
|------------|-------|-----|
| `public` | Caddy, Let's Encrypt on `route.host` | Public A/AAAA to the VM |
| `private` | Caddy, `tls internal` on `<name>.<tailnet_base>` | Tailscale split DNS for `<tailnet_base>` to the VM resolver |
| `cloudflare` | `cloudflared` allowlist. No Caddy site, no host port | Proxied CNAME only. See [cloudflare-tunnel.md](cloudflare-tunnel.md) |

Woodpecker writes `platform/caddy/sites/<app>.caddy` and reloads Caddy.

## Woodpecker secrets

Add these on the **personal-cloud** repo in Woodpecker → Settings → Secrets:

| Secret | Used for |
|--------|----------|
| `ghcr_token` | docker login / pull / push |
| `github_clone_token` | clone private app repos (optional) |

## One-off local build

```bash
pc ship --local --tag dev-$(git rev-parse --short HEAD) --private --wait
```

Builds with `docker buildx --push` on your machine, then triggers ship with `DO_BUILD=false`.

## Troubleshooting

- **repo not found in Woodpecker** — activate `personal-cloud` in the UI
- **missing variable** — upgrade `pc` and ensure `.personal-cloud.yaml` is complete
- **health check failed** — app may still be starting; check `docker compose -f /opt/personal-cloud/apps/<name>/compose.yaml ps`
- **compose template** — `with-postgres` or `with-db` for a database on the internal network; `with-data-volume-host` for LAN UDP / host-network apps (see [adding-an-app.md](adding-an-app.md))
