#!/usr/bin/env bash
# Install tailnet DNS and the extra Caddy HTTPS names on the VM.
# Does not change Funnel or Tailscale admin DNS.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SITES="${ROOT}/platform/caddy/sites"
LIVE_CADDY="${ROOT}/platform/caddy/tailnet-services.caddy"
DNS_ENV="${ROOT}/platform/tailnet-dns/.env"

if [[ ! -f "${LIVE_CADDY}" ]]; then
  echo "Copy platform/caddy/tailnet-services.caddy.example to platform/caddy/tailnet-services.caddy and fill in your names." >&2
  exit 1
fi
if [[ ! -f "${DNS_ENV}" ]]; then
  echo "Copy platform/tailnet-dns/.env.example to platform/tailnet-dns/.env and set TAILNET_BIND." >&2
  exit 1
fi

install -m 644 "${LIVE_CADDY}" "${SITES}/tailnet-services.caddy"

cd "${ROOT}/platform/tailnet-dns"
docker compose up -d

docker exec caddy caddy reload --config /etc/caddy/Caddyfile
echo "tailnet DNS and Caddy names installed"
