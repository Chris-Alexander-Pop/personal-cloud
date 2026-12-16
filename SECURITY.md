# Security

## Reporting vulnerabilities

If you find a security issue, please open a private advisory on GitHub or contact the maintainer directly. Do not open a public issue for undisclosed vulnerabilities.

## Deployment hygiene

This project runs a CI/CD stack with **Docker socket access**. Treat misconfiguration as high risk.

| Surface | Recommendation |
|---------|----------------|
| Woodpecker UI (`:8000`) | Reachable **only** over Tailscale or another private network — not the public internet |
| SSH | Key-based auth only; disable password login |
| Firewall | Allow `80`/`443` only for apps with `exposure: public`. Tunnel apps need no inbound port. Restrict `22` to your admin network if possible |
| Cloudflare Tunnel | Opt-in per app (`exposure: cloudflare`). Credential stays on the VM. No zone `cert.pem` on the VM. No WARP private routing. See [docs/cloudflare-tunnel.md](docs/cloudflare-tunnel.md) |
| Secrets | Keep `platform/woodpecker/.env`, `apps/*/.env`, `apps/*/.envrc`, per-app `apps/*/.env.example` (except `example-app` and `storage`), `apps/storage/buckets.conf`, `apps/storage/clients.env`, `platform/cloudflared/tunnel.env`, and `~/.config/pc/config.yaml` out of git |
| Woodpecker secrets | Store `ghcr_token` and optional `github_clone_token` in the Woodpecker UI, not in the repo |
| Ship pipeline | Manual trigger only; review pipeline variables before approving runs on shared runners |
| GitHub Actions ship | Tailscale OAuth `tag:ci` + Woodpecker token as repo secrets; ACL `tag:ci` to VM:8000 only; do not expose Woodpecker publicly |

## What this repo does not contain

Cloneable templates and docs only. Your VM addresses, tokens, tailnet names, tunnel name, bucket inventory, app list, per-app env templates, and app secrets live on your machines — not in this repository.
