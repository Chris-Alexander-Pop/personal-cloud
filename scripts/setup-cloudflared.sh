#!/usr/bin/env bash
# Start the outbound Cloudflare connector on the VM.
# Does not open ports, does not change the firewall, and does not log in.
set -euo pipefail

PC_ROOT="${PC_ROOT:-/opt/personal-cloud}"
CF_DIR="${PC_ROOT}/platform/cloudflared"
CRED="${CF_DIR}/credentials.json"
ENV_FILE="${CF_DIR}/tunnel.env"

if [[ ! -f "${CRED}" || ! -f "${ENV_FILE}" ]]; then
  cat <<EOF
The VM does not have a tunnel credential yet.

Create the tunnel on a machine where you can log in to Cloudflare, then copy
only the tunnel credential here. Leave cert.pem (the zone login) off this VM.

  cloudflared tunnel login
  cloudflared tunnel create example-tunnel
  cloudflared tunnel route dns example-tunnel api.dev-server.example.com

tunnel route dns writes a proxied CNAME to the tunnel. Point the name clients
use (api.example.com) at that CNAME yourself. Do not run tunnel route dns on
that name, and do not add an A or AAAA record to this machine. After the
CNAME exists, delete cert.pem from the machine that ran tunnel login.
Put the real tunnel name in tunnel.env. See docs/cloudflare-tunnel.md.

Copy onto this VM:
  ${CRED}          the <uuid>.json from tunnel create (mode 600)
  ${ENV_FILE}      one line: TUNNEL_ID=<uuid>

Then run this script again. Full notes: docs/cloudflare-tunnel.md
EOF
  exit 1
fi

if [[ "$(stat -c '%u:%a' "${CRED}")" != "65532:600" ]]; then
  if [[ "$(id -u)" == "0" ]]; then
    chown 65532:65532 "${CRED}"
    chmod 600 "${CRED}"
  else
    echo "cloudflared runs as uid 65532. Make the credential readable only by that user:" >&2
    echo "  sudo chown 65532:65532 ${CRED} && sudo chmod 600 ${CRED}" >&2
    exit 1
  fi
fi

PC_ROOT="${PC_ROOT}" bash "${PC_ROOT}/scripts/render-cloudflared.sh"
if [[ ! -f "${CF_DIR}/config.yml" ]]; then
  echo "config.yml was not written. ${ENV_FILE} needs TUNNEL_ID=<uuid> from tunnel create." >&2
  exit 1
fi

cd "${PC_ROOT}/platform"
docker compose --profile tunnel up -d tunnel-origin

have_http2=0
if compgen -G "${CF_DIR}/sites/*.caddy" > /dev/null && \
   grep -q 'versions h2c' "${CF_DIR}/sites/"*.caddy 2>/dev/null; then
  have_http2=1
fi
if [[ "${have_http2}" == "1" ]]; then
  echo "waiting for the private origin CA"
  for _ in $(seq 1 30); do
    if docker exec tunnel-origin test -f /data/caddy/pki/authorities/local/root.crt; then
      break
    fi
    sleep 1
  done
  if ! docker exec tunnel-origin test -f /data/caddy/pki/authorities/local/root.crt; then
    echo "tunnel-origin did not write its local CA" >&2
    exit 1
  fi
fi

docker compose --profile tunnel up -d cloudflared
docker compose --profile tunnel ps
echo "connector is up. It dials out only. No host port was published."
