#!/usr/bin/env bash
# Renderer checks. No Docker, no Cloudflare.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT

mkdir -p "${work}/platform/cloudflared/ingress" "${work}/platform/cloudflared/sites"
printf 'TUNNEL_ID=11111111-2222-4333-8444-555555555555\nTUNNEL_NAME=test\n' \
  > "${work}/platform/cloudflared/tunnel.env"
printf '{}\n' > "${work}/platform/cloudflared/credentials.json"
printf ':8080 {\n\trespond 404\n}\n' > "${work}/platform/cloudflared/sites/00-empty.caddy"

cat > "${work}/platform/cloudflared/ingress/relay.fragment" <<'EOF'
hostname=api.example.com
upstream=relay:8790
origin=http2
EOF
cat > "${work}/platform/cloudflared/ingress/notes.fragment" <<'EOF'
hostname=notes.example.com
upstream=notes:8080
origin=http
EOF

PC_ROOT="${work}" bash "${root}/scripts/render-cloudflared.sh" >/dev/null

cfg="${work}/platform/cloudflared/config.yml"
grep -q 'protocol: http2' "${cfg}"
grep -q 'enabled: false' "${cfg}"
grep -q 'http_status:404' "${cfg}"
grep -q 'https://tunnel-origin:8443' "${cfg}"
grep -q 'service: http://notes:8080' "${cfg}"
grep -q 'api.example.com' "${work}/platform/cloudflared/sites/relay.caddy"
grep -q 'versions h2c' "${work}/platform/cloudflared/sites/relay.caddy"
if [[ -f "${work}/platform/cloudflared/sites/notes.caddy" ]]; then
  echo "http origin must not get a tunnel-origin site" >&2
  exit 1
fi
if grep -q 'warp-routing' "${cfg}" && grep -A1 'warp-routing' "${cfg}" | grep -q 'enabled: true'; then
  echo "warp-routing must stay off" >&2
  exit 1
fi

rm -f "${work}/platform/cloudflared/ingress/relay.fragment"
PC_ROOT="${work}" bash "${root}/scripts/render-cloudflared.sh" >/dev/null
if [[ -f "${work}/platform/cloudflared/sites/relay.caddy" ]]; then
  echo "removed fragment left a TLS site behind" >&2
  exit 1
fi
if grep -q 'api.example.com' "${cfg}"; then
  echo "removed fragment stayed in the tunnel config" >&2
  exit 1
fi
if [[ ! -f "${work}/platform/cloudflared/sites/00-empty.caddy" ]]; then
  echo "placeholder site was deleted" >&2
  exit 1
fi

printf 'hostname=*.example.com\nupstream=relay:8790\norigin=http2\n' \
  > "${work}/platform/cloudflared/ingress/wild.fragment"
if PC_ROOT="${work}" bash "${root}/scripts/render-cloudflared.sh" >/dev/null 2>&1; then
  echo "wildcard hostname was accepted" >&2
  exit 1
fi
rm -f "${work}/platform/cloudflared/ingress/wild.fragment"

printf 'hostname=notes.example.com\nupstream=other:8080\norigin=http\n' \
  > "${work}/platform/cloudflared/ingress/also-notes.fragment"
if PC_ROOT="${work}" bash "${root}/scripts/render-cloudflared.sh" >/dev/null 2>&1; then
  echo "duplicate hostname was accepted" >&2
  exit 1
fi

echo "render-cloudflared ok"
